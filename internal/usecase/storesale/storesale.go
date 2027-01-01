// Package storesale is RFC 0029: sales made in a store, the goods brought back
// from them, and what buyers on credit pay later. Stock and money move
// through the same engines as every other document.
package storesale

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/usecase/purchasing"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

var (
	_ usecase.StoreSaleUsecase  = (*Usecase)(nil)
	_ usecase.ReceivableUsecase = (*Usecase)(nil)
)

type Deps struct {
	Repo      repository.StoreSaleRepository
	Customers repository.CustomerDirectory
	Cash      repository.CashRepository
	Stock     repository.StockRepository
	Inventory repository.InventoryRepository
	Engine    *stockengine.Engine
	CashBook  *cashengine.Engine
	Numbers   *numbering.Numbering
	Journals  usecase.JournalPosting
	Loyalty   usecase.StoreLoyalty
	TM        usecase.TransactionManager
}

type Usecase struct {
	Deps
}

func NewUsecase(d Deps) *Usecase { return &Usecase{Deps: d} }

const (
	maxLines    = 200
	maxNotesLen = 500
	defLimit    = 20
	maxLimit    = 100
	// itemLimit is how many variants a search offers.
	itemLimit = 20
)

var maxQty = decimal.NewFromInt(1_000_000)

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func errNotFound() error { return apperror.New(apperror.DocumentNotFound, "document not found") }

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func actorPtr(actor string) *string {
	if actor == "" {
		return nil
	}
	return &actor
}

func text(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

func (u *Usecase) List(ctx context.Context, f entity.StoreSaleFilter) (*entity.StoreSaleList, error) {
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > maxLimit {
		f.Limit = defLimit
	}
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "draft, posted, cancelled or voided")
		}
	}
	for _, m := range f.Methods {
		if !m.Valid() {
			return nil, invalid("payment_method", "cash, transfer, qris or credit")
		}
	}
	if f.CustomerID != "" && !validID(f.CustomerID) {
		return nil, invalid("customer_id", "unknown customer")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.List(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list store sales", err)
	}
	return out, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (*entity.StoreSale, error) {
	return u.read(ctx, nil, id, false)
}

func (u *Usecase) read(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StoreSale, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	s, err := u.Repo.Get(ctx, tx, id, lock)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read store sale", err)
	}
	return s, nil
}

func (u *Usecase) lockDraft(ctx context.Context, tx *gorm.DB, id string) (*entity.StoreSale, error) {
	s, err := u.read(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if s.Status != entity.StoreSaleDraft {
		return nil, apperror.New(apperror.DocumentNotDraft, "only drafts can be changed")
	}
	return s, nil
}

func (u *Usecase) lockPosted(ctx context.Context, tx *gorm.DB, id string) (*entity.StoreSale, error) {
	s, err := u.read(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if s.Status != entity.StoreSalePosted {
		return nil, apperror.New(apperror.DocumentNotPosted, "only posted sales can be voided or returned")
	}
	return s, nil
}

func (u *Usecase) Items(ctx context.Context, warehouseID, search string) ([]entity.StoreItem, error) {
	if !validID(warehouseID) {
		return nil, invalid("warehouse_id", "required")
	}
	list, err := u.Inventory.Stock(ctx, entity.StockFilter{Search: strings.TrimSpace(search), WarehouseIDs: []string{warehouseID},
		Page: 1, Limit: itemLimit})
	if err != nil {
		return nil, internal(ctx, "failed to read stock", err)
	}
	out := make([]entity.StoreItem, 0, len(list.Items))
	ids := make([]string, 0, len(list.Items))
	for _, r := range list.Items {
		out, ids = append(out, entity.StoreItem{StockRow: r}), append(ids, r.VariantID)
	}
	if len(out) == 0 {
		return out, nil
	}
	units, err := u.Repo.Units(ctx, ids)
	if err != nil {
		return nil, internal(ctx, "failed to read units", err)
	}
	for i := range out {
		out[i].Units = units[out[i].VariantID]
	}
	return out, nil
}

// warehouse requires an existing, active warehouse.
func (u *Usecase) warehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error) {
	if !validID(id) {
		return nil, invalid("warehouse_id", "required")
	}
	w, err := u.Inventory.UseWarehouse(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalid("warehouse_id", "not found")
	}
	if err != nil {
		return nil, internal(ctx, "failed to read warehouse", err)
	}
	if !w.IsActive {
		return nil, apperror.New(apperror.WarehouseInactive, "the warehouse is switched off").
			WithDetails(map[string]string{"warehouse_id": id})
	}
	return w, nil
}

// account requires an active cash account of the branch, or one all share.
func (u *Usecase) account(ctx context.Context, tx *gorm.DB, id, branchID string) (*entity.CashAccount, error) {
	const field = "cash_account_id"
	if !validID(id) {
		return nil, invalid(field, "required")
	}
	a, err := u.Cash.GetAccount(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalid(field, "unknown account")
	}
	if err != nil {
		return nil, internal(ctx, "failed to read cash account", err)
	}
	if !a.IsActive {
		return nil, apperror.New(apperror.CashAccountInactive, "the cash account is switched off").
			WithDetails(map[string]string{field: a.Name})
	}
	if a.BranchID != "" && a.BranchID != branchID {
		return nil, invalid(field, "belongs to another branch")
	}
	return a, nil
}

// build validates input and prices it; whoever sells may change the price.
func (u *Usecase) build(ctx context.Context, tx *gorm.DB, id string, in entity.StoreSaleInput) (*entity.StoreSale, error) {
	if len(in.Lines) == 0 {
		return nil, invalid("lines", "at least one line")
	}
	if len(in.Lines) > maxLines {
		return nil, invalid("lines", fmt.Sprintf("at most %d lines", maxLines))
	}
	w, err := u.warehouse(ctx, tx, in.WarehouseID)
	if err != nil {
		return nil, err
	}
	s := &entity.StoreSale{ID: id, WarehouseID: w.ID, BranchID: w.BranchID, BusinessDate: clock.Today(), Status: entity.StoreSaleDraft,
		DiscountKind: in.DiscountKind, DiscountValue: in.DiscountValue, PaymentMethod: in.PaymentMethod}
	if in.BusinessDate != nil {
		if in.BusinessDate.After(s.BusinessDate) {
			return nil, invalid("business_date", "cannot be in the future")
		}
		s.BusinessDate = *in.BusinessDate
	}
	for _, f := range []struct {
		dst        *string
		field, src string
		max        int
	}{{&s.BuyerName, "buyer_name", in.BuyerName, 100}, {&s.BuyerPhone, "buyer_phone", in.BuyerPhone, 30}, {&s.Notes, "notes", in.Notes, maxNotesLen}} {
		if *f.dst, err = text(f.field, f.src, f.max); err != nil {
			return nil, err
		}
	}
	if s.DiscountKind == "" {
		s.DiscountKind = entity.DiscountAmount
	}
	if !s.DiscountKind.Valid() {
		return nil, invalid("discount_kind", "amount or percent")
	}
	if !s.PaymentMethod.Valid() {
		return nil, invalid("payment_method", "cash, transfer, qris or credit")
	}
	if err := u.customer(ctx, tx, s, in.CustomerID); err != nil {
		return nil, err
	}
	if err := u.lines(ctx, tx, s, in.Lines); err != nil {
		return nil, err
	}
	if s.PaymentMethod == entity.StorePayCredit {
		if err := credit(s, in); err != nil {
			return nil, err
		}
	}
	if s.PaymentMethod != entity.StorePayCredit || s.DownAmount.IsPositive() {
		a, err := u.account(ctx, tx, in.CashAccountID, w.BranchID)
		if err != nil {
			return nil, err
		}
		if !s.PaymentMethod.Accepts(a.Type) {
			return nil, invalid("cash_account_id", "cash goes to a cash account, transfer and QRIS to a bank or e-wallet")
		}
		s.CashAccountID, s.CashAccount = a.ID, a.Name
	}
	if in.ReceivedAmount != nil && s.PaymentMethod == entity.StorePayCash {
		r := *in.ReceivedAmount
		if !money.Valid(r) || r.LessThan(s.TotalAmount) {
			return nil, invalid("received_amount", "whole rupiah, not below the total")
		}
		s.ReceivedAmount = &r
	}
	return s, nil
}

func (u *Usecase) lines(ctx context.Context, tx *gorm.DB, s *entity.StoreSale, in []entity.StoreSaleLineInput) error {
	ids := make([]string, len(in))
	for i, l := range in {
		if !validID(l.VariantID) {
			return invalid(fmt.Sprintf("lines[%d].variant_id", i), "required")
		}
		ids[i] = l.VariantID
	}
	infos, err := u.Stock.VariantInfo(ctx, tx, ids)
	if err != nil {
		return internal(ctx, "failed to read variants", err)
	}
	calc := purchasing.CalcInput{DiscountKind: s.DiscountKind, DiscountValue: s.DiscountValue, TaxMode: entity.TaxNone}
	for i, l := range in {
		field := fmt.Sprintf("lines[%d]", i)
		info, ok := infos[l.VariantID]
		if !ok {
			return apperror.New(apperror.VariantNotFound, "variant not found").
				WithDetails(map[string]string{field + ".variant_id": l.VariantID})
		}
		unitID := l.UnitID
		if unitID == "" {
			unitID = info.BaseUnitID
		}
		if !validID(unitID) {
			return invalid(field+".unit_id", "unknown unit")
		}
		factor, allowDecimal, ok, err := u.Stock.UnitFactor(ctx, tx, l.VariantID, unitID)
		if err != nil {
			return internal(ctx, "failed to read unit", err)
		}
		if !ok {
			return invalid(field+".unit_id", "the variant is not counted in this unit")
		}
		if err := validQty(field+".qty", l.Qty, allowDecimal); err != nil {
			return err
		}
		if l.UnitPrice.IsNegative() || !money.Valid(l.UnitPrice) {
			return invalid(field+".unit_price", "whole rupiah, not below 0")
		}
		kind := l.DiscountKind
		if kind == "" {
			kind = entity.DiscountAmount
		}
		if !kind.Valid() {
			return invalid(field+".discount_kind", "amount or percent")
		}
		s.Lines = append(s.Lines, entity.StoreSaleLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: l.VariantID, UnitID: unitID,
			Factor: factor, Qty: l.Qty, UnitPrice: l.UnitPrice, DiscountKind: kind, DiscountValue: l.DiscountValue,
			Item: entity.DocLineItem{ProductID: info.ProductID, ProductName: info.ProductName, SKU: info.SKU,
				VariantLabel: info.VariantLabel, LotTracked: info.LotTracked}})
		calc.Lines = append(calc.Lines, purchasing.CalcLine{Qty: l.Qty, Factor: factor, UnitPrice: l.UnitPrice,
			DiscountKind: kind, DiscountValue: l.DiscountValue})
	}
	// The same arithmetic as a purchase without VAT or shipping.
	res, err := purchasing.Calculate(calc)
	if err != nil {
		return err
	}
	for i, r := range res.Lines {
		s.Lines[i].NetAmount, s.Lines[i].LineAmount = r.Net, r.Amount
		s.GoodsAmount = s.GoodsAmount.Add(r.Gross)
	}
	s.TotalAmount = res.Total
	s.DiscountAmount = s.GoodsAmount.Sub(s.TotalAmount)
	return nil
}

func validQty(field string, q decimal.Decimal, allowDecimal bool) error {
	places := int32(0)
	if allowDecimal {
		places = 3
	}
	if q.Sign() <= 0 || !q.Equal(q.Truncate(places)) || q.GreaterThan(maxQty) {
		return invalid(field, "above 0, whole unless the unit allows decimals")
	}
	return nil
}

func (u *Usecase) Calculate(ctx context.Context, in entity.StoreSaleInput) (*entity.StoreSale, error) {
	// The stock repository reads only inside a transaction; nothing is written.
	var s *entity.StoreSale
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) (err error) {
		s, err = u.build(ctx, tx, "", in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (u *Usecase) Save(ctx context.Context, actor, id string, in entity.StoreSaleInput) (*entity.StoreSale, error) {
	create := id == ""
	if create {
		id = utils.NewID()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !create {
			if _, err := u.lockDraft(ctx, tx, id); err != nil {
				return err
			}
		}
		s, err := u.build(ctx, tx, id, in)
		if err != nil {
			return err
		}
		s.CreatedBy = actorPtr(actor)
		if err := u.Repo.Save(ctx, tx, s, create); err != nil {
			return internal(ctx, "failed to save store sale", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, id)
}

// inputOf turns a stored draft back into input, so posting recomputes it.
func inputOf(s *entity.StoreSale) entity.StoreSaleInput {
	in := entity.StoreSaleInput{WarehouseID: s.WarehouseID, BusinessDate: &s.BusinessDate, BuyerName: s.BuyerName,
		BuyerPhone: s.BuyerPhone, DueDate: s.DueDate, DownAmount: s.DownAmount, DiscountKind: s.DiscountKind, DiscountValue: s.DiscountValue, PaymentMethod: s.PaymentMethod,
		CashAccountID: s.CashAccountID, ReceivedAmount: s.ReceivedAmount, Notes: s.Notes,
		Lines: make([]entity.StoreSaleLineInput, len(s.Lines))}
	if s.CustomerID != nil {
		in.CustomerID = *s.CustomerID
	}
	for i, l := range s.Lines {
		in.Lines[i] = entity.StoreSaleLineInput{VariantID: l.VariantID, UnitID: l.UnitID, Qty: l.Qty, UnitPrice: l.UnitPrice,
			DiscountKind: l.DiscountKind, DiscountValue: l.DiscountValue}
	}
	return in
}

// soldAt is day at the time it is now in the store.
func soldAt(day, now time.Time) time.Time {
	t := now.In(clock.Jakarta)
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), t.Second(), 0, clock.Jakarta)
}

func (u *Usecase) Post(ctx context.Context, actor, id string) (*entity.StoreSale, error) {
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		draft, err := u.lockDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		s, err := u.build(ctx, tx, id, inputOf(draft))
		if err != nil {
			return err
		}
		if s.OwedAmount = s.TotalAmount.Sub(s.Paid()); s.OwedAmount.IsPositive() {
			if err := u.allow(ctx, tx, *s.CustomerID, s.OwedAmount); err != nil {
				return err
			}
		}
		number, err := u.Numbers.Next(ctx, tx, entity.DocStoreSale, s.BusinessDate)
		if err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		lines := make([]stockengine.Line, len(s.Lines))
		for i := range s.Lines {
			l := &s.Lines[i]
			// Batches are picked by the engine: what expires first goes first.
			lines[i] = stockengine.Line{LineID: &l.ID, VariantID: l.VariantID, WarehouseID: s.WarehouseID, UnitID: l.UnitID,
				Factor: l.Factor, Qty: l.Qty}
		}
		now := clock.Now()
		posted, err := u.Engine.Issue(ctx, tx, stockengine.Ref{Type: entity.RefStoreSale, ID: s.ID, Number: number, OccurredAt: now,
			BusinessDate: s.BusinessDate, UserID: actorPtr(actor), Notes: s.BuyerName}, entity.MoveIssue, lines, nil)
		if err != nil {
			return err
		}
		for i := range posted {
			for _, m := range posted[i].Movements {
				s.Lines[i].CogsAmount = s.Lines[i].CogsAmount.Sub(m.TotalCost)
			}
			s.CogsAmount = s.CogsAmount.Add(s.Lines[i].CogsAmount)
		}
		at := soldAt(s.BusinessDate, now)
		s.Number, s.Status, s.SoldAt, s.PostedBy, s.PostedAt = &number, entity.StoreSalePosted, &at, actorPtr(actor), &now
		if err := u.Repo.SetPosted(ctx, tx, s); err != nil {
			return internal(ctx, "failed to post store sale", err)
		}
		if err := u.Journals.Post(ctx, tx, entity.LedgerStoreSale, s.ID); err != nil {
			return err
		}
		if err := u.syncPoints(ctx, tx, s.ID); err != nil {
			return err
		}
		if s.Paid().IsZero() {
			return nil
		}
		_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefStoreSale, ID: s.ID, Number: number, BusinessDate: s.BusinessDate,
			UserID: actorPtr(actor), Notes: note("Penjualan toko", s.BuyerName)},
			[]cashengine.Posting{{AccountID: s.CashAccountID, Type: entity.CashSalesSettlement, Amount: s.Paid()}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, id)
}

func note(what, who string) string {
	if who == "" {
		return what
	}
	return what + ": " + who
}

func (u *Usecase) Cancel(ctx context.Context, id string) (*entity.StoreSale, error) {
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, err := u.lockDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		s.Status = entity.StoreSaleCancelled
		if err := u.Repo.SetStatus(ctx, tx, s); err != nil {
			return internal(ctx, "failed to cancel store sale", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, id)
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockDraft(ctx, tx, id); err != nil {
			return err
		}
		if err := u.Repo.Delete(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete store sale", err)
		}
		return nil
	})
}

func (u *Usecase) Void(ctx context.Context, actor, id, reason string) (*entity.StoreSale, error) {
	reason, err := required("reason", reason)
	if err != nil {
		return nil, err
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, err := u.lockPosted(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(s.Returns) > 0 {
			return apperror.New(apperror.StoreSaleHasReturns, "goods of this sale came back; return the rest instead").
				WithDetails(map[string]string{"return": s.Returns[0].Number})
		}
		if len(s.Payments) > 0 {
			return apperror.New(apperror.StoreSaleHasPayments, "this sale was paid on; void those payments first").
				WithDetails(map[string]string{"payment": s.Payments[0].Number})
		}
		moves, err := u.Stock.MovementsByReference(ctx, tx, entity.RefStoreSale, id)
		if err != nil {
			return internal(ctx, "failed to read stock movements", err)
		}
		ids := make([]string, len(moves))
		for i, m := range moves {
			ids[i] = m.ID
		}
		now, notes := clock.Now(), "Void: "+reason
		if _, err := u.Engine.Reverse(ctx, tx, stockengine.Ref{Type: entity.RefStoreSale, ID: id, Number: *s.Number, OccurredAt: now,
			BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: notes}, ids); err != nil {
			return err
		}
		s.Status, s.VoidedBy, s.VoidedAt, s.VoidReason = entity.StoreSaleVoided, actorPtr(actor), &now, reason
		s.OwedAmount = decimal.Zero
		if err := u.Repo.SetStatus(ctx, tx, s); err != nil {
			return internal(ctx, "failed to void store sale", err)
		}
		if err := u.syncPoints(ctx, tx, id); err != nil {
			return err
		}
		if err := u.Journals.Reverse(ctx, tx, entity.LedgerStoreSale, id); err != nil {
			return err
		}
		return u.CashBook.Reverse(ctx, tx, cashengine.Ref{Type: entity.RefStoreSale, ID: id, Number: *s.Number,
			BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: notes}, entity.RefStoreSale, id)
	})
	if err != nil {
		return nil, err
	}
	return u.Get(ctx, id)
}

func required(field, s string) (string, error) {
	s, err := text(field, s, maxNotesLen)
	if err == nil && s == "" {
		err = invalid(field, "required")
	}
	return s, err
}
