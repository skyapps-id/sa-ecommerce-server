package purchasing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

func (u *Usecase) ListPurchases(ctx context.Context, f entity.PurchaseFilter) (*entity.PurchaseList, error) {
	pageOf(&f.Page, &f.Limit)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "draft, posted, cancelled or voided")
		}
	}
	if f.SupplierID != "" && !validID(f.SupplierID) {
		return nil, invalid("supplier_id", "unknown supplier")
	}
	for _, s := range f.PayStatuses {
		if !s.Valid() {
			return nil, invalid("pay_status", "unpaid, partial or paid")
		}
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListPurchases(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list purchases", err)
	}
	return out, nil
}

func (u *Usecase) GetPurchase(ctx context.Context, id string) (*entity.Purchase, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	p, err := u.Repo.GetPurchase(ctx, nil, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read purchase", err)
	}
	if p.Status == entity.PurchaseDraft {
		if err := u.invoiceWarning(ctx, nil, p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (u *Usecase) invoiceWarning(ctx context.Context, tx *gorm.DB, p *entity.Purchase) error {
	if p.SupplierID == nil || p.SupplierInvoiceNo == "" {
		return nil
	}
	nums, err := u.Repo.InvoiceNoUsed(ctx, tx, *p.SupplierID, p.SupplierInvoiceNo, p.ID)
	if err != nil {
		return internal(ctx, "failed to check invoice number", err)
	}
	if len(nums) > 0 {
		p.Warnings = append(p.Warnings, "supplier invoice number already used in "+strings.Join(nums, ", "))
	}
	return nil
}

// build validates input and prices it (RFC 0011 §3). Batches are only
// checked here; posting finds or creates them.
func (u *Usecase) build(ctx context.Context, tx *gorm.DB, id string, in entity.PurchaseInput) (*entity.Purchase, error) {
	if err := lineCount(len(in.Lines)); err != nil {
		return nil, err
	}
	if err := u.checkWarehouse(ctx, tx, in.WarehouseID); err != nil {
		return nil, err
	}
	d, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	tax, err := u.TaxSettings(ctx)
	if err != nil {
		return nil, err
	}
	p := &entity.Purchase{ID: id, WarehouseID: in.WarehouseID, BusinessDate: d, Status: entity.PurchaseDraft,
		DiscountKind: in.DiscountKind, DiscountValue: in.DiscountValue, ShippingAmount: in.ShippingAmount,
		TaxMode: in.TaxMode, TaxEnabled: tax.TaxEnabled, PaymentType: in.PaymentType}
	if p.DiscountKind == "" {
		p.DiscountKind = entity.DiscountAmount
	}
	if p.TaxMode == "" {
		p.TaxMode = entity.TaxNone
	}
	if !p.DiscountKind.Valid() {
		return nil, invalid("discount_kind", "amount or percent")
	}
	if !p.TaxMode.Valid() {
		return nil, invalid("tax_mode", "none, included or excluded")
	}
	if !p.PaymentType.Valid() {
		return nil, invalid("payment_type", "cash or credit")
	}
	if p.SupplierInvoiceNo, err = text("supplier_invoice_no", in.SupplierInvoiceNo, 64); err != nil {
		return nil, err
	}
	if p.Notes, err = text("notes", in.Notes, maxNotesLen); err != nil {
		return nil, err
	}
	var sup *entity.Supplier
	if in.SupplierID != nil && *in.SupplierID != "" {
		if sup, err = u.activeSupplier(ctx, tx, *in.SupplierID); err != nil {
			return nil, err
		}
		p.SupplierID, p.Supplier = &sup.ID, sup.Name
	}
	switch p.PaymentType {
	case entity.PayCash:
		a, err := u.activeAccount(ctx, tx, in.CashAccountID, "cash_account_id")
		if err != nil {
			return nil, err
		}
		p.CashAccountID, p.CashAccount = &a.ID, a.Name
	case entity.PayCredit:
		if sup == nil {
			return nil, invalid("supplier_id", "required for a credit purchase")
		}
		due := d.AddDate(0, 0, sup.PaymentTermDays)
		if in.DueDate != nil {
			due = day(*in.DueDate)
			if due.Before(d) {
				return nil, invalid("due_date", "not before the purchase date")
			}
		}
		p.DueDate = &due
	}
	if in.TaxMode != entity.TaxNone && in.TaxInvoiceAmount != nil {
		v := *in.TaxInvoiceAmount
		p.TaxInvoiceAmount = &v
	}

	calc := CalcInput{DiscountKind: p.DiscountKind, DiscountValue: p.DiscountValue, Shipping: p.ShippingAmount,
		TaxMode: p.TaxMode, TaxInvoice: p.TaxInvoiceAmount, PKP: tax.TaxEnabled}
	for i := range in.Lines {
		l := &in.Lines[i]
		field := fmt.Sprintf("lines[%d]", i)
		info, unitID, factor, err := u.unitOf(ctx, tx, field, l.VariantID, l.UnitID, l.Qty, l.BonusQty)
		if err != nil {
			return nil, err
		}
		if l.UnitPrice.IsNegative() || !l.UnitPrice.Equal(l.UnitPrice.Truncate(2)) {
			return nil, invalid(field+".unit_price", "not below 0, at most 2 decimals")
		}
		kind := l.DiscountKind
		if kind == "" {
			kind = entity.DiscountAmount
		}
		if !kind.Valid() {
			return nil, invalid(field+".discount_kind", "amount or percent")
		}
		rate := tax.PurchaseTaxRate
		if l.TaxRate != nil {
			rate = *l.TaxRate
		}
		ln := entity.PurchaseLine{ID: utils.NewID(), LineNumber: i + 1, VariantID: l.VariantID, UnitID: unitID,
			Factor: factor, Qty: l.Qty, BonusQty: l.BonusQty, UnitPrice: l.UnitPrice, DiscountKind: kind,
			DiscountValue: l.DiscountValue, TaxRate: rate}
		if info.LotTracked {
			code, err := text(field+".batch_code", l.BatchCode, 64)
			if err != nil {
				return nil, err
			}
			if code == "" {
				return nil, apperror.New(apperror.BatchRequired, "batch and expiry date are required").
					WithDetails(map[string]string{"sku": info.SKU, "line": field})
			}
			b, err := u.Stock.FindBatchByCode(ctx, tx, l.VariantID, code)
			if err != nil {
				return nil, internal(ctx, "failed to read batch", err)
			}
			switch {
			case b != nil && l.ExpiryDate != nil && !day(b.ExpiryDate).Equal(day(*l.ExpiryDate)):
				return nil, apperror.New(apperror.BatchExpiryMismatch, "this batch already has another expiry date").
					WithDetails(map[string]string{"batch": code, "expiry_date": b.ExpiryDate.Format("2006-01-02")})
			case b != nil:
				exp := day(b.ExpiryDate)
				ln.ExpiryDate = &exp
			case l.ExpiryDate == nil:
				return nil, apperror.New(apperror.BatchRequired, "expiry date is required for a new batch").
					WithDetails(map[string]string{"sku": info.SKU, "line": field})
			default:
				exp := day(*l.ExpiryDate)
				ln.ExpiryDate = &exp
			}
			ln.BatchCode = code
		}
		ln.Item = entity.DocLineItem{ProductID: info.ProductID, ProductName: info.ProductName, SKU: info.SKU,
			VariantLabel: info.VariantLabel, LotTracked: info.LotTracked, BatchCode: ln.BatchCode,
			ExpiryDate: ln.ExpiryDate}
		p.Lines = append(p.Lines, ln)
		calc.Lines = append(calc.Lines, CalcLine{Qty: ln.Qty, BonusQty: ln.BonusQty, Factor: ln.Factor,
			UnitPrice: ln.UnitPrice, DiscountKind: ln.DiscountKind, DiscountValue: ln.DiscountValue, TaxRate: rate})
	}
	res, err := Calculate(calc)
	if err != nil {
		return nil, err
	}
	p.SubtotalAmount, p.DiscountAmount, p.TaxAmount, p.TaxAdjustment, p.TotalAmount =
		res.Subtotal, res.Discount, res.Tax, res.TaxAdjustment, res.Total
	for i, r := range res.Lines {
		l := &p.Lines[i]
		l.LineAmount, l.TaxAmount, l.ShippingAmount, l.UnitCostBase = r.Amount, r.Tax, r.Shipping, r.UnitCostBase
	}
	return p, nil
}

func (u *Usecase) CalculatePurchase(ctx context.Context, in entity.PurchaseInput) (*entity.Purchase, error) {
	// The stock repository reads only inside a transaction; nothing is written.
	var p *entity.Purchase
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		var err error
		if p, err = u.build(ctx, tx, "", in); err != nil {
			return err
		}
		return u.invoiceWarning(ctx, tx, p)
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (u *Usecase) lockPurchase(ctx context.Context, tx *gorm.DB, id string) (*entity.Purchase, error) {
	p, err := u.Repo.GetPurchase(ctx, tx, id, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read purchase", err)
	}
	return p, nil
}

func (u *Usecase) lockDraft(ctx context.Context, tx *gorm.DB, id string) (*entity.Purchase, error) {
	p, err := u.lockPurchase(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if p.Status != entity.PurchaseDraft {
		return nil, errNotDraft()
	}
	return p, nil
}

func (u *Usecase) SavePurchase(ctx context.Context, actor, id string, in entity.PurchaseInput) (*entity.Purchase, error) {
	create := id == ""
	if create {
		id = utils.NewID()
	} else if !validID(id) {
		return nil, errNotFound()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if !create {
			if _, err := u.lockDraft(ctx, tx, id); err != nil {
				return err
			}
		}
		p, err := u.build(ctx, tx, id, in)
		if err != nil {
			return err
		}
		p.CreatedBy = actorPtr(actor)
		if err := u.Repo.SavePurchase(ctx, tx, p, create); err != nil {
			return internal(ctx, "failed to save purchase", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u.GetPurchase(ctx, id)
}

// inputOf turns a stored draft back into input, so posting recomputes it.
func inputOf(p *entity.Purchase) entity.PurchaseInput {
	d := p.BusinessDate
	in := entity.PurchaseInput{SupplierID: p.SupplierID, SupplierInvoiceNo: p.SupplierInvoiceNo,
		WarehouseID: p.WarehouseID, BusinessDate: &d, DiscountKind: p.DiscountKind, DiscountValue: p.DiscountValue,
		ShippingAmount: p.ShippingAmount, TaxMode: p.TaxMode, TaxInvoiceAmount: p.TaxInvoiceAmount,
		PaymentType: p.PaymentType, CashAccountID: p.CashAccountID, DueDate: p.DueDate, Notes: p.Notes,
		Lines: make([]entity.PurchaseLineInput, len(p.Lines))}
	for i, l := range p.Lines {
		rate := l.TaxRate
		in.Lines[i] = entity.PurchaseLineInput{VariantID: l.VariantID, UnitID: l.UnitID, Qty: l.Qty,
			BonusQty: l.BonusQty, UnitPrice: l.UnitPrice, DiscountKind: l.DiscountKind,
			DiscountValue: l.DiscountValue, TaxRate: &rate, BatchCode: l.BatchCode, ExpiryDate: l.ExpiryDate}
	}
	return in
}

// batchFor finds or creates the batch of a lot-tracked line.
func (u *Usecase) batchFor(ctx context.Context, tx *gorm.DB, l *entity.PurchaseLine, received time.Time) error {
	if l.BatchCode == "" {
		return nil
	}
	b, err := u.Stock.FindBatchByCode(ctx, tx, l.VariantID, l.BatchCode)
	if err != nil {
		return internal(ctx, "failed to read batch", err)
	}
	if b == nil {
		b = &entity.Batch{ID: utils.NewID(), VariantID: l.VariantID, BatchCode: l.BatchCode,
			ExpiryDate: *l.ExpiryDate, ReceivedDate: received}
		if err := u.Stock.CreateBatch(ctx, tx, b); err != nil {
			return internal(ctx, "failed to create batch", err)
		}
	}
	l.BatchID = &b.ID
	return nil
}

// netUnitPrice is the invoice price per base unit before VAT: the last
// purchase price that fills the next purchase form.
func netUnitPrice(p *entity.Purchase, l *entity.PurchaseLine) decimal.Decimal {
	price := l.UnitPrice
	if p.TaxMode == entity.TaxIncluded {
		price = price.Mul(hundred).Div(hundred.Add(l.TaxRate))
	}
	return price.Div(l.Factor).Round(4)
}

func (u *Usecase) PostPurchase(ctx context.Context, actor, id string) (*entity.Purchase, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	var alerts []entity.PriceAlert
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		draft, err := u.lockDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		p, err := u.build(ctx, tx, id, inputOf(draft))
		if err != nil {
			return err
		}
		p.CreatedBy, p.BranchID = draft.CreatedBy, draft.BranchID
		number, err := u.Numbers.Next(ctx, tx, entity.DocPurchase, p.BusinessDate)
		if err != nil {
			return internal(ctx, "failed to take document number", err)
		}
		lines := make([]stockengine.Line, len(p.Lines))
		for i := range p.Lines {
			l := &p.Lines[i]
			if err := u.batchFor(ctx, tx, l, p.BusinessDate); err != nil {
				return err
			}
			lineID, cost := l.ID, l.UnitCostBase
			lines[i] = stockengine.Line{LineID: &lineID, VariantID: l.VariantID, WarehouseID: p.WarehouseID,
				BatchID: l.BatchID, UnitID: l.UnitID, Factor: l.Factor, Qty: l.Qty.Add(l.BonusQty), UnitCost: &cost}
		}
		ref := stockengine.Ref{Type: entity.RefPurchase, ID: p.ID, Number: number, OccurredAt: clock.Now(),
			BusinessDate: p.BusinessDate, UserID: actorPtr(actor), Notes: p.Supplier}
		if _, err := u.Engine.Receive(ctx, tx, ref, entity.MoveReceipt, lines); err != nil {
			return err
		}
		if alerts, err = u.lastPurchase(ctx, tx, p); err != nil {
			return err
		}
		now := clock.Now()
		p.Number, p.Status, p.PostedBy, p.PostedAt = &number, entity.PurchasePosted, actorPtr(actor), &now
		if err := u.Repo.SetPurchasePosted(ctx, tx, p); err != nil {
			return internal(ctx, "failed to post purchase", err)
		}
		if err := u.Journals.Post(ctx, tx, entity.LedgerPurchase, p.ID); err != nil {
			return err
		}
		if p.PaymentType == entity.PayCash && p.TotalAmount.Sign() > 0 {
			// A cash purchase is paid at once, from the chosen account (RFC 0011 §5).
			_, err := u.pay(ctx, tx, actor, entity.SupplierPaymentInput{ClientID: autoClientID(p.ID),
				Method: entity.MethodCash, Amount: p.TotalAmount, CashAccountID: *p.CashAccountID,
				Reference: p.SupplierInvoiceNo, BusinessDate: &p.BusinessDate,
				Allocations: []entity.PaymentAllocationInput{{PurchaseID: p.ID, Amount: p.TotalAmount}}}, p)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out, err := u.GetPurchase(ctx, id)
	if err != nil {
		return nil, err
	}
	out.PriceAlerts = alerts
	return out, nil
}

func autoClientID(purchaseID string) string { return "purchase:" + purchaseID }

// lastPurchase stores each variant's last purchase price and lists the
// variants now sold below this purchase's cost, or whose price rose since
// the last purchase (a thinner margin). Prices are never changed here.
func (u *Usecase) lastPurchase(ctx context.Context, tx *gorm.DB, p *entity.Purchase) ([]entity.PriceAlert, error) {
	costs := map[string]decimal.Decimal{}
	rose := map[string]*decimal.Decimal{}
	order := []string{}
	for i := range p.Lines {
		l := &p.Lines[i]
		if _, ok := costs[l.VariantID]; !ok {
			order = append(order, l.VariantID)
		}
		costs[l.VariantID] = l.UnitCostBase
	}
	// Variants are shared by every purchase: update them in one order for all.
	lines := make([]*entity.PurchaseLine, len(p.Lines))
	for i := range p.Lines {
		lines[i] = &p.Lines[i]
	}
	slices.SortStableFunc(lines, func(a, b *entity.PurchaseLine) int { return strings.Compare(a.VariantID, b.VariantID) })
	for _, l := range lines {
		price := netUnitPrice(p, l)
		prev, err := u.Repo.SetLastPurchase(ctx, tx, l.VariantID, price, p.BusinessDate)
		if err != nil {
			return nil, internal(ctx, "failed to save last purchase price", err)
		}
		if prev != nil && price.GreaterThan(*prev) {
			rose[l.VariantID] = prev
		}
	}
	prices, err := u.Repo.VariantPrices(ctx, tx, order)
	if err != nil {
		return nil, internal(ctx, "failed to read prices", err)
	}
	var alerts []entity.PriceAlert
	for _, vid := range order {
		a, ok := prices[vid]
		if !ok {
			continue
		}
		prev, up := rose[vid]
		if a.Price.LessThan(costs[vid]) || up {
			a.NewCost, a.OldCost = costs[vid], prev
			alerts = append(alerts, a)
		}
	}
	return alerts, nil
}

func (u *Usecase) CancelPurchase(ctx context.Context, id string) (*entity.Purchase, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		p, err := u.lockDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		p.Status = entity.PurchaseCancelled
		return u.Repo.SetPurchaseStatus(ctx, tx, p)
	})
	if err != nil {
		return nil, err
	}
	return u.GetPurchase(ctx, id)
}

func (u *Usecase) DeletePurchase(ctx context.Context, id string) error {
	if !validID(id) {
		return errNotFound()
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.lockDraft(ctx, tx, id); err != nil {
			return err
		}
		if err := u.Repo.DeletePurchase(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete purchase", err)
		}
		return nil
	})
}

// VoidPurchase cancels a posted purchase while nothing depends on it: no
// payment but its own cash settlement, and its stock still untouched.
func (u *Usecase) VoidPurchase(ctx context.Context, actor, id, reason string) (*entity.Purchase, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	reason, err := text("reason", reason, maxNotesLen)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, invalid("reason", "required")
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		p, err := u.lockPurchase(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Status != entity.PurchasePosted {
			return errNotPosted()
		}
		pays, err := u.Repo.PaymentsOf(ctx, tx, id)
		if err != nil {
			return internal(ctx, "failed to read payments", err)
		}
		var auto *entity.SupplierPayment
		for i := range pays {
			if pays[i].ClientID == autoClientID(id) {
				auto = &pays[i]
				continue
			}
			return apperror.New(apperror.PurchaseHasPayments, "void the payments of this purchase first").
				WithDetails(map[string]string{"payment": pays[i].Number})
		}
		moves, err := u.Stock.MovementsByReference(ctx, tx, entity.RefPurchase, id)
		if err != nil {
			return internal(ctx, "failed to read stock movements", err)
		}
		ids := make([]string, 0, len(moves))
		for _, m := range moves {
			if m.MovementType == entity.MoveReceipt {
				ids = append(ids, m.ID)
			}
		}
		intact, err := u.Repo.FIFOLayersIntact(ctx, tx, ids)
		if err != nil {
			return internal(ctx, "failed to check cost layers", err)
		}
		if !intact {
			return stockUsed()
		}
		now := clock.Now()
		ref := stockengine.Ref{Type: entity.RefPurchase, ID: id, Number: *p.Number, OccurredAt: now,
			BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: "Void: " + reason}
		if _, err := u.Engine.Reverse(ctx, tx, ref, ids); err != nil {
			var ae *apperror.AppError
			if errors.As(err, &ae) && ae.BizCode == apperror.InsufficientStock {
				return stockUsed()
			}
			return err
		}
		if auto != nil {
			if err := u.unpay(ctx, tx, actor, auto, "Void "+*p.Number+": "+reason); err != nil {
				return err
			}
		}
		p.Status, p.VoidedBy, p.VoidedAt, p.VoidReason, p.PaidAmount =
			entity.PurchaseVoided, actorPtr(actor), &now, reason, decimal.Zero
		if err := u.Repo.SetPurchaseStatus(ctx, tx, p); err != nil {
			return internal(ctx, "failed to void purchase", err)
		}
		return u.Journals.Reverse(ctx, tx, entity.LedgerPurchase, p.ID)
	})
	if err != nil {
		return nil, err
	}
	return u.GetPurchase(ctx, id)
}

func stockUsed() error {
	return apperror.New(apperror.PurchaseStockUsed,
		"the stock of this purchase has been sold or moved; use a purchase return or an adjustment")
}

// cashRef is the cash engine reference of a supplier payment.
func cashRef(p *entity.SupplierPayment, actor, notes string, d time.Time) cashengine.Ref {
	return cashengine.Ref{Type: entity.RefSupplierPayment, ID: p.ID, Number: p.Number, BusinessDate: d,
		UserID: actorPtr(actor), Notes: notes}
}
