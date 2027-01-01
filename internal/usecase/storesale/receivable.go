package storesale

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/utils"
)

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// --- Customers --------------------------------------------------------------------

func (u *Usecase) readCustomer(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.CustomerBalance, error) {
	missing := apperror.New(apperror.CustomerNotFound, "customer not found")
	if !validID(id) {
		return nil, missing
	}
	c, err := u.Customers.Balance(ctx, tx, id, lock)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, missing
	}
	if err != nil {
		return nil, internal(ctx, "failed to read customer", err)
	}
	return c, nil
}

// customer puts a customer on the sale, with their name and phone as they are now.
func (u *Usecase) customer(ctx context.Context, tx *gorm.DB, s *entity.StoreSale, id string) error {
	credit := s.PaymentMethod == entity.StorePayCredit
	if id == "" {
		if credit {
			return invalid("customer_id", "required to buy on credit")
		}
		return nil
	}
	c, err := u.readCustomer(ctx, tx, id, false)
	if err != nil {
		return err
	}
	if credit && !c.CreditAllowed {
		return apperror.New(apperror.CreditNotAllowed, "the customer may not buy on credit").WithDetails(map[string]string{"customer_id": c.Name})
	}
	s.CustomerID, s.BuyerName, s.BuyerPhone = &c.ID, c.Name, ""
	if c.Phone != nil {
		s.BuyerPhone = *c.Phone
	}
	return nil
}

// syncPoints gives or takes back the points of a sale that just changed.
func (u *Usecase) syncPoints(ctx context.Context, tx *gorm.DB, saleID string) error {
	customerID, worth, err := u.Repo.Worth(ctx, tx, saleID)
	if err != nil {
		return internal(ctx, "failed to read store sale", err)
	}
	if customerID == "" {
		return nil
	}
	return u.Loyalty.SyncSale(ctx, tx, saleID, customerID, worth)
}

// credit checks the terms of a sale paid later; its total is known.
func credit(s *entity.StoreSale, in entity.StoreSaleInput) error {
	if in.DueDate == nil || in.DueDate.Before(s.BusinessDate) {
		return invalid("due_date", "required, not before the sale")
	}
	if in.DownAmount.IsNegative() || !money.Valid(in.DownAmount) || in.DownAmount.IsPositive() && in.DownAmount.GreaterThanOrEqual(s.TotalAmount) {
		return invalid("down_amount", "whole rupiah, below the total")
	}
	s.DueDate, s.DownAmount = in.DueDate, in.DownAmount
	return nil
}

// allow refuses more debt than the customer may have. It holds them, so two
// sales at once cannot both fit under the limit.
func (u *Usecase) allow(ctx context.Context, tx *gorm.DB, customerID string, more decimal.Decimal) error {
	b, err := u.readCustomer(ctx, tx, customerID, true)
	if err != nil {
		return err
	}
	if b.CreditLimit != nil && b.Owed.Add(more).GreaterThan(*b.CreditLimit) {
		return apperror.New(apperror.CreditLimitExceeded, "the customer would owe more than their limit").
			WithDetails(map[string]string{"limit": money.String(*b.CreditLimit), "owed": money.String(b.Owed)})
	}
	return nil
}

// --- Debts ------------------------------------------------------------------------

func (u *Usecase) Receivables(ctx context.Context) ([]entity.Receivable, entity.ReceivableTotals, error) {
	var t entity.ReceivableTotals
	rows, err := u.Repo.Receivables(ctx, clock.Today())
	if err != nil {
		return nil, t, internal(ctx, "failed to list receivables", err)
	}
	for _, r := range rows {
		t.Debt, t.Overdue, t.DueSoon = t.Debt.Add(r.Debt), t.Overdue.Add(r.Overdue), t.DueSoon.Add(r.DueSoon)
	}
	return rows, t, nil
}

func (u *Usecase) Debt(ctx context.Context, customerID string) (*entity.CustomerDebt, error) {
	b, err := u.readCustomer(ctx, nil, customerID, false)
	if err != nil {
		return nil, err
	}
	sales, err := u.Repo.OpenSales(ctx, nil, b.ID, "")
	if err != nil {
		return nil, internal(ctx, "failed to read open sales", err)
	}
	return &entity.CustomerDebt{Customer: *b, Sales: sales}, nil
}

// --- Payments ---------------------------------------------------------------------

func paymentNotFound() error { return apperror.New(apperror.PaymentNotFound, "payment not found") }

func pages(page, limit *int) {
	*page = max(*page, 1)
	if *limit < 1 || *limit > maxLimit {
		*limit = defLimit
	}
}

func (u *Usecase) ListPayments(ctx context.Context, f entity.ReceivablePaymentFilter) (*entity.ReceivablePaymentList, error) {
	pages(&f.Page, &f.Limit)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "posted or voided")
		}
	}
	if f.CustomerID != "" && !validID(f.CustomerID) {
		return nil, invalid("customer_id", "unknown customer")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListPayments(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list payments", err)
	}
	return out, nil
}

func (u *Usecase) GetPayment(ctx context.Context, id string) (*entity.ReceivablePayment, error) {
	return u.readPayment(ctx, nil, id, false)
}

func (u *Usecase) readPayment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.ReceivablePayment, error) {
	if !validID(id) {
		return nil, paymentNotFound()
	}
	p, err := u.Repo.GetPayment(ctx, tx, id, lock)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, paymentNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read payment", err)
	}
	return p, nil
}

func (u *Usecase) Pay(ctx context.Context, actor string, in entity.ReceivablePaymentInput) (*entity.ReceivablePayment, error) {
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientID == "" || len(in.ClientID) > 100 {
		return nil, invalid("client_id", "required, at most 100 characters")
	}
	before := func() (*entity.ReceivablePayment, error) {
		p, err := u.Repo.PaymentByClientID(ctx, in.ClientID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, internal(ctx, "failed to read payment", err)
		}
		if err != nil {
			return nil, nil
		}
		return p, nil
	}
	if p, err := before(); p != nil || err != nil {
		return p, err
	}
	p := &entity.ReceivablePayment{ID: utils.NewID(), ClientID: in.ClientID, BranchID: in.BranchID, BusinessDate: clock.Today(),
		Method: in.Method, Amount: in.Amount, Status: entity.PaymentPosted, CreatedBy: actorPtr(actor)}
	if !p.Method.Money() {
		return nil, invalid("method", "cash, transfer or qris")
	}
	if p.Amount.Sign() <= 0 || !money.Valid(p.Amount) {
		return nil, invalid("amount", "whole rupiah above 0")
	}
	if in.BusinessDate != nil {
		if in.BusinessDate.After(p.BusinessDate) {
			return nil, invalid("business_date", "cannot be in the future")
		}
		p.BusinessDate = *in.BusinessDate
	}
	if !validID(p.BranchID) {
		return nil, invalid("branch_id", "required")
	}
	var err error
	if p.Reference, err = text("reference", in.Reference, 100); err != nil {
		return nil, err
	}
	if p.Notes, err = text("notes", in.Notes, maxNotesLen); err != nil {
		return nil, err
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		b, err := u.readCustomer(ctx, tx, in.CustomerID, false)
		if err != nil {
			return err
		}
		p.CustomerID = b.ID
		a, err := u.account(ctx, tx, in.CashAccountID, p.BranchID)
		if err != nil {
			return err
		}
		if !p.Method.Accepts(a.Type) {
			return invalid("cash_account_id", "cash goes to a cash account, transfer and QRIS to a bank or e-wallet")
		}
		p.CashAccountID = a.ID
		open, err := u.Repo.OpenSales(ctx, tx, b.ID, p.BranchID)
		if err != nil {
			return internal(ctx, "failed to read open sales", err)
		}
		if p.Allocations, err = spread(open, p, in.Allocations); err != nil {
			return err
		}
		if p.Number, err = u.Numbers.Next(ctx, tx, entity.DocReceivablePayment, p.BusinessDate); err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		if err := u.Repo.CreatePayment(ctx, tx, p); err != nil {
			return err
		}
		for _, x := range p.Allocations {
			if err := u.Repo.AddOwed(ctx, tx, x.StoreSaleID, x.Amount.Neg()); err != nil {
				return internal(ctx, "failed to record payment", err)
			}
			if err := u.syncPoints(ctx, tx, x.StoreSaleID); err != nil {
				return err
			}
		}
		if err := u.Journals.Post(ctx, tx, entity.LedgerReceivablePayment, p.ID); err != nil {
			return err
		}
		_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefReceivablePayment, ID: p.ID, Number: p.Number,
			BusinessDate: p.BusinessDate, UserID: p.CreatedBy, Notes: note("Pelunasan kredit", b.Name)},
			[]cashengine.Posting{{AccountID: a.ID, Type: entity.CashSalesSettlement, Amount: p.Amount}})
		return err
	})
	if isUnique(err) {
		// The same client_id won a race: it is the same payment.
		if p, err := before(); p != nil || err != nil {
			return p, err
		}
	}
	if err != nil {
		return nil, err
	}
	return u.GetPayment(ctx, p.ID)
}

// spread puts the payment on the sales asked for, or on what is due first.
func spread(open []entity.OpenSale, p *entity.ReceivablePayment, want []entity.ReceivableAllocation) ([]entity.ReceivableAllocation, error) {
	owed, debt := make(map[string]entity.OpenSale, len(open)), decimal.Zero
	for _, s := range open {
		owed[s.ID] = s
		debt = debt.Add(s.OwedAmount)
	}
	if p.Amount.GreaterThan(debt) {
		return nil, apperror.New(apperror.PaymentExceedsDebt, "more than the customer owes").
			WithDetails(map[string]string{"debt": money.String(debt)})
	}
	if len(want) == 0 {
		left := p.Amount
		for _, s := range open {
			if left.Sign() <= 0 {
				break
			}
			take := decimal.Min(left, s.OwedAmount)
			want = append(want, entity.ReceivableAllocation{StoreSaleID: s.ID, Amount: take})
			left = left.Sub(take)
		}
	}
	sum := decimal.Zero
	for i, x := range want {
		field := fmt.Sprintf("allocations[%d]", i)
		s, ok := owed[x.StoreSaleID]
		if !ok {
			return nil, invalid(field+".store_sale_id", "not an open sale of this customer in this branch")
		}
		// Each sale once.
		delete(owed, x.StoreSaleID)
		if x.Amount.Sign() <= 0 || !money.Valid(x.Amount) {
			return nil, invalid(field+".amount", "whole rupiah above 0")
		}
		if x.Amount.GreaterThan(s.OwedAmount) {
			return nil, apperror.New(apperror.PaymentExceedsDebt, "more than the sale still owes").
				WithDetails(map[string]string{field + ".amount": money.String(s.OwedAmount)})
		}
		if p.BusinessDate.Before(s.BusinessDate) {
			return nil, invalid("business_date", "before the sale it pays")
		}
		sum = sum.Add(x.Amount)
	}
	if !sum.Equal(p.Amount) {
		return nil, invalid("allocations", "must add up to the amount")
	}
	return want, nil
}

func (u *Usecase) VoidPayment(ctx context.Context, actor, id, reason string) (*entity.ReceivablePayment, error) {
	reason, err := required("reason", reason)
	if err != nil {
		return nil, err
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		p, err := u.readPayment(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.Status != entity.PaymentPosted {
			return apperror.New(apperror.DocumentNotPosted, "the payment is already voided")
		}
		for _, x := range p.Allocations {
			if err := u.Repo.AddOwed(ctx, tx, x.StoreSaleID, x.Amount); err != nil {
				return internal(ctx, "failed to release payment", err)
			}
			if err := u.syncPoints(ctx, tx, x.StoreSaleID); err != nil {
				return err
			}
		}
		if err := u.Repo.VoidPayment(ctx, tx, p.ID, actorPtr(actor), reason, clock.Now()); err != nil {
			return internal(ctx, "failed to void payment", err)
		}
		if err := u.Journals.Reverse(ctx, tx, entity.LedgerReceivablePayment, p.ID); err != nil {
			return err
		}
		return u.CashBook.Reverse(ctx, tx, cashengine.Ref{Type: entity.RefReceivablePayment, ID: p.ID, Number: p.Number,
			BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: "Batal: " + reason}, entity.RefReceivablePayment, p.ID)
	})
	if err != nil {
		return nil, err
	}
	return u.GetPayment(ctx, id)
}
