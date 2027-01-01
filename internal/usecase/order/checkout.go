package order

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/token"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

const (
	maxNameLen = 100
	maxNoteLen = 300
)

var idempotencyKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,100}$`)

// cartState is the cart as checkout reads it: every line must be buyable.
type cartState struct {
	cart     *entity.Cart
	lines    []entity.CartLine
	subtotal decimal.Decimal
	weight   int
}

// loadCart reads the owner's cart (a customer's, else the guest's) and
// refuses an empty cart or one with lines that cannot be bought as they stand.
func (u *Usecase) loadCart(ctx context.Context, tx *gorm.DB, owner usecase.CartOwner) (*cartState, error) {
	var cart *entity.Cart
	var err error
	switch {
	case owner.CustomerID != "":
		cart, err = u.Carts.FindByCustomer(ctx, tx, owner.CustomerID)
	case owner.Token != "":
		cart, err = u.Carts.FindGuest(ctx, tx, token.Hash(owner.Token), clock.Now())
	default:
		err = gorm.ErrRecordNotFound
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.New(apperror.CartEmpty, "the cart is empty")
	}
	if err != nil {
		return nil, err
	}
	if tx != nil {
		if err := u.Carts.Lock(ctx, tx, cart.ID); err != nil {
			return nil, err
		}
	}
	lines, err := u.Carts.Lines(ctx, tx, cart.ID)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, apperror.New(apperror.CartEmpty, "the cart is empty")
	}
	view := entity.CartView{Cart: cart, Lines: lines}
	if view.HasProblems() {
		return nil, apperror.New(apperror.CartNotReady, "some items cannot be bought as they are; review the cart")
	}
	return &cartState{cart: cart, lines: lines, subtotal: view.Subtotal(), weight: view.WeightGram()}, nil
}

// destination resolves where the order goes; nil for pick-up. An order needs
// the map pin (couriers and distance-based fees use it); a quote does not.
func (u *Usecase) destination(ctx context.Context, customerID string, d *usecase.Destination, needPin bool) (*entity.Address, error) {
	if d == nil {
		return nil, nil
	}
	if d.AddressID != "" {
		if customerID == "" {
			return nil, apperror.New(apperror.AddressNotFound, "address not found")
		}
		a, err := u.Accounts.FindAddress(ctx, customerID, d.AddressID)
		if err != nil {
			return nil, err
		}
		if needPin && (a.Latitude == nil || a.Longitude == nil) {
			return nil, apperror.New(apperror.AddressPinRequired, "pin this address on the map before shipping to it").
				WithDetails(map[string]string{"address_id": a.ID})
		}
		return a, nil
	}
	if d.Address == nil {
		return nil, invalid("address", "required")
	}
	a, err := u.Accounts.CheckAddress(ctx, *d.Address, needPin)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func location(a *entity.Address) *shipping.Location {
	if a == nil {
		return nil
	}
	return &shipping.Location{PostalCode: a.PostalCode, RegionCode: a.RegionCode, Village: a.Village, District: a.District,
		City: a.City, Province: a.Province, Latitude: a.Latitude, Longitude: a.Longitude}
}

func (u *Usecase) Quote(ctx context.Context, owner usecase.CartOwner, dest *usecase.Destination, codes []string,
	choices []usecase.ShipmentChoice) (*usecase.ShippingQuote, error) {
	if err := u.Gate.TakesOrders(ctx); err != nil {
		return nil, err
	}
	cs, err := u.loadCart(ctx, nil, owner)
	if err != nil {
		return nil, wrap(ctx, "failed to read cart", err)
	}
	addr, err := u.destination(ctx, owner.CustomerID, dest, false)
	if err != nil {
		return nil, err
	}
	groups, err := u.split(ctx, owner.CustomerID, cs.lines, addr)
	if err != nil {
		return nil, wrap(ctx, "failed to split cart", err)
	}
	choose(groups, choices)
	promos, err := u.Promotions.Cart(ctx, nil, usecase.PromotionCartInput{CustomerID: owner.CustomerID,
		Lines: flat(groups), Codes: codes, WithOffers: true})
	if err != nil {
		return nil, err
	}
	return &usecase.ShippingQuote{Subtotal: cs.subtotal, WeightGram: cs.weight, Groups: groups, Promotions: promos,
		SignedIn: owner.CustomerID != ""}, nil
}

func (u *Usecase) Place(ctx context.Context, in usecase.CheckoutInput) (*usecase.PlacedOrder, error) {
	if !idempotencyKey.MatchString(in.IdempotencyKey) {
		return nil, invalid("idempotency_key", "16 to 100 letters, digits, - or _")
	}
	cod := in.PaymentMethod == entity.PaymentCOD
	if !cod {
		if err := u.checkMethod(ctx, in.PaymentMethod); err != nil {
			return nil, err
		}
	}
	if placed, err := u.replay(ctx, in); placed != nil || err != nil {
		return placed, err
	}
	// After the replay: an order already placed still answers its retry.
	if err := u.Gate.TakesOrders(ctx); err != nil {
		return nil, err
	}

	if err := u.accountContact(ctx, &in); err != nil {
		return nil, err
	}
	contact, err := u.checkContact(in)
	if err != nil {
		return nil, err
	}
	cs, err := u.loadCart(ctx, nil, in.Owner)
	if err != nil {
		return nil, wrap(ctx, "failed to read cart", err)
	}
	if in.Owner.CustomerID == "" {
		if err := guestMayBuy(cs.lines); err != nil {
			return nil, err
		}
	}

	addr, err := u.shipTo(ctx, in)
	if err != nil {
		return nil, err
	}
	groups, err := u.split(ctx, in.Owner.CustomerID, cs.lines, addr)
	if err != nil {
		return nil, wrap(ctx, "failed to split cart", err)
	}
	if err := sameBranches(groups, in.Shipments); err != nil {
		return nil, err
	}
	for i := range groups {
		if groups[i].Selected = chosen(&groups[i], in.Shipments); groups[i].Selected == nil {
			return nil, apperror.New(apperror.ShippingUnavailable, "this delivery option is not available; choose another").
				WithDetails(map[string]string{"branch_id": groups[i].Branch.ID})
		}
	}

	promoIn := usecase.PromotionCartInput{CustomerID: in.Owner.CustomerID, Lines: flat(groups), Codes: in.VoucherCodes}
	promos, err := u.Promotions.Cart(ctx, nil, promoIn)
	if err != nil {
		return nil, err
	}
	quote := &usecase.ShippingQuote{Subtotal: cs.subtotal, WeightGram: cs.weight, Groups: groups, Promotions: promos,
		SignedIn: in.Owner.CustomerID != ""}
	pricing, fee, total := quote.Price(-1, nil)
	if !total.Equal(in.ExpectedTotal) {
		return nil, priceChanged(total)
	}
	// Nothing to pay at the door either: a checkout that costs nothing is paid.
	free := total.IsZero()
	if !free {
		if err := u.enough(ctx, in.PaymentMethod, total); err != nil {
			return nil, err
		}
	}
	if cod = cod && !free; cod && !quote.CODFor(-1, nil) {
		return nil, apperror.New(apperror.CODUnavailable, "this order cannot be paid at the door; choose another way to pay")
	}

	now := clock.Now()
	orders := make([]*entity.Order, len(groups))
	for i := range groups {
		orders[i] = newOrder(contact, &groups[i], addr)
		orders[i].CustomerID = customerRef(in.Owner)
	}

	place := func(tx *gorm.DB) error {
		// Read again under the cart's lock: what is reserved is what was priced.
		locked, err := u.loadCart(ctx, tx, in.Owner)
		if err != nil {
			return err
		}
		same := locked.subtotal.Equal(cs.subtotal) && locked.weight == cs.weight && relock(groups, locked.lines)
		promoIn.Before = promos
		promoIn.Lines = locked.lines
		if same {
			promoIn.Lines = flat(groups)
		}
		cart, err := u.Promotions.Cart(ctx, tx, promoIn)
		if err != nil {
			return err
		}
		final := cart.Price(&fee)
		if !same || !final.SamePrice(&pricing) {
			return priceChanged(discounted(locked.subtotal, fee, &final))
		}
		expires := now.Add(u.cfg.PaymentTTL)
		if hasFlash(locked.lines) {
			expires = now.Add(u.cfg.FlashPaymentTTL)
		}
		checkout := &entity.Checkout{CustomerID: customerRef(in.Owner), IdempotencyKey: in.IdempotencyKey, Total: total, ExpiresAt: expires}
		if err := u.Orders.CreateCheckout(ctx, tx, checkout); err != nil {
			return err
		}
		for i, part := range final.Split(partsOf(groups)) {
			o := orders[i]
			o.CheckoutID, o.ExpiresAt = checkout.ID, expires
			price(o, &groups[i], &part)
			o.COD = cod && o.Total.IsPositive()
			o.Status = entity.OrderPendingPayment
			if o.COD {
				o.Status = entity.OrderConfirmed
			}
			if err := u.Orders.Create(ctx, tx, o); err != nil {
				return err
			}
		}
		// Branch by branch, as every checkout does it, so two cannot deadlock.
		var items []entity.OrderItem
		for _, o := range byBranch(orders) {
			short, err := u.Stock.Reserve(ctx, tx, o)
			if err != nil {
				return err
			}
			if short != "" {
				return apperror.New(apperror.OutOfStock, "not enough stock").
					WithDetails(map[string]string{"variant_id": short})
			}
			items = append(items, o.Items...)
		}
		if err := u.claimFlash(ctx, tx, items); err != nil {
			return err
		}
		for _, o := range orders {
			if err := u.history(ctx, tx, o.ID, "", o.Status, entity.ActorCustomer, customerRef(in.Owner), ""); err != nil {
				return err
			}
		}
		if err := u.Mail.Placed(ctx, tx, orders, in.Locale); err != nil {
			return err
		}
		if err := u.Carts.Delete(ctx, tx, locked.cart.ID); err != nil {
			return err
		}
		var paid []*entity.Order
		if free || cod {
			// Nothing to wait for: the reservations are sales at once.
			for _, o := range byBranch(orders) {
				if err := u.Stock.Issue(ctx, tx, o); err != nil {
					return err
				}
				if o.COD {
					continue
				}
				if err := u.paid(ctx, tx, o, ""); err != nil {
					return err
				}
				paid = append(paid, o)
			}
		}
		// Last: promotions and the invoice counter are shared by every order.
		if err := u.Promotions.Claim(ctx, tx, orders); err != nil {
			return err
		}
		for _, o := range paid {
			if err := u.invoice(ctx, tx, o, clock.Now()); err != nil {
				return err
			}
		}
		return nil
	}
	for range maxNumberTries {
		for _, o := range orders {
			if o.OrderNo, err = u.Numbers.NextOrder(ctx, now.In(jakarta)); err != nil {
				return nil, wrap(ctx, "failed to number order", err)
			}
		}
		if err = u.inTx(ctx, place); !isNumberTaken(err) {
			break
		}
	}
	if isUniqueViolation(err) {
		// Two requests with the same key raced: answer with the one that won.
		if placed, rerr := u.replay(ctx, in); placed != nil || rerr != nil {
			return placed, rerr
		}
	}
	if err != nil {
		return nil, wrap(ctx, "failed to place order", u.outOfStock(ctx, in, cs.lines, addr, err))
	}

	placed, err := u.placed(ctx, orders[0].CheckoutID)
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	if free || cod || in.PaymentMethod == "" && len(u.PaymentOptions(ctx).Methods) > 0 {
		// Nothing to pay now, or the order page asks how.
		return placed, nil
	}
	if p, err := u.startPayment(ctx, payable(placed.Orders), in.PaymentMethod, in.Locale, placed.Order.ExpiresAt); err == nil {
		placed.Order.Payment = p
		placed.RedirectURL = p.RedirectURL
	}
	return placed, nil
}

// placed reads what a checkout became.
func (u *Usecase) placed(ctx context.Context, checkoutID string) (*usecase.PlacedOrder, error) {
	orders, err := u.Orders.OfCheckout(ctx, nil, checkoutID)
	if err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	o := lead(orders)
	return &usecase.PlacedOrder{Order: o, Orders: orders, AccessToken: u.AccessToken(o)}, nil
}

// shipTo is where the parcels go; nil when the shopper collects all of them.
// It still helps to pick the branch then, so the same address as in the quote
// gives the same branches.
func (u *Usecase) shipTo(ctx context.Context, in usecase.CheckoutInput) (*entity.Address, error) {
	brought := false
	for _, s := range in.Shipments {
		brought = brought || s.CourierCode != entity.CourierPickup
	}
	if !brought {
		addr, err := u.destination(ctx, in.Owner.CustomerID, in.Destination, false)
		if apperror.Unexpected(err) {
			return nil, err
		}
		return addr, nil
	}
	if in.Destination == nil {
		return nil, invalid("address", "required")
	}
	return u.destination(ctx, in.Owner.CustomerID, in.Destination, true)
}

// sameBranches refuses a checkout that no longer ships as the shopper saw it.
func sameBranches(groups []usecase.QuoteGroup, choices []usecase.ShipmentChoice) error {
	seen := make([]string, len(choices))
	for i, c := range choices {
		seen[i] = c.BranchID
	}
	slices.Sort(seen)
	if !slices.Equal(seen, branchesOf(groups)) {
		return apperror.New(apperror.BranchChanged, "the items now ship from another branch; review the delivery")
	}
	return nil
}

// outOfStock tells a checkout that lost the last items at one branch that
// another one still has them; other errors pass through.
func (u *Usecase) outOfStock(ctx context.Context, in usecase.CheckoutInput, lines []entity.CartLine, addr *entity.Address, err error) error {
	var app *apperror.AppError
	if !errors.As(err, &app) || app.BizCode != apperror.OutOfStock {
		return err
	}
	groups, serr := u.split(ctx, in.Owner.CustomerID, lines, addr)
	if serr != nil {
		return err
	}
	if changed := sameBranches(groups, in.Shipments); changed != nil {
		return changed
	}
	return err
}

// newOrder is what a group's order is before it has a price and a number.
func newOrder(contact *entity.Order, g *usecase.QuoteGroup, addr *entity.Address) *entity.Order {
	o, rate := *contact, g.Selected
	o.BranchID = g.Branch.ID
	if addr != nil && rate.CourierCode != entity.CourierPickup {
		snap := entity.OrderAddressFrom(*addr)
		o.Address = &snap
	}
	o.CourierCode, o.CourierName = rate.CourierCode, rate.CourierName
	o.CourierService, o.ServiceName, o.ShippingEtd = rate.ServiceCode, rate.ServiceName, rate.Etd
	o.ShippingProvider, o.ServiceGroup = rate.Provider, rate.Group
	return &o
}

// price writes on an order what its group costs with its part of the promotions.
func price(o *entity.Order, g *usecase.QuoteGroup, part *entity.PromotionPricing) {
	o.Subtotal, o.TotalWeightGram = g.Subtotal, g.WeightGram
	o.Discount = part.Discount
	o.ShippingCost = g.Selected.Price.Sub(part.ShippingDiscount)
	o.Total = discounted(g.Subtotal, g.Selected.Price, part)
	o.Promotions = promotionsFrom(part)
	o.Items = itemsFrom(g.Lines)
}

func partsOf(groups []usecase.QuoteGroup) []entity.PromotionPart {
	out := make([]entity.PromotionPart, len(groups))
	for i := range groups {
		out[i].Shipping = groups[i].Selected.Price
		for _, l := range groups[i].Lines {
			out[i].VariantIDs = append(out[i].VariantIDs, l.Variant.ID)
		}
	}
	return out
}

func byBranch(orders []*entity.Order) []*entity.Order {
	out := slices.Clone(orders)
	slices.SortFunc(out, func(a, b *entity.Order) int { return strings.Compare(a.BranchID, b.BranchID) })
	return out
}

func hasFlash(lines []entity.CartLine) bool {
	return slices.ContainsFunc(lines, func(l entity.CartLine) bool { return l.Flash() != nil })
}

// replay answers a repeated Place with the orders the key already made.
func (u *Usecase) replay(ctx context.Context, in usecase.CheckoutInput) (*usecase.PlacedOrder, error) {
	c, err := u.Orders.CheckoutByKey(ctx, in.IdempotencyKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, internal(ctx, "failed to read checkout", err)
	}
	mine := c.CustomerID == nil && in.Owner.CustomerID == "" ||
		c.CustomerID != nil && *c.CustomerID == in.Owner.CustomerID
	if !mine {
		return nil, apperror.New(apperror.IdempotencyConflict, "this checkout key belongs to another order")
	}
	placed, err := u.placed(ctx, c.ID)
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	if p := placed.Order.Payment; p != nil && p.Status == entity.PaymentPending {
		placed.RedirectURL = p.RedirectURL
	}
	return placed, nil
}

// accountContact makes an account's order go to that account: its name, email
// and phone win over what the request says. An account without a phone number
// keeps the one given.
func (u *Usecase) accountContact(ctx context.Context, in *usecase.CheckoutInput) error {
	if in.Owner.CustomerID == "" {
		return nil
	}
	c, err := u.Accounts.Get(ctx, in.Owner.CustomerID)
	if err != nil {
		return err
	}
	in.ContactName, in.Email = c.Name, c.Email
	if c.Phone != nil && *c.Phone != "" {
		in.Phone = *c.Phone
	}
	return nil
}

func (u *Usecase) checkContact(in usecase.CheckoutInput) (*entity.Order, error) {
	o := &entity.Order{
		ContactName: strings.TrimSpace(in.ContactName),
		Note:        strings.TrimSpace(in.Note),
	}
	if n := utf8.RuneCountInString(o.ContactName); n == 0 || n > maxNameLen {
		return nil, invalid("contact_name", "required, at most 100 characters")
	}
	email, ok := contact.NormalizeEmail(in.Email)
	if !ok {
		return nil, invalid("email", "a valid email address")
	}
	phone, ok := contact.NormalizePhone(in.Phone)
	if !ok {
		return nil, invalid("phone", "8 to 15 digits, may start with +")
	}
	if utf8.RuneCountInString(o.Note) > maxNoteLen {
		return nil, invalid("note", "at most 300 characters")
	}
	o.Email, o.Phone = email, phone
	return o, nil
}

// claimFlash takes the quota of a checkout's flash items. The per-customer
// limit needs no lock of its own: the cart row lock serialises one
// customer's checkouts, and the lines were read after it (RFC 0009 §3).
func (u *Usecase) claimFlash(ctx context.Context, tx *gorm.DB, items []entity.OrderItem) error {
	for _, it := range sortedItems(items) {
		if it.FlashSaleItemID == nil {
			continue
		}
		ok, err := u.Flash.Claim(ctx, tx, *it.FlashSaleItemID, it.Quantity)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.New(apperror.FlashSaleSoldOut, "the flash sale price ran out; review the cart").
				WithDetails(map[string]string{"variant_id": it.VariantID})
		}
	}
	return nil
}

// guestMayBuy refuses a guest a flash price that has a per-customer limit:
// the limit cannot be kept for guests (RFC 0009 decision 2).
func guestMayBuy(lines []entity.CartLine) error {
	for _, l := range lines {
		if f := l.Flash(); f != nil && f.PerCustomerLimit != nil {
			return apperror.New(apperror.FlashSaleLoginRequired, "sign in to buy at this flash sale price").
				WithDetails(map[string]string{"variant_id": l.Variant.ID})
		}
	}
	return nil
}

// itemsFrom copies the lines as sold, in the store's default language.
func itemsFrom(lines []entity.CartLine) []entity.OrderItem {
	out := make([]entity.OrderItem, len(lines))
	for i, l := range lines {
		out[i] = entity.OrderItem{
			ProductID:      l.Product.ID,
			VariantID:      l.Variant.ID,
			ProductName:    l.Product.Name,
			ProductSlug:    l.Product.Slug,
			VariantLabel:   l.Variant.Label(l.Product.OptionNames),
			SKU:            l.Variant.SKU,
			ImageURL:       l.ImageURL,
			Price:          l.UnitPrice(),
			Quantity:       l.Item.Quantity,
			WeightGram:     l.Variant.WeightGram,
			LineTotal:      l.Total(),
			Options:        l.Variant.Options,
			CompareAtPrice: l.CompareAt(),
		}
		if f := l.Flash(); f != nil {
			id := f.ItemID
			out[i].FlashSaleItemID = &id
		}
	}
	return out
}

// discounted is what the shopper pays: goods and delivery less promotions.
func discounted(subtotal, shipping decimal.Decimal, p *entity.PromotionPricing) decimal.Decimal {
	return subtotal.Add(shipping).Sub(p.Discount).Sub(p.ShippingDiscount)
}

// promotionsFrom copies what applied, in the store's default language.
func promotionsFrom(p *entity.PromotionPricing) []entity.OrderPromotion {
	out := make([]entity.OrderPromotion, len(p.Applied))
	for i, a := range p.Applied {
		out[i] = entity.OrderPromotion{PromotionID: a.Promotion.ID, Name: a.Promotion.Name,
			Discount: a.Discount, ShippingDiscount: a.Shipping, Items: a.Items}
		if a.Voucher != nil {
			id := a.Voucher.ID
			out[i].VoucherID, out[i].Code = &id, a.Voucher.Code
		}
	}
	return out
}

func priceChanged(total decimal.Decimal) error {
	return apperror.New(apperror.PriceChanged, "prices or delivery changed; review the new total").
		WithDetails(map[string]string{"total": total.StringFixed(0)})
}

func customerRef(owner usecase.CartOwner) *string {
	if owner.CustomerID == "" {
		return nil
	}
	id := owner.CustomerID
	return &id
}

// maxNumberTries is how often a new random number is tried when it is taken.
const maxNumberTries = 5

func isNumberTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_order_no_key"
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
