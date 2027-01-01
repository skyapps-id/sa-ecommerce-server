// Package cart keeps shopping carts on the server (RFC 0004 §3): a guest's
// cart by token, a customer's by account, merged when the guest signs in.
package cart

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/token"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.CartUsecase = (*Usecase)(nil)

type Usecase struct {
	carts    repository.CartRepository
	branches repository.BranchRepository
	tm       usecase.TransactionManager
	// promotions prices what is shown (RFC 0018).
	promotions usecase.OrderPromotions
	gate       usecase.OrderGate
}

func NewUsecase(carts repository.CartRepository, branches repository.BranchRepository, promotions usecase.OrderPromotions, gate usecase.OrderGate, tm usecase.TransactionManager) *Usecase {
	return &Usecase{carts: carts, branches: branches, promotions: promotions, gate: gate, tm: tm}
}

func (u *Usecase) Get(ctx context.Context, owner usecase.CartOwner) (*entity.CartView, error) {
	var cart *entity.Cart
	var err error
	switch {
	case owner.CustomerID != "":
		if owner.Token != "" {
			if err := u.mergeIfAny(ctx, owner); err != nil {
				return nil, internal(ctx, "failed to merge cart", err)
			}
		}
		cart, err = u.carts.FindByCustomer(ctx, nil, owner.CustomerID)
	case owner.Token != "":
		cart, err = u.carts.FindGuest(ctx, nil, token.Hash(owner.Token), clock.Now())
	default:
		return &entity.CartView{}, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &entity.CartView{}, nil
	}
	if err != nil {
		return nil, internal(ctx, "failed to load cart", err)
	}
	return u.view(ctx, cart, "")
}

func (u *Usecase) AddItem(ctx context.Context, owner usecase.CartOwner, variantID string, quantity int) (*entity.CartView, error) {
	if quantity < 1 || quantity > entity.CartMaxQuantity {
		return nil, invalid("quantity", "must be 1 to "+strconv.Itoa(entity.CartMaxQuantity))
	}
	if err := u.gate.TakesOrders(ctx); err != nil {
		return nil, err
	}
	return u.change(ctx, owner, variantID, func(current int) int { return current + quantity })
}

func (u *Usecase) SetItem(ctx context.Context, owner usecase.CartOwner, variantID string, quantity int) (*entity.CartView, error) {
	if quantity < 0 || quantity > entity.CartMaxQuantity {
		return nil, invalid("quantity", "must be 0 to "+strconv.Itoa(entity.CartMaxQuantity))
	}
	// Taking an item out is always allowed.
	if quantity > 0 {
		if err := u.gate.TakesOrders(ctx); err != nil {
			return nil, err
		}
	}
	return u.change(ctx, owner, variantID, func(int) int { return quantity })
}

// change applies next to the variant's quantity in the owner's cart, creating
// the cart first if there is none.
func (u *Usecase) change(ctx context.Context, owner usecase.CartOwner, variantID string, next func(current int) int) (*entity.CartView, error) {
	if _, err := uuid.Parse(variantID); err != nil {
		return nil, apperror.New(apperror.VariantNotFound, "variant not found")
	}
	var cart *entity.Cart
	var newToken string
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		var err error
		if cart, newToken, err = u.writable(ctx, tx, owner); err != nil {
			return err
		}
		lines, err := u.carts.Lines(ctx, tx, cart.ID)
		if err != nil {
			return err
		}
		current := 0
		for _, l := range lines {
			if l.Item.VariantID == variantID {
				current = l.Item.Quantity
			}
		}
		qty := next(current)
		if qty == 0 {
			return u.carts.RemoveItem(ctx, tx, cart.ID, variantID)
		}
		line, err := u.carts.CatalogLine(ctx, tx, variantID, owner.CustomerID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.New(apperror.VariantNotFound, "variant not found")
		}
		if err != nil {
			return err
		}
		if err := allowed(line, current, qty); err != nil {
			return err
		}
		if current == 0 && len(lines) >= entity.CartMaxLines {
			return apperror.New(apperror.CartFull, "cart is full")
		}
		if err := u.carts.SetQuantity(ctx, tx, cart.ID, variantID, qty); err != nil {
			return err
		}
		return u.carts.Touch(ctx, tx, cart.ID, expiry(cart))
	})
	if err != nil {
		if apperror.Unexpected(err) {
			return nil, internal(ctx, "failed to change cart", err)
		}
		return nil, err
	}
	return u.view(ctx, cart, newToken)
}

// allowed checks a new quantity against the catalog. Lowering a quantity is
// always allowed, so a shopper can bring a line back within stock.
func allowed(line *entity.CartLine, current, qty int) error {
	if !line.Buyable() {
		return apperror.New(apperror.VariantNotFound, "variant is not for sale")
	}
	if qty > entity.CartMaxQuantity {
		return invalid("quantity", "at most "+strconv.Itoa(entity.CartMaxQuantity)+" per item")
	}
	available := max(line.Variant.Available(), 0)
	if qty > available && qty > current {
		return apperror.New(apperror.OutOfStock, "not enough stock").WithDetails(map[string]string{
			"available": strconv.Itoa(available),
			"in_cart":   strconv.Itoa(current),
		})
	}
	// A flash price holds only up to the shopper's allowance: more is refused,
	// not sold at a mixed price (RFC 0009 decision 3).
	if f := line.Flash(); f != nil && qty > f.Allowance() && qty > current {
		return apperror.New(apperror.FlashSaleLimitExceeded, "more than the flash sale allows").WithDetails(map[string]string{
			"max":     strconv.Itoa(f.Allowance()),
			"in_cart": strconv.Itoa(current),
		})
	}
	return nil
}

// writable returns the owner's cart locked for this transaction, creating it
// when missing; newToken is set when a guest cart was created.
func (u *Usecase) writable(ctx context.Context, tx *gorm.DB, owner usecase.CartOwner) (cart *entity.Cart, newToken string, err error) {
	if owner.CustomerID != "" {
		if cart, err = u.carts.EnsureCustomer(ctx, tx, owner.CustomerID); err != nil {
			return nil, "", err
		}
		if err = u.carts.Lock(ctx, tx, cart.ID); err != nil {
			return nil, "", err
		}
		if owner.Token != "" {
			err = u.merge(ctx, tx, cart, owner.Token)
		}
		return cart, "", err
	}
	if owner.Token != "" {
		cart, err = u.carts.FindGuest(ctx, tx, token.Hash(owner.Token), clock.Now())
		if err == nil {
			return cart, "", u.carts.Lock(ctx, tx, cart.ID)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", err
		}
		// Expired or unknown: start a new cart with a new token.
	}
	raw, hash, err := token.New()
	if err != nil {
		return nil, "", err
	}
	expires := clock.Now().Add(entity.CartGuestTTL)
	cart = &entity.Cart{TokenHash: &hash, ExpiresAt: &expires}
	if err := u.carts.CreateGuest(ctx, tx, cart); err != nil {
		return nil, "", err
	}
	return cart, raw, nil
}

// mergeIfAny merges a guest cart into the customer's, if the token still has one.
func (u *Usecase) mergeIfAny(ctx context.Context, owner usecase.CartOwner) error {
	if _, err := u.carts.FindGuest(ctx, nil, token.Hash(owner.Token), clock.Now()); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		cart, err := u.carts.EnsureCustomer(ctx, tx, owner.CustomerID)
		if err != nil {
			return err
		}
		if err := u.carts.Lock(ctx, tx, cart.ID); err != nil {
			return err
		}
		return u.merge(ctx, tx, cart, owner.Token)
	})
}

// merge moves the guest cart's items into cart and deletes the guest cart.
// Quantities add up, within the per-item limit and the stock left; a line
// beyond the line limit is dropped.
func (u *Usecase) merge(ctx context.Context, tx *gorm.DB, cart *entity.Cart, rawToken string) error {
	guest, err := u.carts.FindGuest(ctx, tx, token.Hash(rawToken), clock.Now())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := u.carts.Lock(ctx, tx, guest.ID); err != nil {
		return err
	}
	theirs, err := u.carts.Lines(ctx, tx, guest.ID)
	if err != nil {
		return err
	}
	mine, err := u.carts.Lines(ctx, tx, cart.ID)
	if err != nil {
		return err
	}
	held := make(map[string]int, len(mine))
	for _, l := range mine {
		held[l.Item.VariantID] = l.Item.Quantity
	}
	// Oldest first, so the newest guest lines are the ones a full cart drops.
	for i := len(theirs) - 1; i >= 0; i-- {
		l := theirs[i]
		current, ok := held[l.Item.VariantID]
		if !ok && len(held) >= entity.CartMaxLines {
			continue
		}
		qty := min(current+l.Item.Quantity, entity.CartMaxQuantity)
		if available := l.Variant.Available(); l.Buyable() && available > 0 && qty > available {
			qty = max(available, current)
		}
		if qty == current {
			continue
		}
		if err := u.carts.SetQuantity(ctx, tx, cart.ID, l.Item.VariantID, qty); err != nil {
			return err
		}
		held[l.Item.VariantID] = qty
	}
	if err := u.carts.Delete(ctx, tx, guest.ID); err != nil {
		return err
	}
	return u.carts.Touch(ctx, tx, cart.ID, nil)
}

func (u *Usecase) view(ctx context.Context, cart *entity.Cart, newToken string) (*entity.CartView, error) {
	lines, err := u.carts.Lines(ctx, nil, cart.ID)
	if err != nil {
		return nil, internal(ctx, "failed to load cart", err)
	}
	out := &entity.CartView{Cart: cart, Lines: lines, Token: newToken}
	in := usecase.PromotionCartInput{Lines: out.Ready()}
	if cart.CustomerID != nil {
		in.CustomerID = *cart.CustomerID
	}
	if len(in.Lines) > 0 {
		if err := u.group(ctx, out, &in); err != nil {
			return nil, internal(ctx, "failed to split cart", err)
		}
		if out.Promotions, err = u.promotions.Cart(ctx, nil, in); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// group splits what is ready by the branch that would ship it, as checkout does
// (RFC 0027 §3) but without an address: the shopper's main one stands in.
func (u *Usecase) group(ctx context.Context, v *entity.CartView, in *usecase.PromotionCartInput) error {
	ids := make([]string, len(in.Lines))
	for i := range in.Lines {
		ids[i] = in.Lines[i].Variant.ID
	}
	branches, err := u.branches.Shippers(ctx, nil, ids)
	if err != nil || len(branches) < 2 {
		return err
	}
	var lat, lng *float64
	if in.CustomerID != "" {
		if lat, lng, err = u.branches.HomeOf(ctx, in.CustomerID); err != nil {
			return err
		}
	}
	entity.NearestFirst(branches, lat, lng)
	groups, ok, err := entity.SplitCart(branches, in.Lines, nil)
	if err != nil || !ok {
		return err
	}
	v.Groups, in.Lines = groups, nil
	for _, g := range groups {
		in.Lines = append(in.Lines, g.Lines...)
	}
	return nil
}

// expiry is a guest cart's new expiry after a change; customer carts keep none.
func expiry(c *entity.Cart) *time.Time {
	if c.CustomerID != nil {
		return nil
	}
	t := clock.Now().Add(entity.CartGuestTTL)
	return &t
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
