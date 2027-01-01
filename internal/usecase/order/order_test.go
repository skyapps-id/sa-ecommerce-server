package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/token"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// world is the in-memory database the fakes share.
type world struct {
	lastDoc  int
	cart     *entity.Cart
	items    []entity.CartItem
	variants map[string]*entity.ProductVariant
	products map[string]entity.Product
	// branches ship the orders; without any the head office has every variant.
	branches  []entity.BranchStock
	checkouts map[string]*entity.Checkout
	orders    map[string]*entity.Order
	payments  map[string]*entity.Payment
	bookings  []*entity.ShipmentBooking
	// movements logs what the order did to stock: reserve, issue, release, restock.
	movements []string
	history   []entity.OrderStatusHistory
	notes     []entity.PaymentNotification
	// money logs the payments and refunds handed to the cash book.
	money []string
	// awarded are the orders that were handed to loyalty.
	awarded []string
	// flash holds the flash sale items by id; variants carry their live offer.
	flash map[string]*entity.FlashSaleItem
	// autos and vouchers are the promotions; claims counts the uses held by
	// promotion id, usedUp refuses the next claim.
	autos    []entity.Promotion
	vouchers map[string]entity.PromotionVoucherInput
	claims   map[string]int
	held     map[string]map[string]bool
	usedUp   bool
	// mails logs the emails queued for the shopper.
	mails []string
	// snapshots by order item id.
	snapshots map[string]*entity.ProductSnapshot
}

// fakeCatalog shows active products with their variants; the rest of the usecase is not used.
type fakeCatalog struct {
	usecase.ProductUsecase
	w *world
}

func (f fakeCatalog) GetPublic(_ context.Context, id string) (*entity.Product, error) {
	p := f.w.products[id]
	if p.Status != entity.ProductActive {
		return nil, apperror.New(apperror.ProductNotFound, "product not found")
	}
	for _, v := range f.w.variants {
		if v.ProductID == id {
			p.Variants = append(p.Variants, *v)
		}
	}
	return &p, nil
}

type fakeTM struct{}

func (fakeTM) WithTransaction(_ context.Context, fn func(tx *gorm.DB) error) error { return fn(nil) }

type fakeMail struct{ w *world }

func (f fakeMail) Placed(_ context.Context, _ *gorm.DB, orders []*entity.Order, locale string) error {
	if !billOf(orders).IsZero() {
		f.w.mails = append(f.w.mails, "order_placed "+locale)
	}
	return nil
}
func (f fakeMail) Order(_ context.Context, _ *gorm.DB, kind entity.EmailKind, _ *entity.Order, detail string) error {
	f.w.mails = append(f.w.mails, strings.TrimSpace(string(kind)+" "+detail))
	return nil
}

type fakeLoyalty struct{ w *world }

func (fakeLoyalty) Settings(context.Context) (*entity.LoyaltySettings, error) {
	return &entity.LoyaltySettings{}, nil
}
func (f fakeLoyalty) Award(_ context.Context, _ *gorm.DB, _ *entity.LoyaltySettings, orders []*entity.Order) error {
	for _, o := range orders {
		f.w.awarded = append(f.w.awarded, o.OrderNo)
	}
	return nil
}

// Money: what the order flow hands to the cash book.

type fakeMoney struct{ w *world }

// fakeJournals: container/journal_db_test.go checks what is sent.
type fakeJournals struct{}

func (f fakeJournals) Post(context.Context, *gorm.DB, string, string) error    { return nil }
func (f fakeJournals) Reverse(context.Context, *gorm.DB, string, string) error { return nil }
func (f fakeJournals) PostMovement(context.Context, *gorm.DB, *entity.Movement) error {
	return nil
}

func (f fakeMoney) Received(_ context.Context, _ *gorm.DB, _ *entity.Order, p *entity.Payment) error {
	f.w.money = append(f.w.money, "received "+p.Amount.String())
	return nil
}
func (f fakeMoney) Refund(_ context.Context, _ *gorm.DB, _ string, o *entity.Order, in entity.OrderRefundInput) (*entity.OrderRefund, error) {
	f.w.money = append(f.w.money, "refund "+o.Total.String())
	return &entity.OrderRefund{Via: in.Via, Amount: o.Total, CashAccount: "Rekening BCA"}, nil
}
func (f fakeMoney) Of(context.Context, *gorm.DB, *entity.Order) (*entity.OrderMoney, error) {
	return &entity.OrderMoney{}, nil
}

// Carts

type fakeCarts struct{ w *world }

func (f fakeCarts) find() (*entity.Cart, error) {
	if f.w.cart == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return f.w.cart, nil
}
func (f fakeCarts) FindGuest(context.Context, *gorm.DB, string, time.Time) (*entity.Cart, error) {
	return f.find()
}
func (f fakeCarts) FindByCustomer(context.Context, *gorm.DB, string) (*entity.Cart, error) {
	return f.find()
}
func (f fakeCarts) CreateGuest(context.Context, *gorm.DB, *entity.Cart) error { return nil }
func (f fakeCarts) EnsureCustomer(context.Context, *gorm.DB, string) (*entity.Cart, error) {
	return f.find()
}
func (f fakeCarts) Lock(context.Context, *gorm.DB, string) error              { return nil }
func (f fakeCarts) Touch(context.Context, *gorm.DB, string, *time.Time) error { return nil }
func (f fakeCarts) Delete(context.Context, *gorm.DB, string) error {
	f.w.cart, f.w.items = nil, nil
	return nil
}
func (f fakeCarts) SetQuantity(context.Context, *gorm.DB, string, string, int) error { return nil }
func (f fakeCarts) RemoveItem(context.Context, *gorm.DB, string, string) error       { return nil }
func (f fakeCarts) CatalogLine(context.Context, *gorm.DB, string, string) (*entity.CartLine, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f fakeCarts) Lines(context.Context, *gorm.DB, string) ([]entity.CartLine, error) {
	var out []entity.CartLine
	for _, it := range f.w.items {
		v := *f.w.variants[it.VariantID]
		out = append(out, entity.CartLine{Item: it, Variant: v, Product: f.w.products[v.ProductID], CategoryActive: true})
	}
	return out, nil
}

// Stock: the engine's order adapter, whole orders at a time.

type fakeStock struct{ w *world }

var _ usecase.OrderStock = fakeStock{}

func (f fakeStock) Reserve(_ context.Context, _ *gorm.DB, o *entity.Order) (string, error) {
	need := map[string]int{}
	for _, it := range o.Items {
		need[it.VariantID] += it.Quantity
	}
	for id, q := range need {
		if v := f.w.variants[id]; !v.IsActive || v.Available() < q {
			return id, nil
		}
	}
	for id, q := range need {
		f.w.variants[id].StockReserved += q
	}
	f.w.movements = append(f.w.movements, "reserve")
	return "", nil
}
func (f fakeStock) Release(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	for _, it := range o.Items {
		v := f.w.variants[it.VariantID]
		if v.StockReserved < it.Quantity {
			return errors.New("release more than reserved")
		}
		v.StockReserved -= it.Quantity
	}
	f.w.movements = append(f.w.movements, "release")
	return nil
}
func (f fakeStock) Issue(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	for _, it := range o.Items {
		v := f.w.variants[it.VariantID]
		if v.StockReserved < it.Quantity || v.StockOnHand < it.Quantity {
			return errors.New("issue without reservation")
		}
		v.StockReserved -= it.Quantity
		v.StockOnHand -= it.Quantity
	}
	f.w.movements = append(f.w.movements, "issue")
	return nil
}
func (f fakeStock) Restock(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	for _, it := range o.Items {
		f.w.variants[it.VariantID].StockOnHand += it.Quantity
	}
	f.w.movements = append(f.w.movements, "restock")
	return nil
}

// Branches

// hqID is the branch that ships everything unless a test sets world.branches.
const hqID = "00000000-0000-0000-0000-0000000000b1"

type fakeBranches struct {
	repository.BranchRepository
	w *world
}

func (f fakeBranches) Shippers(context.Context, *gorm.DB, []string) ([]entity.BranchStock, error) {
	if f.w.branches != nil {
		return slices.Clone(f.w.branches), nil
	}
	hq := entity.BranchStock{Branch: entity.Branch{ID: hqID, Name: "Pusat", IsHQ: true, IsActive: true}, Available: map[string]int{}}
	for id, v := range f.w.variants {
		hq.Available[id] = v.Available()
	}
	return []entity.BranchStock{hq}, nil
}
func (f fakeBranches) HomeOf(context.Context, string) (lat, lng *float64, err error) {
	return nil, nil, nil
}

// Orders

type fakeOrders struct{ w *world }

func (f fakeOrders) CreateCheckout(_ context.Context, _ *gorm.DB, c *entity.Checkout) error {
	c.ID = utils.NewID()
	cp := *c
	f.w.checkouts[c.ID] = &cp
	return nil
}
func (f fakeOrders) CheckoutByKey(_ context.Context, key string) (*entity.Checkout, error) {
	for _, c := range f.w.checkouts {
		if c.IdempotencyKey == key {
			return c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}
func (f fakeOrders) OfCheckout(_ context.Context, _ *gorm.DB, id string) ([]*entity.Order, error) {
	var out []*entity.Order
	for _, o := range f.w.orders {
		if o.CheckoutID == id {
			out = append(out, f.withPayment(o))
		}
	}
	slices.SortFunc(out, func(a, b *entity.Order) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (f fakeOrders) withPayment(o *entity.Order) *entity.Order {
	cp := *o
	cp.Items = append([]entity.OrderItem{}, o.Items...)
	var latest *entity.Payment
	for _, p := range f.w.payments {
		if p.CheckoutID == o.CheckoutID && (p.PartOf(o.ID).IsPositive() || o.Status == entity.OrderPendingPayment) && (latest == nil || p.InvoiceNo > latest.InvoiceNo) {
			pc := *p
			latest = &pc
		}
	}
	cp.Payment = latest
	for _, b := range f.w.bookings {
		if b.OrderID == o.ID {
			bc := *b
			cp.Booking = &bc
		}
	}
	return &cp
}
func (f fakeOrders) Create(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	o.ID = utils.NewID()
	o.CreatedAt = clock.Now()
	for i := range o.Items {
		o.Items[i].ID, o.Items[i].OrderID = utils.NewID(), o.ID
	}
	for _, it := range o.Items {
		f.w.snapshots[it.ID] = &entity.ProductSnapshot{Product: f.w.products[it.ProductID], CompareAtPrice: it.CompareAtPrice}
	}
	cp := *o
	f.w.orders[o.ID] = &cp
	return nil
}
func (f fakeOrders) ItemSnapshot(_ context.Context, itemID string) (*entity.ProductSnapshot, error) {
	if s := f.w.snapshots[itemID]; s != nil {
		return s, nil
	}
	return nil, gorm.ErrRecordNotFound
}
func (f fakeOrders) FindByNo(_ context.Context, _ *gorm.DB, no string) (*entity.Order, error) {
	for _, o := range f.w.orders {
		if o.OrderNo == no {
			return f.withPayment(o), nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}
func (f fakeOrders) Lock(_ context.Context, _ *gorm.DB, id string) (*entity.Order, error) {
	return f.withPayment(f.w.orders[id]), nil
}
func (f fakeOrders) SetStatus(_ context.Context, _ *gorm.DB, id string, from, to entity.OrderStatus, at time.Time) (bool, error) {
	o := f.w.orders[id]
	if o.Status != from {
		return false, nil
	}
	o.Status = to
	switch to {
	case entity.OrderPaid:
		o.PaidAt = &at
	case entity.OrderShipped:
		o.ShippedAt = &at
	case entity.OrderDelivered:
		o.DeliveredAt = &at
	case entity.OrderCompleted:
		o.CompletedAt = &at
		if o.DeliveredAt == nil {
			o.DeliveredAt = &at
		}
	case entity.OrderCancelled:
		o.CancelledAt = &at
	}
	return true, nil
}
func (f fakeOrders) MarkPaid(_ context.Context, _ *gorm.DB, id string, at time.Time) error {
	f.w.orders[id].PaidAt = &at
	return nil
}
func (f fakeOrders) LeaveTrip(_ context.Context, _ *gorm.DB, id string) error {
	f.w.orders[id].Delivery = nil
	return nil
}
func (f fakeOrders) ForTrips(context.Context, []string) (map[string]*entity.Order, error) {
	return nil, nil
}
func (f fakeOrders) SetCancelReason(_ context.Context, _ *gorm.DB, id, reason string) error {
	f.w.orders[id].CancelReason = reason
	return nil
}
func (f fakeOrders) SaveCancelRequest(_ context.Context, _ *gorm.DB, r *entity.CancelRequest) error {
	cp := *r
	f.w.orders[r.OrderID].CancelRequest = &cp
	return nil
}
func (f fakeOrders) CountCancelRequests(context.Context, int) (int, error) { return 0, nil }
func (f fakeOrders) ClearNeedsRefund(_ context.Context, _ *gorm.DB, id string) error {
	f.w.orders[id].NeedsRefund = false
	return nil
}
func (f fakeOrders) NoByTracking(_ context.Context, courier, tracking string) (string, error) {
	for _, o := range f.w.orders {
		if s := o.Shipment; s != nil && s.TrackingNo == tracking && (courier == "" || s.CourierCode == courier) {
			return o.OrderNo, nil
		}
	}
	return "", gorm.ErrRecordNotFound
}
func (f fakeOrders) CreateInvoice(_ context.Context, _ *gorm.DB, inv *entity.Invoice) error {
	if f.w.orders[inv.OrderID].Invoice != nil {
		return errors.New("already invoiced")
	}
	cp := *inv
	f.w.orders[inv.OrderID].Invoice = &cp
	return nil
}
func (f fakeOrders) SaveShipment(_ context.Context, _ *gorm.DB, s *entity.Shipment) error {
	if s.ID == "" {
		s.ID = utils.NewID()
	}
	cp := *s
	f.w.orders[s.OrderID].Shipment = &cp
	return nil
}
func (f fakeOrders) AddShipmentEvent(_ context.Context, _ *gorm.DB, e *entity.ShipmentEvent) error {
	s := f.w.orders[e.OrderID].Shipment
	for _, x := range s.Events {
		if x.Status == e.Status && x.Location == e.Location && x.HappenedAt.Equal(e.HappenedAt) {
			return nil
		}
	}
	s.Events = append([]entity.ShipmentEvent{*e}, s.Events...)
	return nil
}
func (f fakeOrders) MoveShipmentEvents(_ context.Context, _ *gorm.DB, orderID, from, to string) error {
	for i, e := range f.w.orders[orderID].Shipment.Events {
		if e.TrackingNo == from {
			f.w.orders[orderID].Shipment.Events[i].TrackingNo = to
		}
	}
	return nil
}
func (f fakeOrders) ListAdmin(context.Context, entity.AdminOrderFilter) ([]entity.Order, bool, error) {
	return nil, false, nil
}
func (f fakeOrders) CountByStatus(context.Context) (map[entity.OrderStatus]int, int, error) {
	return map[entity.OrderStatus]int{}, 0, nil
}
func (f fakeOrders) DueForCompletion(_ context.Context, _ *gorm.DB, before time.Time, skip []string) (string, error) {
	first := ""
	for id, o := range f.w.orders {
		if o.Status == entity.OrderDelivered && o.DeliveredAt != nil && o.DeliveredAt.Before(before) && !slices.Contains(skip, id) && (first == "" || id < first) {
			first = id
		}
	}
	return first, nil
}
func (f fakeOrders) MarkNeedsRefund(_ context.Context, _ *gorm.DB, id string) error {
	f.w.orders[id].NeedsRefund = true
	return nil
}
func (f fakeOrders) SaveRefundAccount(_ context.Context, _ *gorm.DB, a *entity.RefundBankAccount) error {
	cp := *a
	f.w.orders[a.OrderID].RefundAccount = &cp
	return nil
}
func (f fakeOrders) ListRefunds(context.Context, entity.RefundFilter) ([]entity.RefundRow, bool, error) {
	return nil, false, nil
}
func (f fakeOrders) Head(_ context.Context, id string) (*entity.Order, error) {
	return f.w.orders[id], nil
}
func (f fakeOrders) AddHistory(_ context.Context, _ *gorm.DB, h *entity.OrderStatusHistory) error {
	f.w.history = append(f.w.history, *h)
	return nil
}
func (f fakeOrders) CountTransferReviews(context.Context, int) (int, error) { return 0, nil }
func (f fakeOrders) SetUniqueCode(_ context.Context, _ *gorm.DB, id string, code decimal.Decimal) error {
	withCode(f.w.orders[id], code)
	return nil
}
func (f fakeOrders) ExtendExpiry(_ context.Context, _ *gorm.DB, checkoutID string, until time.Time) error {
	for _, o := range f.w.orders {
		if o.CheckoutID == checkoutID {
			o.ExpiresAt = until
		}
	}
	return nil
}
func (f fakeOrders) ListByCustomer(context.Context, entity.CustomerOrderFilter) ([]entity.Order, bool, error) {
	return nil, false, nil
}
func (f fakeOrders) CountByTab(context.Context, string, string) (map[entity.OrderTab]int, error) {
	return map[entity.OrderTab]int{}, nil
}
func (f fakeOrders) DueForExpiry(_ context.Context, _ *gorm.DB, now time.Time, skip []string) (string, error) {
	first := ""
	for _, o := range f.w.orders {
		id := o.CheckoutID
		if o.Status == entity.OrderPendingPayment && o.ExpiresAt.Before(now) && !slices.Contains(skip, id) && (first == "" || id < first) {
			first = id
		}
	}
	return first, nil
}

// Payments

type fakePayments struct{ w *world }

func (f fakePayments) TakenTransfers(context.Context, *gorm.DB, string, decimal.Decimal, decimal.Decimal, time.Time) (map[string]bool, error) {
	out := map[string]bool{}
	for _, p := range f.w.payments {
		if p.Transfer != nil {
			out[p.Transfer.Amount.StringFixed(0)] = true
		}
	}
	return out, nil
}
func (f fakePayments) SaveTransfer(ctx context.Context, tx *gorm.DB, p *entity.Payment) error {
	return f.Update(ctx, tx, p)
}
func (f fakePayments) SaveTransferProof(context.Context, *gorm.DB, string, string, []byte) error {
	return nil
}
func (f fakePayments) TransferProof(context.Context, string) (string, []byte, error) {
	return "", nil, gorm.ErrRecordNotFound
}

// fakeTransfers are the accounts offered; none unless a test sets them.
type fakeTransfers struct{ accounts []entity.CashAccount }

func (f *fakeTransfers) Accounts(context.Context) ([]entity.CashAccount, error) {
	return f.accounts, nil
}

func (f fakePayments) Create(_ context.Context, _ *gorm.DB, p *entity.Payment) error {
	p.ID = utils.NewID()
	cp := *p
	f.w.payments[p.InvoiceNo] = &cp
	return nil
}
func (f fakePayments) FindByInvoice(_ context.Context, _ *gorm.DB, provider, invoice string) (*entity.Payment, error) {
	p, ok := f.w.payments[invoice]
	if !ok || p.Provider != "" && p.Provider != provider {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *p
	return &cp, nil
}
func (f fakePayments) InvoiceByCode(_ context.Context, _, code string) (string, error) {
	for _, p := range f.w.payments {
		if p.Code == code {
			return p.InvoiceNo, nil
		}
	}
	return "", gorm.ErrRecordNotFound
}
func (f fakePayments) CountForCheckout(_ context.Context, _ *gorm.DB, checkoutID string) (int64, error) {
	n := int64(0)
	for _, p := range f.w.payments {
		if p.CheckoutID == checkoutID {
			n++
		}
	}
	return n, nil
}
func (f fakePayments) Update(_ context.Context, _ *gorm.DB, p *entity.Payment) error {
	cp := *p
	f.w.payments[p.InvoiceNo] = &cp
	return nil
}
func (f fakePayments) Unsettled(_ context.Context, provider string, after, before, expired time.Time, _ int) ([]entity.Payment, error) {
	out := []entity.Payment{}
	for _, p := range f.w.payments {
		if p.Provider == provider && (p.Status == entity.PaymentPending || p.Status == entity.PaymentExpired) &&
			p.CreatedAt.After(after) && p.CreatedAt.Before(before) && p.ExpiresAt.After(expired) {
			out = append(out, *p)
		}
	}
	return out, nil
}
func (f fakePayments) ExpirePending(_ context.Context, _ *gorm.DB, orderID string, _ time.Time) error {
	for _, p := range f.w.payments {
		if p.PartOf(orderID).IsPositive() && p.Status == entity.PaymentPending {
			p.Status = entity.PaymentExpired
		}
	}
	return nil
}
func (f fakePayments) RecordNotification(_ context.Context, n *entity.PaymentNotification) error {
	n.ID = utils.NewID()
	f.w.notes = append(f.w.notes, *n)
	return nil
}
func (f fakePayments) FinishNotification(context.Context, string, time.Time, string) error {
	return nil
}

// Accounts and shipping

type fakeAccounts struct{ usecase.AccountUsecase }

// Get knows two kinds of accounts: with a phone number, and "no-phone".
func (fakeAccounts) Get(_ context.Context, id string) (*entity.Customer, error) {
	c := &entity.Customer{ID: id, Name: "Siti", Email: "siti@example.com"}
	if id != "no-phone" {
		phone := "081111111111"
		c.Phone = &phone
	}
	return c, nil
}

func (fakeAccounts) CheckAddress(_ context.Context, a entity.Address, needPin bool) (entity.Address, error) {
	if a.RegionCode == "" {
		return a, apperror.New(apperror.ValidationFailed, "invalid region_code")
	}
	if needPin && a.Latitude == nil {
		return a, apperror.New(apperror.ValidationFailed, "invalid latitude")
	}
	a.City = "Kota Bandung"
	return a, nil
}

func (fakeAccounts) CheckBankAccount(a entity.BankAccount) (entity.BankAccount, error) {
	if a.AccountNumber == "" {
		return a, apperror.New(apperror.ValidationFailed, "invalid account_number")
	}
	a.BankName = "BCA"
	return a, nil
}

func (fakeAccounts) DefaultBankAccount(context.Context, *gorm.DB, string) (*entity.BankAccount, error) {
	return nil, nil
}

func (fakeAccounts) FindAddress(context.Context, string, string) (*entity.Address, error) {
	return nil, apperror.New(apperror.AddressNotFound, "address not found")
}

type fakeShipping struct{ usecase.ShippingUsecase }

func (fakeShipping) Options(_ context.Context, _ string, dest *shipping.Location, _ int, _ decimal.Decimal) ([]entity.ShippingRate, error) {
	out := []entity.ShippingRate{}
	if dest != nil {
		out = append(out, entity.ShippingRate{CourierCode: "kilat", CourierName: "Kilat", ServiceCode: "REG",
			ServiceName: "Reguler", Price: rp(18000), Etd: "2-3", Provider: "sandbox", Group: entity.ServiceRegular})
	}
	return append(out, entity.ShippingRate{CourierCode: entity.CourierPickup, CourierName: "Ambil di toko",
		ServiceCode: "PICKUP", Price: decimal.Zero}), nil
}

func (fakeShipping) Settings(context.Context, string) (*entity.ShippingSettings, error) {
	return &entity.ShippingSettings{Origin: entity.ShippingOrigin{ContactName: "Toko", Phone: "0812", AddressLine: "Jl. A 1",
		RegionCode: "32.73.01.1002", PostalCode: "40153"}}, nil
}

type fakeBookings struct{ w *world }

func (f fakeBookings) Create(_ context.Context, _ *gorm.DB, b *entity.ShipmentBooking) error {
	b.ID, b.CreatedAt, b.UpdatedAt = utils.NewID(), clock.Now(), clock.Now()
	cp := *b
	f.w.bookings = append(f.w.bookings, &cp)
	return nil
}
func (f fakeBookings) Update(_ context.Context, _ *gorm.DB, b *entity.ShipmentBooking) error {
	for _, x := range f.w.bookings {
		if x.ID == b.ID {
			*x = *b
			x.UpdatedAt = clock.Now()
		}
	}
	return nil
}
func (f fakeBookings) CountForOrder(_ context.Context, _ *gorm.DB, orderID string) (int64, error) {
	var n int64
	for _, x := range f.w.bookings {
		if x.OrderID == orderID {
			n++
		}
	}
	return n, nil
}
func (f fakeBookings) Find(_ context.Context, provider, ref, reference, tracking string) (*entity.ShipmentBooking, error) {
	for _, x := range f.w.bookings {
		if x.Provider == provider && (ref != "" && x.ProviderRef == ref || reference != "" && x.Reference == reference ||
			tracking != "" && x.TrackingNo == tracking) {
			cp := *x
			return &cp, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}
func (f fakeBookings) ClaimOpen(context.Context, string, time.Time, time.Time, int) ([]entity.ShipmentBooking, error) {
	out := []entity.ShipmentBooking{}
	for _, x := range f.w.bookings {
		if x.Open() {
			out = append(out, *x)
		}
	}
	return out, nil
}

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

const cartToken = "guest-cart-token"

type fixture struct {
	gate    *fakeGate
	banks   *fakeTransfers
	t       *testing.T
	w       *world
	uc      *Usecase
	gw      *paymentsandbox.Gateway
	courier *shippingsandbox.Carrier
	v1      string // Rp 50.000, 5 in stock
	v2      string // Rp 25.000, 1 in stock
}

type fakeNumbers struct{}

type fakeDocs struct{ w *world }

func (f fakeDocs) Next(_ context.Context, _ *gorm.DB, t entity.DocType, day time.Time) (string, error) {
	f.w.lastDoc++
	return fmt.Sprintf("%s-%s-%d", t, day.Format("2006"), f.w.lastDoc), nil
}

func (fakeNumbers) NextOrder(_ context.Context, day time.Time) (string, error) {
	return "SA-" + day.Format("060102") + "-" + utils.NewID()[31:], nil
}

type fakeGate struct{ closed bool }

func (g *fakeGate) TakesOrders(context.Context) error {
	if g.closed {
		return apperror.New(apperror.CatalogMode, "closed")
	}
	return nil
}

func TestCatalogModeClosesCheckout(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	const key = "catalog-key-0000001"
	placed := f.place(key)
	f.gate.closed = true
	if again, err := f.uc.Place(ctx, f.input(key)); err != nil || again.Order.ID != placed.Order.ID {
		t.Fatalf("the retry of a placed order = %+v, %v", again, err)
	}
	for name, err := range map[string]error{
		"place": func() error { _, err := f.uc.Place(ctx, f.input("catalog-key-0000002")); return err }(),
		"quote": func() error { _, err := f.uc.Quote(ctx, f.input(key).Owner, nil, nil, nil); return err }(),
	} {
		var e *apperror.AppError
		if !errors.As(err, &e) || e.BizCode != apperror.CatalogMode {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	w := &world{variants: map[string]*entity.ProductVariant{}, products: map[string]entity.Product{},
		checkouts: map[string]*entity.Checkout{}, orders: map[string]*entity.Order{}, payments: map[string]*entity.Payment{},
		snapshots: map[string]*entity.ProductSnapshot{}}
	p := entity.Product{ID: utils.NewID(), Name: "Kaos", Slug: "kaos", Status: entity.ProductActive}
	w.products[p.ID] = p
	f := &fixture{t: t, w: w, v1: utils.NewID(), v2: utils.NewID()}
	w.variants[f.v1] = &entity.ProductVariant{ID: f.v1, ProductID: p.ID, SKU: "K-1", Price: rp(50000),
		WeightGram: 200, StockOnHand: 5, IsActive: true}
	w.variants[f.v2] = &entity.ProductVariant{ID: f.v2, ProductID: p.ID, SKU: "K-2", Price: rp(25000),
		WeightGram: 300, StockOnHand: 1, IsActive: true}
	hash := token.Hash(cartToken)
	w.cart = &entity.Cart{ID: utils.NewID(), TokenHash: &hash}
	w.items = []entity.CartItem{{VariantID: f.v1, Quantity: 2}, {VariantID: f.v2, Quantity: 1}}

	f.gw = paymentsandbox.New("test-secret", "http://api.test")
	f.courier = shippingsandbox.New("test-secret", "http://api.test")
	f.gate, f.banks = &fakeGate{}, &fakeTransfers{}
	f.uc = NewUsecase(Deps{
		Gate: f.gate, Transfers: f.banks,
		Orders: fakeOrders{w}, Payments: fakePayments{w}, Bookings: fakeBookings{w}, Carts: fakeCarts{w}, Branches: fakeBranches{w: w}, Stock: fakeStock{w}, Flash: fakeFlash{w},
		Promotions: fakePromotions{w},
		Catalog:    fakeCatalog{w: w},
		Accounts:   fakeAccounts{}, Shipping: fakeShipping{}, Gateways: payment.Only(f.gw), Carriers: shipping.Only(f.courier), TM: fakeTM{},
		Money: fakeMoney{w}, Loyalty: fakeLoyalty{w}, Numbers: fakeNumbers{}, Documents: fakeDocs{w}, Mail: fakeMail{w}, Journals: fakeJournals{},
	}, Config{PaymentTTL: time.Hour, TokenSecret: []byte("0123456789abcdef0123456789abcdef"), FrontURL: "http://shop.test"})
	return f
}

// input is a guest checkout of the whole cart by courier: 125.000 + 18.000.
func (f *fixture) input(key string) usecase.CheckoutInput {
	return usecase.CheckoutInput{
		Owner:       usecase.CartOwner{Token: cartToken},
		ContactName: "Budi", Email: "Budi@Example.com", Phone: "0812-3456-7890",
		Destination: &usecase.Destination{Address: &entity.Address{RecipientName: "Budi", Phone: "081234567890",
			AddressLine: "Jl. Mawar 1", RegionCode: "32.73.01.1001", PostalCode: "40153",
			Latitude: ptr(-6.87), Longitude: ptr(107.59)}},
		Shipments: ships("kilat", "REG"), ExpectedTotal: rp(143000),
		IdempotencyKey: key, Locale: "en", PaymentMethod: "SANDBOX_CARD",
	}
}

// ships is one parcel from the head office.
func ships(courier, service string) []usecase.ShipmentChoice {
	return []usecase.ShipmentChoice{{BranchID: hqID, CourierCode: courier, ServiceCode: service}}
}

func (f *fixture) place(key string) *usecase.PlacedOrder {
	f.t.Helper()
	placed, err := f.uc.Place(context.Background(), f.input(key))
	if err != nil {
		f.t.Fatalf("place: %v", err)
	}
	return placed
}

func (f *fixture) notify(invoice, status string, amount int64) error {
	n, err := f.gw.Notify(paymentsandbox.Body{InvoiceNo: invoice, Status: status, Amount: rp(amount).String(), Method: "SANDBOX_QRIS"})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.uc.HandlePaymentNotification(context.Background(), "sandbox", n)
}

func codeOf(err error) string {
	var e *apperror.AppError
	if errors.As(err, &e) {
		return e.BizCode
	}
	return ""
}

func TestPlaceReservesAndStartsPayment(t *testing.T) {
	f := newFixture(t)
	placed := f.place("key-0000000000000001")
	o := placed.Order
	if o.Status != entity.OrderPendingPayment || !o.Total.Equal(rp(143000)) || o.Email != "budi@example.com" {
		t.Fatalf("order = %+v", o)
	}
	if o.Address == nil || o.Address.City != "Kota Bandung" || o.TotalWeightGram != 700 {
		t.Fatalf("address or weight wrong: %+v", o)
	}
	if f.w.variants[f.v1].StockReserved != 2 || f.w.variants[f.v2].StockReserved != 1 {
		t.Fatal("stock not reserved")
	}
	if f.w.cart != nil {
		t.Fatal("cart not emptied")
	}
	if placed.RedirectURL != "http://api.test/v1/sandbox/payments/"+o.OrderNo+"-P1" {
		t.Fatalf("redirect = %q", placed.RedirectURL)
	}
	if ret, _ := f.gw.ReturnURL(o.OrderNo + "-P1"); ret != "http://shop.test/en/orders/"+o.OrderNo {
		t.Fatalf("return url = %q", ret)
	}
	if len(f.w.movements) != 1 || f.w.movements[0] != "reserve" {
		t.Fatalf("movements = %+v", f.w.movements)
	}

	// The access token opens the order; a wrong one does not.
	if _, err := f.uc.Get(context.Background(), o.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Get(context.Background(), o.OrderNo, usecase.OrderAccess{Token: "nope"}); codeOf(err) != apperror.OrderNotFound {
		t.Fatalf("wrong token: %v", err)
	}
}

// A virtual account or QRIS is paid with a code the store shows; another
// method closes the code before it.
func TestPaymentCodes(t *testing.T) {
	f := newFixture(t)
	in := f.input("key-code-00000000001")
	in.PaymentMethod = "SANDBOX_VA_BCA"
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	o, va := placed.Order, placed.Order.Payment
	if placed.RedirectURL != "" || va.CodeKind != payment.KindVA || len(va.Code) != 16 {
		t.Fatalf("va = %q, %+v", placed.RedirectURL, va)
	}
	access := usecase.OrderAccess{Token: placed.AccessToken}
	pay := func(method string) (*entity.Payment, error) {
		return f.uc.Pay(context.Background(), o.OrderNo, access, method, "id")
	}
	for _, m := range []string{"", "SANDBOX_VA_BCA"} { // the same code, not a new one
		if p, err := pay(m); err != nil || p.Code != va.Code {
			t.Fatalf("pay %q = %+v, %v", m, p, err)
		}
	}
	if _, err := pay("CASH"); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("unknown method: %v", err)
	}
	qr, err := pay("SANDBOX_QRIS")
	if err != nil || qr.CodeKind != payment.KindQRIS || qr.InvoiceNo != o.OrderNo+"-P2" {
		t.Fatalf("qris = %+v, %v", qr, err)
	}
	if got := f.w.payments[va.InvoiceNo].Status; got != entity.PaymentExpired {
		t.Fatalf("old code is %s", got)
	}

	// The simulator takes a number as printed, in groups of four.
	grouped := va.Code[:4] + " " + va.Code[4:]
	if _, p, err := f.uc.FindPaymentByCode(context.Background(), "sandbox", grouped); err != nil || p.InvoiceNo != va.InvoiceNo {
		t.Fatalf("by code = %+v, %v", p, err)
	}
	if _, _, err := f.uc.FindPaymentByCode(context.Background(), "sandbox", "9901"); codeOf(err) != apperror.OrderNotFound {
		t.Fatalf("unknown code: %v", err)
	}

	// Money sent to the closed code still pays the order.
	if err := f.notify(va.InvoiceNo, payment.StatusPaid, 143000); err != nil {
		t.Fatal(err)
	}
	if got := f.w.orders[o.ID].Status; got != entity.OrderPaid {
		t.Fatalf("order is %s", got)
	}
	if _, err := pay("SANDBOX_VA_BRI"); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("paying a paid order: %v", err)
	}
}

// Without a method the order is placed and its page asks for one.
func TestPlaceWithoutMethod(t *testing.T) {
	f := newFixture(t)
	in := f.input("key-nomethod-0000001")
	in.PaymentMethod = ""
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil || placed.RedirectURL != "" || placed.Order.Payment != nil {
		t.Fatalf("placed = %+v, %v", placed, err)
	}
	_, err = f.uc.Pay(context.Background(), placed.Order.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}, "", "id")
	if codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("pay without method: %v", err)
	}
}

func TestPlaceIsIdempotent(t *testing.T) {
	f := newFixture(t)
	first := f.place("key-0000000000000002")
	again := f.place("key-0000000000000002")
	if again.Order.OrderNo != first.Order.OrderNo || again.AccessToken != first.AccessToken {
		t.Fatal("same key made another order")
	}
	if again.RedirectURL != first.RedirectURL {
		t.Fatal("replay lost the payment page")
	}
	in := f.input("key-0000000000000002")
	in.Owner = usecase.CartOwner{CustomerID: utils.NewID()}
	if _, err := f.uc.Place(context.Background(), in); codeOf(err) != apperror.IdempotencyConflict {
		t.Fatalf("another owner reusing the key: %v", err)
	}
}

func TestAccountOrderUsesTheAccountsContact(t *testing.T) {
	for id, phone := range map[string]string{"with-phone": "081111111111", "no-phone": "081234567890"} {
		f := newFixture(t)
		in := f.input("key-account-00000001")
		in.Owner = usecase.CartOwner{CustomerID: id}
		placed, err := f.uc.Place(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		if o := placed.Order; o.ContactName != "Siti" || o.Email != "siti@example.com" || o.Phone != phone {
			t.Errorf("%s: contact %q %q %q", id, o.ContactName, o.Email, o.Phone)
		}
	}
}

func TestPlaceRejects(t *testing.T) {
	cases := map[string]struct {
		change func(*fixture, *usecase.CheckoutInput)
		code   string
	}{
		"bad key":         {func(_ *fixture, in *usecase.CheckoutInput) { in.IdempotencyKey = "short" }, apperror.ValidationFailed},
		"bad email":       {func(_ *fixture, in *usecase.CheckoutInput) { in.Email = "budi" }, apperror.ValidationFailed},
		"total changed":   {func(_ *fixture, in *usecase.CheckoutInput) { in.ExpectedTotal = rp(140000) }, apperror.PriceChanged},
		"unknown courier": {func(_ *fixture, in *usecase.CheckoutInput) { in.Shipments = ships("jne", "REG") }, apperror.ShippingUnavailable},
		"no address": {func(_ *fixture, in *usecase.CheckoutInput) {
			in.Destination = nil
		}, apperror.ValidationFailed},
		"no pin": {func(_ *fixture, in *usecase.CheckoutInput) {
			in.Destination.Address.Latitude, in.Destination.Address.Longitude = nil, nil
		}, apperror.ValidationFailed},
		"unknown payment method": {func(_ *fixture, in *usecase.CheckoutInput) { in.PaymentMethod = "CASH" }, apperror.ValidationFailed},
		"empty cart":             {func(f *fixture, _ *usecase.CheckoutInput) { f.w.items = nil }, apperror.CartEmpty},
		"out of stock":           {func(f *fixture, _ *usecase.CheckoutInput) { f.w.variants[f.v2].StockReserved = 1 }, apperror.CartNotReady},
		"inactive": {func(f *fixture, _ *usecase.CheckoutInput) {
			f.w.variants[f.v1].IsActive = false
		}, apperror.CartNotReady},
	}
	for name, c := range cases {
		f := newFixture(t)
		in := f.input("key-reject-000000001")
		c.change(f, &in)
		if _, err := f.uc.Place(context.Background(), in); codeOf(err) != c.code {
			t.Errorf("%s: err = %v, want %s", name, err, c.code)
		}
	}
}

func TestPickupNeedsNoAddress(t *testing.T) {
	f := newFixture(t)
	in := f.input("key-pickup-000000001")
	in.Destination = nil
	in.Shipments, in.ExpectedTotal = ships(entity.CourierPickup, "PICKUP"), rp(125000)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if placed.Order.Address != nil || !placed.Order.ShippingCost.IsZero() {
		t.Fatalf("pick-up order = %+v", placed.Order)
	}
}

func TestPaidNotificationCommitsStockOnce(t *testing.T) {
	f := newFixture(t)
	o := f.place("key-0000000000000003").Order
	inv := o.OrderNo + "-P1"
	for range 2 { // providers resend; the second must change nothing
		if err := f.notify(inv, payment.StatusPaid, 143000); err != nil {
			t.Fatal(err)
		}
	}
	got := f.w.orders[o.ID]
	if got.Status != entity.OrderPaid || got.PaidAt == nil || got.NeedsRefund {
		t.Fatalf("order = %+v", got)
	}
	v1 := f.w.variants[f.v1]
	if v1.StockOnHand != 3 || v1.StockReserved != 0 {
		t.Fatalf("v1 stock = %d on hand, %d reserved", v1.StockOnHand, v1.StockReserved)
	}
	if p := f.w.payments[inv]; p.Status != entity.PaymentPaid || p.Method == nil || *p.Method != "SANDBOX_QRIS" {
		t.Fatalf("payment = %+v", p)
	}
	if len(f.w.notes) != 2 || !f.w.notes[0].SignatureValid {
		t.Fatalf("notifications not all recorded: %+v", f.w.notes)
	}
}

func TestNotificationChecks(t *testing.T) {
	f := newFixture(t)
	o := f.place("key-0000000000000004").Order
	inv := o.OrderNo + "-P1"
	if err := f.notify(inv, payment.StatusPaid, 1000); codeOf(err) != apperror.PaymentAmountMismatch {
		t.Fatalf("wrong amount: %v", err)
	}
	forged, _ := paymentsandbox.New("other-secret", "").Notify(paymentsandbox.Body{InvoiceNo: inv, Status: "paid", Amount: "143000"})
	if err := f.uc.HandlePaymentNotification(context.Background(), "sandbox", forged); codeOf(err) != apperror.PaymentSignatureInvalid {
		t.Fatalf("forged: %v", err)
	}
	if err := f.uc.HandlePaymentNotification(context.Background(), "doku", forged); codeOf(err) != apperror.NotFound {
		t.Fatalf("other provider: %v", err)
	}
	if f.w.orders[o.ID].Status != entity.OrderPendingPayment {
		t.Fatal("a rejected callback changed the order")
	}
	if last := f.w.notes[len(f.w.notes)-1]; last.SignatureValid {
		t.Fatal("forged callback stored as valid")
	}

	// A failed attempt leaves the order waiting; paying again opens a new attempt.
	if err := f.notify(inv, payment.StatusFailed, 143000); err != nil {
		t.Fatal(err)
	}
	p, err := f.uc.Pay(context.Background(), o.OrderNo, usecase.OrderAccess{Token: f.uc.AccessToken(o)}, "SANDBOX_CARD", "id")
	if err != nil || p.InvoiceNo != o.OrderNo+"-P2" {
		t.Fatalf("retry = %+v, %v", p, err)
	}
}

func TestExpiryReleasesAndLatePayment(t *testing.T) {
	f := newFixture(t)
	o := f.place("key-0000000000000005").Order
	defer clock.Set(nil)
	clock.Set(func() time.Time { return time.Now().Add(2 * time.Hour) })

	n, err := f.uc.ExpireDue(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if f.w.orders[o.ID].Status != entity.OrderExpired || f.w.variants[f.v1].StockReserved != 0 {
		t.Fatal("expiry did not release the stock")
	}
	if f.w.payments[o.OrderNo+"-P1"].Status != entity.PaymentExpired {
		t.Fatal("pending attempt not expired")
	}

	// Paid late while stock is still there: the order is filled.
	if err := f.notify(o.OrderNo+"-P1", payment.StatusPaid, 143000); err != nil {
		t.Fatal(err)
	}
	if got := f.w.orders[o.ID]; got.Status != entity.OrderPaid || got.NeedsRefund {
		t.Fatalf("late payment = %+v", got)
	}
	if v := f.w.variants[f.v2]; v.StockOnHand != 0 || v.StockReserved != 0 {
		t.Fatalf("v2 = %+v", v)
	}
}

func TestLatePaymentWithoutStockNeedsRefund(t *testing.T) {
	f := newFixture(t)
	o := f.place("key-0000000000000006").Order
	if _, err := f.uc.Cancel(context.Background(), o.OrderNo, usecase.OrderAccess{Token: f.uc.AccessToken(o)}, usecase.CancelInput{}); err != nil {
		t.Fatal(err)
	}
	if f.w.variants[f.v2].StockReserved != 0 {
		t.Fatal("cancel did not release")
	}
	if _, err := f.uc.Cancel(context.Background(), o.OrderNo, usecase.OrderAccess{Token: f.uc.AccessToken(o)}, usecase.CancelInput{}); codeOf(err) != apperror.OrderInvalidTransition {
		t.Fatalf("cancel twice: %v", err)
	}
	// The shopper had already paid at the provider: flag it, keep it cancelled.
	if err := f.notify(o.OrderNo+"-P1", payment.StatusPaid, 143000); err != nil {
		t.Fatal(err)
	}
	if got := f.w.orders[o.ID]; got.Status != entity.OrderCancelled || !got.NeedsRefund {
		t.Fatalf("paid after cancel = %+v", got)
	}
	if f.w.variants[f.v1].StockOnHand != 5 {
		t.Fatal("stock taken for a cancelled order")
	}
}

// takenNumbers hands out numbers in turn.
type takenNumbers struct {
	list []string
	days []string
}

func (n *takenNumbers) NextOrder(_ context.Context, day time.Time) (string, error) {
	no := n.list[min(len(n.days), len(n.list)-1)]
	n.days = append(n.days, day.Format("060102"))
	return no, nil
}

// clashingOrders refuses the numbers in taken, like the unique index.
type clashingOrders struct {
	fakeOrders
	taken string
}

func (r clashingOrders) Create(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if o.OrderNo == r.taken {
		return &pgconn.PgError{Code: "23505", ConstraintName: "orders_order_no_key"}
	}
	return r.fakeOrders.Create(ctx, tx, o)
}

func TestPlaceTriesAnotherNumber(t *testing.T) {
	f := newFixture(t)
	numbers := &takenNumbers{list: []string{"A-P1", "A-P2"}}
	f.uc.Numbers, f.uc.Orders = numbers, clashingOrders{fakeOrders{f.w}, "A-P1"}
	placed, err := f.uc.Place(context.Background(), f.input("key-number-taken-1"))
	if err != nil || placed.Order.OrderNo != "A-P2" || len(numbers.days) != 2 {
		t.Fatalf("placed %+v %v after %v", placed, err, numbers.days)
	}
	// "-P" inside the order number does not confuse the payment page.
	o, _, err := f.uc.FindPayment(context.Background(), "sandbox", "A-P2-P1")
	if err != nil || o.OrderNo != "A-P2" {
		t.Fatalf("payment of %v %v", o, err)
	}

	f = newFixture(t)
	numbers = &takenNumbers{list: []string{"A-P1"}}
	f.uc.Numbers, f.uc.Orders = numbers, clashingOrders{fakeOrders{f.w}, "A-P1"}
	if _, err := f.uc.Place(context.Background(), f.input("key-number-taken-2")); err == nil || len(numbers.days) != maxNumberTries {
		t.Fatalf("err %v after %d tries", err, len(numbers.days))
	}
}

func ptr(v float64) *float64 { return &v }

func TestInvoiceIsIssuedOncePaid(t *testing.T) {
	f := newFixture(t)
	placed := f.place("key-invoice-0000001")
	o, no := f.w.orders[placed.Order.ID], placed.Order.OrderNo+"-P1"
	if o.Invoice != nil {
		t.Fatalf("unpaid order has invoice %+v", o.Invoice)
	}
	if err := f.notify(no, payment.StatusFailed, 143000); err != nil || o.Invoice != nil {
		t.Fatalf("failed payment: %v, %+v", err, o.Invoice)
	}
	for range 2 { // the provider sends it twice
		if err := f.notify(no, payment.StatusPaid, 143000); err != nil {
			t.Fatal(err)
		}
	}
	if o.Invoice == nil || !strings.HasPrefix(o.Invoice.Number, "SALES_INVOICE-") || f.w.lastDoc != 1 {
		t.Fatalf("invoice = %+v, %d numbers used", o.Invoice, f.w.lastDoc)
	}
}

func TestOrderedItemKeepsWhatWasBought(t *testing.T) {
	f := newFixture(t)
	compare := rp(60000)
	f.w.variants[f.v1].CompareAtPrice = &compare
	placed := f.place("key-snapshot-000001")
	access := usecase.OrderAccess{Token: placed.AccessToken}
	get := func(a usecase.OrderAccess, variant string) (*usecase.OrderedItem, error) {
		return f.uc.OrderedItem(context.Background(), placed.Order.OrderNo, a, variant)
	}

	// The store renames the product and raises the price.
	pid := f.w.variants[f.v1].ProductID
	p := f.w.products[pid]
	p.Name = "Kaos Baru"
	f.w.products[pid] = p
	f.w.variants[f.v1].Price = rp(70000)

	it, err := get(access, f.v1)
	if err != nil {
		t.Fatal(err)
	}
	if it.Snapshot.Product.Name != "Kaos" || !it.Item.Price.Equal(rp(50000)) || !it.Snapshot.CompareAtPrice.Equal(compare) {
		t.Fatalf("snapshot = %+v at %s", it.Snapshot, it.Item.Price)
	}
	if it.Live == nil || it.Live.Name != "Kaos Baru" {
		t.Fatalf("live = %+v", it.Live)
	}

	for name, err := range map[string]error{
		"no token":     second(get(usecase.OrderAccess{}, f.v1)),
		"another item": second(get(access, utils.NewID())),
	} {
		if codeOf(err) != apperror.OrderNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}

	// No longer sold, and ordered before snapshots: still opens.
	p.Status = entity.ProductArchived
	f.w.products[pid] = p
	clear(f.w.snapshots)
	if it, err = get(access, f.v1); err != nil || it.Live != nil || it.Snapshot != nil {
		t.Fatalf("archived: %+v, %v", it, err)
	}
}

func second[T any](_ T, err error) error { return err }
