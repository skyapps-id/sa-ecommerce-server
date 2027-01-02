package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/marketplace"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

// Events of an order's history; the dashboard has their texts.
const (
	eventReceived  = "received"
	eventStatus    = "status"
	eventCancelAsk = "cancel_requested"
	eventReturnAsk = "return_requested"
	eventReserved  = "reserved"
	eventIssued    = "issued"
	eventReleased  = "released"
	eventHold      = "hold"
	eventSettled   = "settled"
	eventReturned  = "goods_returned"
	eventNoGoods   = "goods_closed"
)

func (u *Usecase) Orders(ctx context.Context, f entity.MarketplaceOrderFilter) (*entity.MarketplaceOrderList, error) {
	page(&f.Page, &f.Limit)
	if f.ShopID != "" && !validID(f.ShopID) {
		return nil, invalid("shop_id", "unknown shop")
	}
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "unknown status")
		}
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.Orders(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list marketplace orders", err)
	}
	return out, nil
}

func (u *Usecase) Order(ctx context.Context, id string) (*entity.MarketplaceOrder, error) {
	return u.order(ctx, nil, id)
}

func (u *Usecase) order(ctx context.Context, tx *gorm.DB, id string) (*entity.MarketplaceOrder, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	o, err := u.Repo.Order(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read marketplace order", err)
	}
	return o, nil
}

// withOrder runs fn alone on an order, read again once it has the lock.
func (u *Usecase) withOrder(ctx context.Context, id string, fn func(tx *gorm.DB, o *entity.MarketplaceOrder) error) error {
	o, err := u.order(ctx, nil, id)
	if err != nil {
		return err
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.Repo.LockOrder(ctx, tx, o.ShopID, o.Number); err != nil {
			return internal(ctx, "failed to lock marketplace order", err)
		}
		if o, err = u.order(ctx, tx, id); err != nil {
			return err
		}
		return fn(tx, o)
	})
}

func (u *Usecase) save(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	if err := u.Repo.UpdateOrder(ctx, tx, o); err != nil {
		return internal(ctx, "failed to save marketplace order", err)
	}
	return nil
}

func (u *Usecase) event(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, event, note string, actor *string) error {
	if err := u.Repo.AddEvent(ctx, tx, o.ID, event, note, actor); err != nil {
		return internal(ctx, "failed to write marketplace order history", err)
	}
	return nil
}

func (u *Usecase) RefreshOrder(ctx context.Context, id string) (*entity.MarketplaceOrder, error) {
	o, err := u.order(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	if err := u.refresh(branch.Everywhere(ctx), o.ShopID, o.Number); err != nil && !errors.Is(err, errNotPaid) {
		var ae *apperror.AppError
		if errors.As(err, &ae) {
			return nil, err
		}
		return nil, refused(ctx, "failed to read the order from the marketplace", err)
	}
	return u.order(ctx, nil, id)
}

// errNotPaid: the order is complete, but the platform does not say yet what it pays.
var errNotPaid = errors.New("the marketplace has not settled the order yet")

// refresh brings an order to where the marketplace has it. It may run any
// number of times, in any order.
func (u *Usecase) refresh(ctx context.Context, shopID, number string) error {
	s, c, a, err := u.access(ctx, shopID)
	if err != nil {
		return err
	}
	x, err := c.Order(ctx, a, number)
	if err != nil {
		return u.failed(ctx, s, err)
	}
	var in *marketplace.Income
	if x.Status == entity.MarketCompleted || x.Status == entity.MarketCancelled {
		cur, err := u.Repo.OrderByNumber(ctx, nil, shopID, number)
		if err != nil {
			return internal(ctx, "failed to read marketplace order", err)
		}
		open := cur == nil || cur.SettledAt == nil
		if open && (x.Status == entity.MarketCompleted || cur != nil && cur.StockState == entity.StockIssued) {
			// A cancelled order has no income as a rule; what it cost is there when it has.
			if in, err = c.Income(ctx, a, number); err != nil && x.Status == entity.MarketCompleted {
				return u.failed(ctx, s, err)
			}
		}
	}
	var o *entity.MarketplaceOrder
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		var err error
		o, err = u.take(ctx, tx, s, x, in)
		return err
	})
	if err != nil {
		return err
	}
	if o != nil && o.Status == entity.MarketCompleted && o.StockState == entity.StockIssued && o.SettledAt == nil {
		return errNotPaid
	}
	return nil
}

// take writes what the marketplace said; nil is an order that is not ours to book.
func (u *Usecase) take(ctx context.Context, tx *gorm.DB, s *entity.MarketplaceShop, x *marketplace.Order, in *marketplace.Income) (*entity.MarketplaceOrder, error) {
	if err := u.Repo.LockOrder(ctx, tx, s.ID, x.Number); err != nil {
		return nil, internal(ctx, "failed to lock marketplace order", err)
	}
	o, err := u.Repo.OrderByNumber(ctx, tx, s.ID, x.Number)
	if err != nil {
		return nil, internal(ctx, "failed to read marketplace order", err)
	}
	created := o == nil
	if created {
		// Its goods left the shelf before this stock was the marketplace's.
		if (x.Status.Left() || x.Status == entity.MarketCancelled) && x.OrderedAt.Before(s.ConnectedAt) {
			return nil, nil
		}
		now := clock.Now()
		o = &entity.MarketplaceOrder{ID: utils.NewID(), ShopID: s.ID, Number: x.Number, BranchID: s.BranchID, WarehouseID: s.WarehouseID,
			CashAccountID: s.CashAccountID, Status: x.Status, StockState: entity.StockNone, OrderedAt: x.OrderedAt,
			FeeDetails: map[string]decimal.Decimal{}, CreatedAt: now, UpdatedAt: now}
	} else if o.ExternalUpdatedAt != nil && x.UpdatedAt != nil && x.UpdatedAt.Before(*o.ExternalUpdatedAt) {
		// Someone else read a later one meanwhile.
		return o, nil
	}
	before := *o
	u.fill(o, x, created)
	fresh, err := u.fillLines(ctx, tx, o, x)
	if err != nil {
		return nil, err
	}
	if created {
		if err := u.Repo.CreateOrder(ctx, tx, o); err != nil {
			return nil, internal(ctx, "failed to save marketplace order", err)
		}
	} else if fresh && o.StockState == entity.StockReserved {
		// It holds stock for the lines it had.
		if err := u.release(ctx, tx, o); err != nil {
			return nil, err
		}
	}
	if fresh {
		if err := u.Repo.ReplaceLines(ctx, tx, o); err != nil {
			return nil, internal(ctx, "failed to save marketplace order lines", err)
		}
	}
	var events [][2]string
	if created {
		events = append(events, [2]string{eventReceived, string(o.Status)})
	} else if before.Status != o.Status {
		note := string(o.Status)
		if o.Status == entity.MarketCancelled && o.CancelReason != "" {
			note += ": " + o.CancelReason
		}
		events = append(events, [2]string{eventStatus, note})
	}
	if o.CancelRequested && !before.CancelRequested {
		events = append(events, [2]string{eventCancelAsk, ""})
	}
	if o.ReturnRequested && !before.ReturnRequested {
		events = append(events, [2]string{eventReturnAsk, ""})
	}
	for _, e := range events {
		if err := u.event(ctx, tx, o, e[0], e[1], nil); err != nil {
			return nil, err
		}
	}
	if err := u.move(ctx, tx, o); err != nil {
		return nil, err
	}
	if err := u.settle(ctx, tx, o, in); err != nil {
		return nil, err
	}
	return o, u.save(ctx, tx, o)
}

func (u *Usecase) fill(o *entity.MarketplaceOrder, x *marketplace.Order, created bool) {
	o.CancelRequested, o.ReturnRequested = x.CancelRequested, x.ReturnRequested
	switch {
	case created:
		o.Status = x.Status
	case x.CancelRequested && !o.Status.Left() && o.Status != entity.MarketUnpaid, x.ReturnRequested && o.Status.Left():
		// A request does not move the order.
	default:
		o.Status = x.Status
	}
	if x.External {
		o.Hold = entity.HoldExternal
	}
	o.Buyer, o.Recipient, o.City, o.IsCod, o.Carrier, o.CancelReason = x.Buyer, x.Recipient, x.City, x.COD, x.Carrier, x.CancelReason
	if x.TrackingNo != "" {
		o.TrackingNo = x.TrackingNo
	}
	if x.PaidAt != nil {
		o.PaidAt = x.PaidAt
	}
	o.ExternalUpdatedAt = x.UpdatedAt
	at := clock.Now()
	if x.UpdatedAt != nil {
		at = *x.UpdatedAt
	}
	if o.Status == entity.MarketCompleted && o.CompletedAt == nil {
		o.CompletedAt = &at
	}
	if o.Status == entity.MarketCancelled && o.CancelledAt == nil {
		o.CancelledAt = &at
	}
}

// fillLines gives the order the lines it has at the marketplace, while its
// goods are still here; fresh is true when they changed.
func (u *Usecase) fillLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, x *marketplace.Order) (fresh bool, err error) {
	if o.StockState == entity.StockIssued {
		return false, nil
	}
	lines := make([]entity.MarketplaceOrderLine, len(x.Lines))
	goods, net := decimal.Zero, decimal.Zero
	for i, l := range x.Lines {
		ls := entity.MarketplaceListing{ShopID: o.ShopID, ItemID: l.ItemID, ModelID: l.ModelID, Name: l.Name, Variation: l.Variation,
			SKU: l.SKU, Price: l.Discounted}
		if err := u.Repo.EnsureListing(ctx, tx, &ls); err != nil {
			return false, internal(ctx, "failed to save marketplace product", err)
		}
		qty := decimal.NewFromInt(int64(l.Qty))
		lines[i] = entity.MarketplaceOrderLine{ID: utils.NewID(), OrderID: o.ID, LineNumber: i + 1, ListingID: ls.ID, VariantID: ls.VariantID,
			Name: l.Name, Variation: l.Variation, SKU: l.SKU, Qty: l.Qty, UnitPrice: l.UnitPrice, LineAmount: l.Discounted.Mul(qty)}
		goods, net = goods.Add(l.UnitPrice.Mul(qty)), net.Add(lines[i].LineAmount)
	}
	if slices.EqualFunc(o.Lines, lines, func(a, b entity.MarketplaceOrderLine) bool {
		return a.ListingID == b.ListingID && a.Qty == b.Qty && a.UnitPrice.Equal(b.UnitPrice) && a.LineAmount.Equal(b.LineAmount)
	}) {
		return false, nil
	}
	o.Lines, o.GoodsAmount, o.DiscountAmount, o.TotalAmount = lines, goods, goods.Sub(net), net
	return true, nil
}

// --- Stock -------------------------------------------------------------------------

func ref(o *entity.MarketplaceOrder) stockengine.Ref {
	return stockengine.Ref{Type: entity.RefMarketplaceOrder, ID: o.ID, Number: o.Number, OccurredAt: clock.Now(),
		BusinessDate: clock.Today(), Notes: strings.TrimSpace("Shopee " + o.Buyer)}
}

func allocations(list []repository.MarketplaceAllocation) []stockengine.Allocation {
	out := make([]stockengine.Allocation, len(list))
	for i, a := range list {
		out[i] = stockengine.Allocation{VariantID: a.VariantID, WarehouseID: a.WarehouseID, BatchID: a.BatchID, QtyBase: a.QtyBase}
	}
	return out
}

func (u *Usecase) release(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	if o.StockState != entity.StockReserved {
		return nil
	}
	held, err := u.Repo.Allocations(ctx, tx, o.ID)
	if err != nil {
		return internal(ctx, "failed to read reserved stock", err)
	}
	if err := u.Engine.Unreserve(ctx, tx, ref(o), allocations(held)); err != nil {
		return err
	}
	if err := u.Repo.DeleteAllocations(ctx, tx, o.ID); err != nil {
		return internal(ctx, "failed to release stock", err)
	}
	o.StockState = entity.StockNone
	return u.event(ctx, tx, o, eventReleased, "", nil)
}

// hold keeps an order waiting; what it already holds stays held.
func (u *Usecase) hold(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, why, note string) error {
	if o.Hold == why && o.HoldNote == note {
		return nil
	}
	changed := o.Hold != why
	o.Hold, o.HoldNote = why, note
	if why == "" || !changed {
		return nil
	}
	return u.event(ctx, tx, o, eventHold, why+": "+note, nil)
}

// move does to the stock what the order's status asks for, or says what is in
// the way. The caller saves the order.
func (u *Usecase) move(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error {
	if o.StockState == entity.StockIssued || o.Hold == entity.HoldExternal {
		return nil
	}
	if o.Status == entity.MarketCancelled {
		o.Hold, o.HoldNote = "", ""
		return u.release(ctx, tx, o)
	}
	var unknown []string
	lines := make([]stockengine.Line, len(o.Lines))
	for i := range o.Lines {
		l := &o.Lines[i]
		if l.VariantID == nil {
			var err error
			if l.VariantID, err = u.Repo.ListingVariant(ctx, tx, l.ListingID); err != nil {
				return internal(ctx, "failed to read marketplace product", err)
			}
			if l.VariantID == nil {
				unknown = append(unknown, l.Name)
				continue
			}
		}
		lines[i] = stockengine.Line{LineID: &l.ID, VariantID: *l.VariantID, WarehouseID: o.WarehouseID, Factor: decimal.NewFromInt(1),
			Qty: decimal.NewFromInt(int64(l.Qty))}
	}
	if len(unknown) > 0 {
		return u.hold(ctx, tx, o, entity.HoldUnmapped, strings.Join(unknown, ", "))
	}
	if !o.Status.Left() && o.StockState == entity.StockReserved {
		return u.hold(ctx, tx, o, "", "")
	}
	// Also when there is too little: the line knows its product now.
	if err := u.Repo.UpdateLines(ctx, tx, o); err != nil {
		return internal(ctx, "failed to save marketplace order lines", err)
	}
	// A savepoint: too little stock must not undo the order itself.
	err := tx.Transaction(func(sp *gorm.DB) error {
		if o.Status.Left() {
			return u.issue(ctx, sp, o, lines)
		}
		return u.reserve(ctx, sp, o, lines)
	})
	var ae *apperror.AppError
	if errors.As(err, &ae) && ae.BizCode == apperror.InsufficientStock {
		return u.hold(ctx, tx, o, entity.HoldStock, short(ae))
	}
	if errors.As(err, &ae) && ae.BizCode == apperror.BatchExpired {
		return u.hold(ctx, tx, o, entity.HoldStock, ae.Details["sku"]+" (expired)")
	}
	if err != nil {
		return err
	}
	if err := u.hold(ctx, tx, o, "", ""); err != nil {
		return err
	}
	if err := u.Repo.UpdateLines(ctx, tx, o); err != nil {
		return internal(ctx, "failed to save marketplace order lines", err)
	}
	event := eventReserved
	if o.StockState == entity.StockIssued {
		event = eventIssued
	}
	return u.event(ctx, tx, o, event, "", nil)
}

// short lists what INSUFFICIENT_STOCK found: "SKU-1 (needs 3, has 1)".
func short(e *apperror.AppError) string {
	var list []stockengine.Shortage
	if json.Unmarshal([]byte(e.Details["lines"]), &list) != nil {
		return ""
	}
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = fmt.Sprintf("%s (%s/%s)", s.SKU, s.Available, s.Requested)
	}
	return strings.Join(out, ", ")
}

func (u *Usecase) reserve(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, lines []stockengine.Line) error {
	got, err := u.Engine.Reserve(ctx, tx, ref(o), lines)
	if err != nil {
		return err
	}
	held := make([]repository.MarketplaceAllocation, len(got))
	for i, a := range got {
		held[i] = repository.MarketplaceAllocation{LineID: o.Lines[a.Line].ID,
			StockAllocation: entity.StockAllocation{VariantID: a.VariantID, WarehouseID: a.WarehouseID, BatchID: a.BatchID, QtyBase: a.QtyBase}}
	}
	if err := u.Repo.SaveAllocations(ctx, tx, held); err != nil {
		return internal(ctx, "failed to save reserved stock", err)
	}
	o.StockState = entity.StockReserved
	return nil
}

// issue takes the goods out of the stock, which is the sale: from here on the
// marketplace owes the store.
func (u *Usecase) issue(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, lines []stockengine.Line) error {
	held, err := u.Repo.Allocations(ctx, tx, o.ID)
	if err != nil {
		return internal(ctx, "failed to read reserved stock", err)
	}
	// The batches it held are the ones that left.
	if len(held) > 0 {
		at := make(map[string]int, len(o.Lines))
		for i := range o.Lines {
			at[o.Lines[i].ID] = i
		}
		lines = make([]stockengine.Line, len(held))
		for i, a := range held {
			l := &o.Lines[at[a.LineID]]
			lines[i] = stockengine.Line{LineID: &l.ID, VariantID: a.VariantID, WarehouseID: a.WarehouseID, BatchID: a.BatchID,
				Factor: decimal.NewFromInt(1), Qty: a.QtyBase}
		}
	}
	posted, err := u.Engine.Issue(ctx, tx, ref(o), entity.MoveIssue, lines, allocations(held))
	if err != nil {
		return err
	}
	if err := u.Repo.DeleteAllocations(ctx, tx, o.ID); err != nil {
		return internal(ctx, "failed to release stock", err)
	}
	cost, total := map[string]decimal.Decimal{}, decimal.Zero
	for i, p := range posted {
		cost[*lines[i].LineID] = cost[*lines[i].LineID].Add(p.Cost)
		total = total.Add(p.Cost)
	}
	for i := range o.Lines {
		o.Lines[i].CogsAmount = cost[o.Lines[i].ID]
	}
	now := clock.Now()
	o.StockState, o.BookedAt, o.CogsAmount = entity.StockIssued, &now, total
	return u.Journals.Post(ctx, tx, entity.LedgerMarketplaceSale, o.ID)
}

// retryHeld tries the orders on hold again, all or those with one listing.
func (u *Usecase) retryHeld(ctx context.Context, listingID string) error {
	_, mode, err := u.client(ctx)
	if err != nil {
		return err
	}
	ids, err := u.Repo.Held(ctx, mode, listingID, 200)
	if err != nil {
		return internal(ctx, "failed to read orders on hold", err)
	}
	var failed error
	for _, id := range ids {
		if err := u.withOrder(ctx, id, func(tx *gorm.DB, o *entity.MarketplaceOrder) error {
			if o.Hold == "" {
				return nil
			}
			hold, note := o.Hold, o.HoldNote
			if err := u.move(ctx, tx, o); err != nil {
				return err
			}
			if o.Hold == hold && o.HoldNote == note {
				return nil
			}
			if err := u.save(ctx, tx, o); err != nil {
				return err
			}
			if o.Status == entity.MarketCompleted && o.Hold == "" {
				// What it paid was left unread while it waited.
				return u.Repo.Enqueue(ctx, tx, o.ShopID, []string{o.Number}, clock.Now())
			}
			return nil
		}); err != nil {
			failed = err
		}
	}
	return failed
}

// --- Money -------------------------------------------------------------------------

// settle closes what the marketplace owes for an order, once it is over.
func (u *Usecase) settle(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, in *marketplace.Income) error {
	if o.StockState != entity.StockIssued || o.SettledAt != nil {
		return nil
	}
	zero := decimal.Zero
	switch {
	case o.Status == entity.MarketCompleted && in != nil:
		o.Settle(in.Payout, in.Tax, in.Voucher, in.Refund)
		o.AffiliateAmount, o.ShippingAmount, o.AdsAmount = in.Affiliate, in.Shipping, in.Ads
	case o.Status == entity.MarketCancelled && in != nil && in.Payout.IsNegative():
		// Sent for nothing, and charged for it.
		o.Settle(in.Payout, zero, zero, o.TotalAmount)
		o.AffiliateAmount, o.ShippingAmount, o.AdsAmount = in.Affiliate, in.Shipping, in.Ads
	case o.Status == entity.MarketCancelled:
		o.Settle(zero, zero, zero, o.TotalAmount)
	default:
		return nil
	}
	if in != nil {
		o.FeeDetails = in.Details
	}
	now := clock.Now()
	o.SettledAt, o.GoodsOpen = &now, o.RefundAmount.IsPositive()
	// The journal reads it from the order.
	if err := u.save(ctx, tx, o); err != nil {
		return err
	}
	if err := u.event(ctx, tx, o, eventSettled, o.PayoutAmount.String(), nil); err != nil {
		return err
	}
	if err := u.Journals.Post(ctx, tx, entity.LedgerMarketplaceSettlement, o.ID); err != nil {
		return err
	}
	if o.PayoutAmount.IsZero() {
		return nil
	}
	_, err := u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefMarketplaceSettlement, ID: o.ID, Number: o.Number,
		BusinessDate: clock.Today(), Notes: "Pencairan Shopee " + o.Number},
		[]cashengine.Posting{{AccountID: o.CashAccountID, Type: entity.CashSalesSettlement, Amount: *o.PayoutAmount}})
	return err
}

// --- Returns -----------------------------------------------------------------------

func (u *Usecase) ReturnGoods(ctx context.Context, actor, id string, in entity.MarketplaceReturnInput) (*entity.MarketplaceOrder, error) {
	if in.ClientID == "" || len(in.ClientID) > 100 {
		return nil, invalid("client_id", "required, at most 100 characters")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 300 {
		return nil, invalid("note", "at most 300 characters")
	}
	if len(in.Lines) == 0 && !in.Done {
		return nil, invalid("lines", "at least one line")
	}
	err := u.withOrder(ctx, id, func(tx *gorm.DB, o *entity.MarketplaceOrder) error {
		for _, r := range o.Returns {
			if r.ClientID == in.ClientID {
				return nil
			}
		}
		if !o.GoodsOpen {
			return apperror.New(apperror.MarketplaceNoReturn, "no goods of this order are on their way back")
		}
		r := &entity.MarketplaceReturn{ID: utils.NewID(), ClientID: in.ClientID, OrderID: o.ID, BranchID: o.BranchID,
			BusinessDate: clock.Today(), Note: in.Note, CreatedBy: actorPtr(actor), CreatedAt: clock.Now()}
		back, err := u.returnLines(ctx, tx, o, r, in.Lines)
		if err != nil {
			return err
		}
		if len(back) > 0 {
			at := ref(o)
			at.Type, at.ID, at.UserID, at.Notes = entity.RefMarketplaceReturn, r.ID, r.CreatedBy, strings.TrimSuffix("Retur Shopee: "+r.Note, ": ")
			if _, err := u.Engine.Receive(ctx, tx, at, entity.MoveReturnIn, back); err != nil {
				return err
			}
		}
		left := 0
		for _, l := range o.Lines {
			left += l.Qty - l.ReturnedQty
		}
		o.GoodsOpen = !in.Done && left > 0
		event := eventNoGoods
		if len(r.Lines) > 0 {
			event = eventReturned
			if err := u.Repo.CreateReturn(ctx, tx, r); err != nil {
				return internal(ctx, "failed to save the return", err)
			}
			if err := u.Repo.UpdateLines(ctx, tx, o); err != nil {
				return internal(ctx, "failed to save marketplace order lines", err)
			}
			if err := u.Journals.Post(ctx, tx, entity.LedgerMarketplaceReturn, r.ID); err != nil {
				return err
			}
		}
		if err := u.event(ctx, tx, o, event, r.Note, r.CreatedBy); err != nil {
			return err
		}
		return u.save(ctx, tx, o)
	})
	if err != nil {
		return nil, err
	}
	return u.order(ctx, nil, id)
}

// returnLines fills r and gives the stock to receive, at the batches and costs
// the goods left with.
func (u *Usecase) returnLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder, r *entity.MarketplaceReturn,
	in []entity.MarketplaceReturnLine) ([]stockengine.Line, error) {
	if len(in) == 0 {
		return nil, nil
	}
	moves, err := u.Stock.MovementsByReference(ctx, tx, entity.RefMarketplaceOrder, o.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read stock movements", err)
	}
	// A line may come twice, part fit to sell and part not.
	var back []stockengine.Line
	for i, x := range in {
		field := fmt.Sprintf("lines[%d]", i)
		at := slices.IndexFunc(o.Lines, func(l entity.MarketplaceOrderLine) bool { return l.ID == x.LineID })
		if at < 0 {
			return nil, invalid(field+".line_id", "not a line of this order")
		}
		l := &o.Lines[at]
		if x.Qty < 1 || x.Qty > l.Qty-l.ReturnedQty {
			return nil, invalid(field+".qty", fmt.Sprintf("1 to %d", l.Qty-l.ReturnedQty))
		}
		ln := entity.MarketplaceReturnLine{ID: utils.NewID(), ReturnID: r.ID, LineID: l.ID, Qty: x.Qty, Restock: x.Restock}
		skip, qty := decimal.NewFromInt(int64(l.ReturnedQty)), decimal.NewFromInt(int64(x.Qty))
		for _, m := range moves {
			if m.MovementType != entity.MoveIssue || m.ReferenceLineID == nil || *m.ReferenceLineID != l.ID {
				continue
			}
			passed := decimal.Min(skip, m.QtyBase.Neg())
			skip = skip.Sub(passed)
			take := decimal.Min(qty, m.QtyBase.Neg().Sub(passed))
			if !take.IsPositive() {
				continue
			}
			qty = qty.Sub(take)
			ln.CogsAmount = ln.CogsAmount.Add(take.Mul(m.UnitCost).Round(2))
			if x.Restock {
				cost := m.UnitCost
				back = append(back, stockengine.Line{LineID: &ln.ID, VariantID: m.VariantID, WarehouseID: o.WarehouseID, BatchID: m.BatchID,
					Factor: decimal.NewFromInt(1), Qty: take, UnitCost: &cost})
			}
		}
		l.ReturnedQty += x.Qty
		r.CogsAmount = r.CogsAmount.Add(ln.CogsAmount)
		if !x.Restock {
			r.WrittenOffAmount = r.WrittenOffAmount.Add(ln.CogsAmount)
		}
		r.Lines = append(r.Lines, ln)
	}
	return back, nil
}
