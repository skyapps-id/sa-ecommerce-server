package purchasing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/utils"
)

func paymentNotFound() error { return apperror.New(apperror.PaymentNotFound, "payment not found") }

func (u *Usecase) Payables(ctx context.Context) ([]entity.Payable, entity.PayableTotals, error) {
	var t entity.PayableTotals
	rows, err := u.Repo.Payables(ctx, clock.Today())
	if err != nil {
		return nil, t, internal(ctx, "failed to list payables", err)
	}
	if rows == nil {
		rows = []entity.Payable{}
	}
	for _, r := range rows {
		t.Debt, t.Overdue, t.DueSoon = t.Debt.Add(r.Debt), t.Overdue.Add(r.Overdue), t.DueSoon.Add(r.DueSoon)
	}
	return rows, t, nil
}

func (u *Usecase) ListPayments(ctx context.Context, f entity.SupplierPaymentFilter) (*entity.SupplierPaymentList, error) {
	pageOf(&f.Page, &f.Limit)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "posted or voided")
		}
	}
	if f.SupplierID != "" && !validID(f.SupplierID) {
		return nil, invalid("supplier_id", "unknown supplier")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListPayments(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list payments", err)
	}
	return out, nil
}

func (u *Usecase) GetPayment(ctx context.Context, id string) (*entity.SupplierPayment, error) {
	if !validID(id) {
		return nil, paymentNotFound()
	}
	p, err := u.Repo.GetPayment(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, paymentNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read payment", err)
	}
	return p, nil
}

// CreatePayment pays a supplier's debt. Sending the same client_id again
// returns the first payment instead of paying twice.
func (u *Usecase) CreatePayment(ctx context.Context, actor string, in entity.SupplierPaymentInput) (*entity.SupplierPayment, error) {
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientID == "" || len(in.ClientID) > 64 || strings.HasPrefix(in.ClientID, "purchase:") ||
		strings.HasPrefix(in.ClientID, "return:") {
		return nil, invalid("client_id", "required, at most 64 characters")
	}
	if !in.Method.Valid() {
		return nil, invalid("method", "cash, transfer or other")
	}
	if prev, err := u.Repo.PaymentByClientID(ctx, nil, in.ClientID); err == nil {
		return prev, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read payment", err)
	}
	var id string
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !validID(in.SupplierID) {
			return invalid("supplier_id", "required")
		}
		if _, err := u.supplier(ctx, tx, in.SupplierID); err != nil {
			return err
		}
		p, err := u.pay(ctx, tx, actor, in, nil)
		if err != nil {
			return err
		}
		id = p.ID
		return nil
	})
	if isUnique(err) {
		// The same client_id won a race: it is the same payment.
		return u.Repo.PaymentByClientID(ctx, nil, in.ClientID)
	}
	if err != nil {
		return nil, err
	}
	return u.GetPayment(ctx, id)
}

// pay posts a supplier payment in tx. purchase is set for a cash purchase
// paying itself (its row is already locked and not yet listed as open).
func (u *Usecase) pay(ctx context.Context, tx *gorm.DB, actor string, in entity.SupplierPaymentInput, purchase *entity.Purchase) (*entity.SupplierPayment, error) {
	if in.Amount.Sign() <= 0 || !money.Valid(in.Amount) {
		return nil, invalid("amount", "whole rupiah above 0")
	}
	d, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	p := &entity.SupplierPayment{ID: utils.NewID(), ClientID: in.ClientID, BusinessDate: d, Method: in.Method,
		Amount: in.Amount, Status: entity.PaymentPosted, CreatedBy: actorPtr(actor)}
	if p.Reference, err = text("reference", in.Reference, 100); err != nil {
		return nil, err
	}
	if p.Notes, err = text("notes", in.Notes, maxNotesLen); err != nil {
		return nil, err
	}
	if in.Method != entity.MethodReturn {
		acc := in.CashAccountID
		a, err := u.activeAccount(ctx, tx, &acc, "cash_account_id")
		if err != nil {
			return nil, err
		}
		p.CashAccountID = &a.ID
	}

	if purchase != nil {
		p.SupplierID, p.BranchID = purchase.SupplierID, &purchase.BranchID
		p.Allocations = []entity.PaymentAllocation{{PurchaseID: purchase.ID, Amount: in.Amount}}
	} else {
		p.SupplierID = &in.SupplierID
		if p.Allocations, p.BranchID, err = u.allocate(ctx, tx, in); err != nil {
			return nil, err
		}
	}
	if p.Number, err = u.Numbers.Next(ctx, tx, entity.DocSupplierPayment, d); err != nil {
		return nil, internal(ctx, "failed to take document number", err)
	}
	if err := u.Repo.CreatePayment(ctx, tx, p); err != nil {
		return nil, err
	}
	for _, a := range p.Allocations {
		if err := u.Repo.AddPaid(ctx, tx, a.PurchaseID, a.Amount); err != nil {
			return nil, internal(ctx, "failed to record payment", err)
		}
	}
	// Debt settled by returned goods has no money: the return's journal covers it.
	if p.CashAccountID != nil {
		if err := u.Journals.Post(ctx, tx, entity.LedgerSupplierPayment, p.ID); err != nil {
			return nil, err
		}
		notes := p.Reference
		if purchase != nil && purchase.Number != nil {
			notes = "Pembelian tunai " + *purchase.Number
		}
		if _, err := u.CashBook.Post(ctx, tx, cashRef(p, actor, notes, d), []cashengine.Posting{{
			AccountID: *p.CashAccountID, Type: entity.CashSupplierPayment, Amount: p.Amount.Neg()}}); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// allocate spreads a payment over the supplier's open purchases: as given,
// or oldest due first. It never pays more than is owed.
// The branch is theirs when they are all of one, nil when they are not.
func (u *Usecase) allocate(ctx context.Context, tx *gorm.DB, in entity.SupplierPaymentInput) ([]entity.PaymentAllocation, *string, error) {
	open, err := u.Repo.LockOpenPurchases(ctx, tx, in.SupplierID)
	if err != nil {
		return nil, nil, internal(ctx, "failed to read open purchases", err)
	}
	if in.BranchID != "" {
		open = slices.DeleteFunc(open, func(p entity.Purchase) bool { return p.BranchID != in.BranchID })
	}
	out, err := spread(open, in)
	if err != nil {
		return nil, nil, err
	}
	of := make(map[string]string, len(open))
	for _, p := range open {
		of[p.ID] = p.BranchID
	}
	one := of[out[0].PurchaseID]
	for _, a := range out {
		// Someone without every branch still has to find it back.
		if of[a.PurchaseID] != one && branch.Company(ctx) {
			return out, nil, nil
		}
	}
	return out, &one, nil
}

func spread(open []entity.Purchase, in entity.SupplierPaymentInput) ([]entity.PaymentAllocation, error) {
	owed := map[string]decimal.Decimal{}
	debt := decimal.Zero
	for _, p := range open {
		rest := p.TotalAmount.Sub(p.PaidAmount)
		owed[p.ID] = rest
		debt = debt.Add(rest)
	}
	if in.Amount.GreaterThan(debt) {
		return nil, apperror.New(apperror.PaymentExceedsDebt, "more than the supplier is owed").
			WithDetails(map[string]string{"debt": money.String(debt)})
	}
	var out []entity.PaymentAllocation
	if len(in.Allocations) == 0 {
		left := in.Amount
		for _, p := range open {
			if left.Sign() <= 0 {
				break
			}
			take := decimal.Min(left, owed[p.ID])
			out = append(out, entity.PaymentAllocation{PurchaseID: p.ID, Amount: take})
			left = left.Sub(take)
		}
		return out, nil
	}
	sum := decimal.Zero
	seen := map[string]bool{}
	for i, a := range in.Allocations {
		field := fmt.Sprintf("allocations[%d]", i)
		rest, ok := owed[a.PurchaseID]
		if !ok || seen[a.PurchaseID] {
			return nil, invalid(field+".purchase_id", "not an open purchase of this supplier")
		}
		seen[a.PurchaseID] = true
		if a.Amount.Sign() <= 0 || !money.Valid(a.Amount) {
			return nil, invalid(field+".amount", "whole rupiah above 0")
		}
		if a.Amount.GreaterThan(rest) {
			return nil, apperror.New(apperror.PaymentExceedsDebt, "more than the purchase still owes").
				WithDetails(map[string]string{field + ".amount": money.String(rest)})
		}
		sum = sum.Add(a.Amount)
		out = append(out, entity.PaymentAllocation{PurchaseID: a.PurchaseID, Amount: a.Amount})
	}
	if !sum.Equal(in.Amount) {
		return nil, invalid("allocations", "must add up to the amount")
	}
	return out, nil
}

// unpay reverses a posted payment: allocations released, money returned.
func (u *Usecase) unpay(ctx context.Context, tx *gorm.DB, actor string, p *entity.SupplierPayment, reason string) error {
	for _, a := range p.Allocations {
		if err := u.Repo.AddPaid(ctx, tx, a.PurchaseID, a.Amount.Neg()); err != nil {
			return internal(ctx, "failed to release payment", err)
		}
	}
	if p.CashAccountID != nil {
		if err := u.CashBook.Reverse(ctx, tx, cashRef(p, actor, "Batal: "+reason, clock.Today()),
			entity.RefSupplierPayment, p.ID); err != nil {
			return err
		}
	}
	if err := u.Repo.VoidPayment(ctx, tx, p.ID, actor, reason, clock.Now()); err != nil {
		return internal(ctx, "failed to void payment", err)
	}
	if p.CashAccountID == nil {
		return nil
	}
	return u.Journals.Reverse(ctx, tx, entity.LedgerSupplierPayment, p.ID)
}

func (u *Usecase) VoidPayment(ctx context.Context, actor, id, reason string) (*entity.SupplierPayment, error) {
	if !validID(id) {
		return nil, paymentNotFound()
	}
	reason, err := text("reason", reason, maxNotesLen)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, invalid("reason", "required")
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		p, err := u.Repo.GetPayment(ctx, tx, id, true)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return paymentNotFound()
		}
		if err != nil {
			return internal(ctx, "failed to read payment", err)
		}
		if p.Status != entity.PaymentPosted {
			return errNotPosted()
		}
		if p.Method == entity.MethodReturn {
			return invalid("payment", "made by a purchase return; it cannot be voided on its own")
		}
		if strings.HasPrefix(p.ClientID, "purchase:") {
			return invalid("payment", "pays a cash purchase; void the purchase instead")
		}
		return u.unpay(ctx, tx, actor, p, reason)
	})
	if err != nil {
		return nil, err
	}
	return u.GetPayment(ctx, id)
}
