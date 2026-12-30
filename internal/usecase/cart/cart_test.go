package cart

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/auth/authfake"
	"sa-ecommerce/server/internal/utils"
)

var ctx = context.Background()

// fakeRepo keeps carts in memory; the catalog is a map of lines by variant.
type fakeRepo struct {
	carts   map[string]*entity.Cart
	items   map[string]map[string]*entity.CartItem // cart → variant → item
	catalog map[string]entity.CartLine
	seq     int
}

func newFake() *fakeRepo {
	return &fakeRepo{carts: map[string]*entity.Cart{}, items: map[string]map[string]*entity.CartItem{},
		catalog: map[string]entity.CartLine{}}
}

func (f *fakeRepo) FindGuest(_ context.Context, _ *gorm.DB, hash string, now time.Time) (*entity.Cart, error) {
	for _, c := range f.carts {
		if c.TokenHash != nil && *c.TokenHash == hash && c.ExpiresAt.After(now) {
			return c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeRepo) FindByCustomer(_ context.Context, _ *gorm.DB, id string) (*entity.Cart, error) {
	for _, c := range f.carts {
		if c.CustomerID != nil && *c.CustomerID == id {
			return c, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeRepo) CreateGuest(_ context.Context, _ *gorm.DB, c *entity.Cart) error {
	c.ID = utils.NewID()
	f.carts[c.ID] = c
	return nil
}

func (f *fakeRepo) EnsureCustomer(ctx context.Context, _ *gorm.DB, id string) (*entity.Cart, error) {
	if c, err := f.FindByCustomer(ctx, nil, id); err == nil {
		return c, nil
	}
	c := &entity.Cart{ID: utils.NewID(), CustomerID: &id}
	f.carts[c.ID] = c
	return c, nil
}

func (f *fakeRepo) Lock(context.Context, *gorm.DB, string) error { return nil }

func (f *fakeRepo) Touch(_ context.Context, _ *gorm.DB, id string, exp *time.Time) error {
	f.carts[id].ExpiresAt = exp
	return nil
}

func (f *fakeRepo) Delete(_ context.Context, _ *gorm.DB, id string) error {
	delete(f.carts, id)
	delete(f.items, id)
	return nil
}

func (f *fakeRepo) Lines(_ context.Context, _ *gorm.DB, cartID string) ([]entity.CartLine, error) {
	var out []entity.CartLine
	for vid, it := range f.items[cartID] {
		l := f.catalog[vid]
		l.Item = *it
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Item.ID > out[j].Item.ID })
	return out, nil
}

func (f *fakeRepo) CatalogLine(_ context.Context, _ *gorm.DB, vid, _ string) (*entity.CartLine, error) {
	l, ok := f.catalog[vid]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return &l, nil
}

func (f *fakeRepo) SetQuantity(_ context.Context, _ *gorm.DB, cartID, vid string, qty int) error {
	if f.items[cartID] == nil {
		f.items[cartID] = map[string]*entity.CartItem{}
	}
	if it, ok := f.items[cartID][vid]; ok {
		it.Quantity = qty
		return nil
	}
	f.seq++
	f.items[cartID][vid] = &entity.CartItem{ID: string(rune('A' + f.seq)), CartID: cartID, VariantID: vid, Quantity: qty}
	return nil
}

func (f *fakeRepo) SetNote(_ context.Context, _ *gorm.DB, cartID, vid, note string) error {
	if it, ok := f.items[cartID][vid]; ok {
		it.Note = note
	}
	return nil
}

func (f *fakeRepo) RemoveItem(_ context.Context, _ *gorm.DB, cartID, vid string) error {
	delete(f.items[cartID], vid)
	return nil
}

// variant adds a product variant for sale with the given stock and price.
func (f *fakeRepo) variant(stock int, price int64) string {
	id := utils.NewID()
	f.catalog[id] = entity.CartLine{
		Variant:        entity.ProductVariant{ID: id, Price: decimal.NewFromInt(price), WeightGram: 200, StockOnHand: stock, IsActive: true},
		Product:        entity.Product{Name: "Kaos", Status: entity.ProductActive},
		CategoryActive: true,
	}
	return id
}

func wantCode(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return appErr
}

// noPromotions prices every cart as it is.
type noPromotions struct{ usecase.OrderPromotions }

func (noPromotions) Cart(context.Context, *gorm.DB, usecase.PromotionCartInput) (*entity.PromotionCart, error) {
	return &entity.PromotionCart{}, nil
}

func setup() (*Usecase, *fakeRepo) {
	f := newFake()
	return NewUsecase(f, noPromotions{}, authfake.TM{}), f
}

func TestEmptyCartIsNotCreated(t *testing.T) {
	uc, f := setup()
	for _, owner := range []usecase.CartOwner{{}, {Token: "unknown"}, {CustomerID: utils.NewID()}} {
		v, err := uc.Get(ctx, owner)
		if err != nil || len(v.Lines) != 0 || v.Token != "" {
			t.Fatalf("Get(%+v) = %+v, %v", owner, v, err)
		}
	}
	if len(f.carts) != 0 {
		t.Fatalf("carts created by reading: %d", len(f.carts))
	}
}

func TestGuestAddsAndKeepsToken(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(10, 75000)

	v, err := uc.AddItem(ctx, usecase.CartOwner{}, kaos, 2)
	if err != nil {
		t.Fatal(err)
	}
	if v.Token == "" || v.ItemCount() != 2 || !v.Subtotal().Equal(decimal.NewFromInt(150000)) {
		t.Fatalf("first add: token %q, count %d, subtotal %s", v.Token, v.ItemCount(), v.Subtotal())
	}
	owner := usecase.CartOwner{Token: v.Token}
	v, err = uc.AddItem(ctx, owner, kaos, 3)
	if err != nil {
		t.Fatal(err)
	}
	if v.Token != "" || v.ItemCount() != 5 || len(f.carts) != 1 {
		t.Fatalf("second add: token %q, count %d, carts %d", v.Token, v.ItemCount(), len(f.carts))
	}
	if v.WeightGram() != 1000 {
		t.Fatalf("weight = %d", v.WeightGram())
	}

	v, err = uc.SetItem(ctx, owner, kaos, 0)
	if err != nil || len(v.Lines) != 0 {
		t.Fatalf("remove: %+v, %v", v, err)
	}
}

func TestExpiredGuestCartStartsOver(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(10, 75000)
	v, _ := uc.AddItem(ctx, usecase.CartOwner{}, kaos, 1)

	clock.Set(func() time.Time { return time.Now().Add(entity.CartGuestTTL + time.Hour) })
	defer clock.Set(nil)

	got, _ := uc.Get(ctx, usecase.CartOwner{Token: v.Token})
	if len(got.Lines) != 0 {
		t.Fatal("expired cart still shown")
	}
	again, err := uc.AddItem(ctx, usecase.CartOwner{Token: v.Token}, kaos, 1)
	if err != nil || again.Token == "" || again.Token == v.Token {
		t.Fatalf("expired cart reused: token %q, %v", again.Token, err)
	}
}

func TestStockAndLimits(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(3, 75000)
	habis := f.variant(0, 50000)
	owner := usecase.CartOwner{CustomerID: utils.NewID()}

	if _, err := uc.AddItem(ctx, owner, kaos, 2); err != nil {
		t.Fatal(err)
	}
	e := wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, kaos, 2); return err }(), apperror.OutOfStock)
	if e.Details["available"] != "3" || e.Details["in_cart"] != "2" {
		t.Fatalf("details = %v", e.Details)
	}
	e = wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, habis, 1); return err }(), apperror.OutOfStock)
	if e.Details["available"] != "0" {
		t.Fatalf("details = %v", e.Details)
	}
	for _, q := range []int{0, 100} {
		wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, kaos, q); return err }(), apperror.ValidationFailed)
	}
	wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, "not-a-uuid", 1); return err }(), apperror.VariantNotFound)
	wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, utils.NewID(), 1); return err }(), apperror.VariantNotFound)

	off := f.variant(5, 1000)
	l := f.catalog[off]
	l.Product.Status = entity.ProductArchived
	f.catalog[off] = l
	wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, off, 1); return err }(), apperror.VariantNotFound)
}

func TestLoweringStaysAllowedWhenStockDrops(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(5, 75000)
	owner := usecase.CartOwner{CustomerID: utils.NewID()}
	if _, err := uc.AddItem(ctx, owner, kaos, 5); err != nil {
		t.Fatal(err)
	}
	l := f.catalog[kaos]
	l.Variant.StockOnHand = 2
	f.catalog[kaos] = l

	v, _ := uc.Get(ctx, owner)
	if v.Lines[0].Problem() != entity.CartProblemInsufficientStock || !v.HasProblems() || !v.Subtotal().IsZero() {
		t.Fatalf("problem = %q, subtotal %s", v.Lines[0].Problem(), v.Subtotal())
	}
	if v.Lines[0].MaxQuantity() != 2 {
		t.Fatalf("max = %d", v.Lines[0].MaxQuantity())
	}
	if _, err := uc.SetItem(ctx, owner, kaos, 4); err != nil {
		t.Fatalf("lowering refused: %v", err)
	}
	wantCode(t, func() error { _, err := uc.SetItem(ctx, owner, kaos, 5); return err }(), apperror.OutOfStock)
	v, _ = uc.SetItem(ctx, owner, kaos, 2)
	if v.HasProblems() {
		t.Fatal("still a problem within stock")
	}
}

func TestCartFull(t *testing.T) {
	uc, f := setup()
	owner := usecase.CartOwner{CustomerID: utils.NewID()}
	for range entity.CartMaxLines {
		if _, err := uc.AddItem(ctx, owner, f.variant(5, 1000), 1); err != nil {
			t.Fatal(err)
		}
	}
	wantCode(t, func() error { _, err := uc.AddItem(ctx, owner, f.variant(5, 1000), 1); return err }(), apperror.CartFull)
}

func TestSignInMergesGuestCart(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(4, 75000)
	topi := f.variant(10, 30000)
	customer := utils.NewID()

	// The account already holds 3 kaos; the guest adds 3 more and a topi.
	if _, err := uc.AddItem(ctx, usecase.CartOwner{CustomerID: customer}, kaos, 3); err != nil {
		t.Fatal(err)
	}
	g, _ := uc.AddItem(ctx, usecase.CartOwner{}, kaos, 3)
	if _, err := uc.AddItem(ctx, usecase.CartOwner{Token: g.Token}, topi, 2); err != nil {
		t.Fatal(err)
	}

	v, err := uc.Get(ctx, usecase.CartOwner{CustomerID: customer, Token: g.Token})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, l := range v.Lines {
		got[l.Item.VariantID] = l.Item.Quantity
	}
	// kaos capped at the 4 in stock.
	if got[kaos] != 4 || got[topi] != 2 || len(f.carts) != 1 {
		t.Fatalf("merged = %v, carts %d", got, len(f.carts))
	}
	if v.Cart.ExpiresAt != nil {
		t.Fatal("customer cart must not expire")
	}
	// The guest token is spent.
	if gv, _ := uc.Get(ctx, usecase.CartOwner{Token: g.Token}); len(gv.Lines) != 0 {
		t.Fatal("guest cart still there")
	}
}

func TestItemNote(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(4, 75000)
	customer := usecase.CartOwner{CustomerID: utils.NewID()}
	if _, err := uc.AddItem(ctx, customer, kaos, 4); err != nil {
		t.Fatal(err)
	}
	g, _ := uc.AddItem(ctx, usecase.CartOwner{}, kaos, 1)
	guest := usecase.CartOwner{Token: g.Token}

	v, err := uc.SetNote(ctx, guest, kaos, "  Warna hitam ")
	if err != nil || v.Lines[0].Item.Note != "Warna hitam" {
		t.Fatalf("note: %v %+v", err, v)
	}
	// A new quantity keeps it.
	if v, _ = uc.SetItem(ctx, guest, kaos, 2); v.Lines[0].Item.Note != "Warna hitam" {
		t.Fatal("note lost with the quantity")
	}
	_, err = uc.SetNote(ctx, guest, kaos, strings.Repeat("é", 201))
	wantCode(t, err, apperror.ValidationFailed)
	_, err = uc.SetNote(ctx, guest, utils.NewID(), "x")
	wantCode(t, err, apperror.VariantNotFound)

	// Signing in brings it along, even when the quantity cannot grow.
	customer.Token = g.Token
	if v, err = uc.Get(ctx, customer); err != nil || v.Lines[0].Item.Quantity != 4 || v.Lines[0].Item.Note != "Warna hitam" {
		t.Fatalf("merged: %v %+v", err, v)
	}
	if v, _ = uc.SetNote(ctx, customer, kaos, " "); v.Lines[0].Item.Note != "" {
		t.Fatal("note not removed")
	}
}

func TestSignInWithEmptyGuestCreatesNothing(t *testing.T) {
	uc, f := setup()
	if _, err := uc.Get(ctx, usecase.CartOwner{CustomerID: utils.NewID(), Token: "stale"}); err != nil {
		t.Fatal(err)
	}
	if len(f.carts) != 0 {
		t.Fatal("cart created for nothing")
	}
}

func TestFlashPriceAndAllowance(t *testing.T) {
	uc, f := setup()
	kaos := f.variant(10, 75000)
	limit := 2
	l := f.catalog[kaos]
	l.Variant.Flash = &entity.FlashOffer{ItemID: utils.NewID(), Price: decimal.NewFromInt(50000),
		EndsAt: time.Now().Add(time.Hour), Quota: 10, Sold: 3, PerCustomerLimit: &limit}
	f.catalog[kaos] = l

	v, err := uc.AddItem(ctx, usecase.CartOwner{}, kaos, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Subtotal().Equal(decimal.NewFromInt(100000)) || v.Lines[0].MaxQuantity() != 2 {
		t.Fatalf("subtotal %s, max %d", v.Subtotal(), v.Lines[0].MaxQuantity())
	}
	// A third piece would pass the limit: refused, not sold at a mixed price.
	_, err = uc.AddItem(ctx, usecase.CartOwner{Token: v.Token}, kaos, 1)
	if e := wantCode(t, err, apperror.FlashSaleLimitExceeded); e.Details["max"] != "2" {
		t.Fatalf("details = %v", e.Details)
	}
}
