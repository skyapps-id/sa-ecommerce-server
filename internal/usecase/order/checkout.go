package order

import (
	"context"
	"errors"
	"regexp"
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

func (u *Usecase) Quote(ctx context.Context, owner usecase.CartOwner, dest *usecase.Destination, codes []string) (*usecase.ShippingQuote, error) {
	cs, err := u.loadCart(ctx, nil, owner)
	if err != nil {
		return nil, wrap(ctx, "failed to read cart", err)
	}
	addr, err := u.destination(ctx, owner.CustomerID, dest, false)
	if err != nil {
		return nil, err
	}
	opts, err := u.Shipping.Options(ctx, location(addr), cs.weight, cs.subtotal)
	if err != nil {
		return nil, err
	}
	promos, err := u.Promotions.Cart(ctx, nil, usecase.PromotionCartInput{CustomerID: owner.CustomerID,
		Lines: cs.lines, Codes: codes, WithOffers: true})
	if err != nil {
		return nil, err
	}
	s, err := u.Shipping.Settings(ctx)
	if err != nil {
		return nil, err
	}
	return &usecase.ShippingQuote{Subtotal: cs.subtotal, WeightGram: cs.weight, Options: opts, Promotions: promos,
		COD: s.StoreCourier.COD, SignedIn: owner.CustomerID != ""}, nil
}

func (u *Usecase) Place(ctx context.Context, in usecase.CheckoutInput) (*usecase.PlacedOrder, error) {
	if !idempotencyKey.MatchString(in.IdempotencyKey) {
		return nil, invalid("idempotency_key", "16 to 100 letters, digits, - or _")
	}
	cod := in.PaymentMethod == entity.PaymentCOD
	if !cod {
		if err := u.checkMethod(in.PaymentMethod); err != nil {
			return nil, err
		}
	}
	if placed, err := u.replay(ctx, in); placed != nil || err != nil {
		return placed, err
	}

	if err := u.accountContact(ctx, &in); err != nil {
		return nil, err
	}
	o, err := u.checkContact(in)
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

	pickup := in.CourierCode == entity.CourierPickup
	var addr *entity.Address
	if !pickup {
		if addr, err = u.destination(ctx, in.Owner.CustomerID, &in.Destination, true); err != nil {
			return nil, err
		}
	}
	opts, err := u.Shipping.Options(ctx, location(addr), cs.weight, cs.subtotal)
	if err != nil {
		return nil, err
	}
	var rate *entity.ShippingRate
	for i := range opts {
		if opts[i].CourierCode == in.CourierCode && opts[i].ServiceCode == in.ServiceCode {
			rate = &opts[i]
		}
	}
	if rate == nil {
		return nil, apperror.New(apperror.ShippingUnavailable, "this delivery option is not available; choose another")
	}

	promoIn := usecase.PromotionCartInput{CustomerID: in.Owner.CustomerID, Lines: cs.lines, Codes: in.VoucherCodes}
	promos, err := u.Promotions.Cart(ctx, nil, promoIn)
	if err != nil {
		return nil, err
	}
	pricing := promos.Price(&rate.Price)
	total := discounted(cs.subtotal, rate.Price, &pricing)
	if !total.Equal(in.ExpectedTotal) {
		return nil, priceChanged(total)
	}
	// Nothing to pay at the door either: an order that costs nothing is paid.
	if cod = cod && !total.IsZero(); cod {
		if err := u.checkCOD(ctx, rate, in.Owner.CustomerID != "", total); err != nil {
			return nil, err
		}
	}
	o.COD = cod

	now := clock.Now()
	if in.Owner.CustomerID != "" {
		id := in.Owner.CustomerID
		o.CustomerID = &id
	}
	if addr != nil {
		snap := entity.OrderAddressFrom(*addr)
		o.Address = &snap
	}
	o.CourierCode, o.CourierName = rate.CourierCode, rate.CourierName
	o.CourierService, o.ServiceName, o.ShippingEtd = rate.ServiceCode, rate.ServiceName, rate.Etd
	o.ShippingProvider, o.ServiceGroup = rate.Provider, rate.Group
	o.IdempotencyKey = in.IdempotencyKey

	place := func(tx *gorm.DB) error {
		o.Status, o.ExpiresAt = entity.OrderPendingPayment, now.Add(u.cfg.PaymentTTL)
		if cod {
			o.Status = entity.OrderConfirmed
		}
		// Read again under the cart's lock: what is reserved is what was priced.
		locked, err := u.loadCart(ctx, tx, in.Owner)
		if err != nil {
			return err
		}
		promoIn.Lines, promoIn.Before = locked.lines, promos
		cart, err := u.Promotions.Cart(ctx, tx, promoIn)
		if err != nil {
			return err
		}
		final := cart.Price(&rate.Price)
		if !locked.subtotal.Equal(cs.subtotal) || locked.weight != cs.weight || !final.SamePrice(&pricing) {
			return priceChanged(discounted(locked.subtotal, rate.Price, &final))
		}
		o.Subtotal = locked.subtotal
		o.Discount = final.Discount
		o.ShippingCost = rate.Price.Sub(final.ShippingDiscount)
		o.Total = discounted(locked.subtotal, rate.Price, &final)
		o.Promotions = promotionsFrom(&final)
		o.TotalWeightGram = locked.weight
		o.Items = itemsFrom(locked.lines)
		if o.HasFlashItems() {
			o.ExpiresAt = now.Add(u.cfg.FlashPaymentTTL)
		}
		if err := u.Orders.Create(ctx, tx, o); err != nil {
			return err
		}
		short, err := u.Stock.Reserve(ctx, tx, o)
		if err != nil {
			return err
		}
		if short != "" {
			return apperror.New(apperror.OutOfStock, "not enough stock").
				WithDetails(map[string]string{"variant_id": short})
		}
		if err := u.claimFlash(ctx, tx, o); err != nil {
			return err
		}
		if err := u.history(ctx, tx, o.ID, "", o.Status, entity.ActorCustomer, customerRef(in.Owner), ""); err != nil {
			return err
		}
		if err := u.Mail.Placed(ctx, tx, o, in.Locale); err != nil {
			return err
		}
		if err := u.Carts.Delete(ctx, tx, locked.cart.ID); err != nil {
			return err
		}
		free := o.Total.IsZero()
		if free || cod {
			// Nothing to wait for: the reservation is a sale at once.
			if err := u.Stock.Issue(ctx, tx, o); err != nil {
				return err
			}
		}
		if free {
			if err := u.paid(ctx, tx, o, ""); err != nil {
				return err
			}
		}
		// Last: promotions and the invoice counter are shared by every order.
		if err := u.Promotions.Claim(ctx, tx, o); err != nil {
			return err
		}
		if !free {
			return nil
		}
		return u.invoice(ctx, tx, o, clock.Now())
	}
	for range maxNumberTries {
		if o.OrderNo, err = u.Numbers.NextOrder(ctx, now.In(jakarta)); err != nil {
			return nil, wrap(ctx, "failed to number order", err)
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
		return nil, wrap(ctx, "failed to place order", err)
	}

	if o.Total.IsZero() {
		if o, err = u.Orders.FindByNo(ctx, nil, o.OrderNo); err != nil {
			return nil, internal(ctx, "failed to load order", err)
		}
		return &usecase.PlacedOrder{Order: o, AccessToken: u.AccessToken(o)}, nil
	}
	placed := &usecase.PlacedOrder{Order: o, AccessToken: u.AccessToken(o)}
	if cod {
		return placed, nil
	}
	if in.PaymentMethod == "" && len(u.PaymentOptions().Methods) > 0 {
		// The order page asks how to pay.
		return placed, nil
	}
	if p, err := u.startPayment(ctx, o, in.PaymentMethod, in.Locale, o.ExpiresAt); err == nil {
		o.Payment = p
		placed.RedirectURL = p.RedirectURL
	}
	return placed, nil
}

// checkCOD refuses to let an order be paid at the door unless the store's own
// courier brings it and the settings allow it (RFC 0023 §1).
func (u *Usecase) checkCOD(ctx context.Context, rate *entity.ShippingRate, signedIn bool, total decimal.Decimal) error {
	s, err := u.Shipping.Settings(ctx)
	if err != nil {
		return err
	}
	if rate.CourierCode != entity.CourierStore || !s.StoreCourier.COD.Allows(signedIn, total) {
		return apperror.New(apperror.CODUnavailable, "this order cannot be paid at the door; choose another way to pay")
	}
	return nil
}

// replay answers a repeated Place with the order the key already made.
func (u *Usecase) replay(ctx context.Context, in usecase.CheckoutInput) (*usecase.PlacedOrder, error) {
	o, err := u.Orders.FindByIdempotencyKey(ctx, nil, in.IdempotencyKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, internal(ctx, "failed to read order", err)
	}
	mine := o.CustomerID == nil && in.Owner.CustomerID == "" ||
		o.CustomerID != nil && *o.CustomerID == in.Owner.CustomerID
	if !mine {
		return nil, apperror.New(apperror.IdempotencyConflict, "this checkout key belongs to another order")
	}
	placed := &usecase.PlacedOrder{Order: o, AccessToken: u.AccessToken(o)}
	if o.Payment != nil && o.Payment.Status == entity.PaymentPending {
		placed.RedirectURL = o.Payment.RedirectURL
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

// claimFlash takes the quota of the order's flash items. The per-customer
// limit needs no lock of its own: the cart row lock serialises one
// customer's checkouts, and the lines were read after it (RFC 0009 §3).
func (u *Usecase) claimFlash(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	for _, it := range sortedItems(o.Items) {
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
