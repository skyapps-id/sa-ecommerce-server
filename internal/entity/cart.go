package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Cart limits (RFC 0004 §3).
const (
	CartMaxQuantity = 99
	CartMaxLines    = 50
	// CartGuestTTL slides on every change; a customer's cart does not expire.
	CartGuestTTL = 30 * 24 * time.Hour
)

// Cart belongs to a guest (TokenHash) or to a customer (CustomerID), never both.
type Cart struct {
	ID         string
	TokenHash  *string
	CustomerID *string
	ExpiresAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type CartItem struct {
	ID        string
	CartID    string
	VariantID string
	Quantity  int
	CreatedAt time.Time
}

// Why a cart line cannot be bought as it stands.
const (
	CartProblemNone = ""
	// CartProblemUnavailable: the product, variant or category was taken off sale.
	CartProblemUnavailable = "unavailable"
	CartProblemOutOfStock  = "out_of_stock"
	// CartProblemInsufficientStock: fewer left than the quantity in the cart.
	CartProblemInsufficientStock = "insufficient_stock"
	// CartProblemFlashLimit: more than the flash sale allows this shopper (quota
	// left or per-customer limit); the shopper lowers the quantity (RFC 0009 decision 3).
	CartProblemFlashLimit = "flash_limit"
)

// CartLine is a cart item with its catalog data, read fresh every time: the
// cart keeps only the variant and the quantity.
type CartLine struct {
	Item    CartItem
	Variant ProductVariant
	// Product carries name, slug, status, option names, translations and ShopOnly.
	Product        Product
	CategoryActive bool
	ImageURL       *string
	// BranchID is the branch that ships the line, once that is decided.
	BranchID string
}

// Buyable is whether the website may sell the product at all, stock aside.
func (l CartLine) Buyable() bool {
	return l.Product.Status == ProductActive && !l.Product.ShopOnly && l.Variant.IsActive && l.CategoryActive
}

func (l CartLine) Problem() string {
	switch {
	case !l.Buyable():
		return CartProblemUnavailable
	case l.Variant.Available() <= 0:
		return CartProblemOutOfStock
	case l.Item.Quantity > l.Variant.Available():
		return CartProblemInsufficientStock
	case l.Flash() != nil && l.Item.Quantity > l.Flash().Allowance():
		return CartProblemFlashLimit
	}
	return CartProblemNone
}

// Flash is the flash offer this line is priced at, or nil. An offer the
// shopper has used up (per-customer limit reached) does not apply: the line
// goes back to the normal price.
func (l CartLine) Flash() *FlashOffer {
	if f := l.Variant.Flash; f != nil && f.Allowance() > 0 {
		return f
	}
	return nil
}

// MaxQuantity is the most this line may hold now: 0 when it cannot be bought.
func (l CartLine) MaxQuantity() int {
	if !l.Buyable() {
		return 0
	}
	n := min(l.Variant.Available(), CartMaxQuantity)
	if f := l.Flash(); f != nil {
		n = min(n, f.Allowance())
	}
	return max(n, 0)
}

// UnitPrice is the flash price when the line is priced at one, else the price.
func (l CartLine) UnitPrice() decimal.Decimal {
	if f := l.Flash(); f != nil {
		return f.Price
	}
	return l.Variant.Price
}

// CompareAt is the struck-through price shown beside UnitPrice.
func (l CartLine) CompareAt() *decimal.Decimal {
	if l.Flash() == nil {
		return l.Variant.CompareAtPrice
	}
	return ShownCompareAt(l.Variant)
}

func (l CartLine) Total() decimal.Decimal {
	return l.UnitPrice().Mul(decimal.NewFromInt(int64(l.Item.Quantity)))
}

// CartView is what the shopper sees: the lines, newest first.
type CartView struct {
	Cart  *Cart
	Lines []CartLine
	// Groups are the branches the ready lines ship from; nil when the store has
	// only one.
	Groups []BranchLines
	// Promotions prices the lines; nil when there is no cart.
	Promotions *PromotionCart
	// Token is set only when a guest cart was just created: the caller must keep it.
	Token string
}

// Ready are the lines without a problem; totals count only them.
func (v CartView) Ready() []CartLine {
	out := make([]CartLine, 0, len(v.Lines))
	for _, l := range v.Lines {
		if l.Problem() == CartProblemNone {
			out = append(out, l)
		}
	}
	return out
}

// ItemCount is the number of pieces in the cart, problems included (the badge).
func (v CartView) ItemCount() int {
	n := 0
	for _, l := range v.Lines {
		n += l.Item.Quantity
	}
	return n
}

func (v CartView) Subtotal() decimal.Decimal {
	sum := decimal.Zero
	for _, l := range v.Ready() {
		sum = sum.Add(l.Total())
	}
	return sum
}

func (v CartView) WeightGram() int {
	n := 0
	for _, l := range v.Ready() {
		n += l.Variant.WeightGram * l.Item.Quantity
	}
	return n
}

func (v CartView) HasProblems() bool {
	for _, l := range v.Lines {
		if l.Problem() != CartProblemNone {
			return true
		}
	}
	return false
}
