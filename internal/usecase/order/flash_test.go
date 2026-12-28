package order

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// fakeFlash claims and releases quota on the world's flash items, the way
// the repository does; the session is always live here.
type fakeFlash struct{ w *world }

func (f fakeFlash) FindAll(context.Context, int) ([]entity.FlashSale, error) { return nil, nil }
func (f fakeFlash) FindByID(context.Context, *gorm.DB, string) (*entity.FlashSale, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f fakeFlash) FindCurrent(context.Context, time.Time, time.Time) (*entity.FlashSale, error) {
	return nil, gorm.ErrRecordNotFound
}
func (f fakeFlash) LockSchedule(context.Context, *gorm.DB) error { return nil }
func (f fakeFlash) Overlapping(context.Context, *gorm.DB, *entity.FlashSale) ([]entity.FlashSale, error) {
	return nil, nil
}
func (f fakeFlash) Create(context.Context, *gorm.DB, *entity.FlashSale) error { return nil }
func (f fakeFlash) Update(context.Context, *gorm.DB, *entity.FlashSale) error { return nil }
func (f fakeFlash) Delete(context.Context, *gorm.DB, string) error            { return nil }
func (f fakeFlash) HasOrders(context.Context, *gorm.DB, string) (bool, error) { return false, nil }
func (f fakeFlash) Variants(context.Context, *gorm.DB, []string) ([]entity.FlashVariant, error) {
	return nil, nil
}
func (f fakeFlash) SearchVariants(context.Context, string, int) ([]entity.FlashVariant, error) {
	return nil, nil
}
func (f fakeFlash) Claim(_ context.Context, _ *gorm.DB, id string, qty int) (bool, error) {
	it := f.w.flash[id]
	if it == nil || it.Sold+qty > it.Quota {
		return false, nil
	}
	it.Sold += qty
	return true, nil
}
func (f fakeFlash) Release(_ context.Context, _ *gorm.DB, orderID string) error {
	for _, it := range f.w.orders[orderID].Items {
		if it.FlashSaleItemID != nil {
			fi := f.w.flash[*it.FlashSaleItemID]
			fi.Sold = max(fi.Sold-it.Quantity, 0)
		}
	}
	return nil
}

// withFlash puts v1 (Rp 50.000) on a flash sale at Rp 40.000; the offer the
// cart reads says sold of quota, while the item itself is at actualSold.
func (f *fixture) withFlash(quota, sold, actualSold int, limit *int) string {
	id := utils.NewID()
	if f.w.flash == nil {
		f.w.flash = map[string]*entity.FlashSaleItem{}
	}
	f.w.flash[id] = &entity.FlashSaleItem{ID: id, VariantID: f.v1, FlashPrice: rp(40000), Quota: quota, Sold: actualSold}
	f.w.variants[f.v1].Flash = &entity.FlashOffer{ItemID: id, Price: rp(40000), EndsAt: clock.Now().Add(time.Hour),
		Quota: quota, Sold: sold, PerCustomerLimit: limit}
	return id
}

// flashInput: 2 × 40.000 + 25.000 + 18.000 shipping.
func (f *fixture) flashInput(key string) usecase.CheckoutInput {
	in := f.input(key)
	in.ExpectedTotal = rp(123000)
	return in
}

func TestFlashCheckoutClaimsQuota(t *testing.T) {
	f := newFixture(t)
	item := f.withFlash(5, 0, 0, nil)
	placed, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000001"))
	if err != nil {
		t.Fatal(err)
	}
	o := f.w.orders[placed.Order.ID]
	if o.Total.IntPart() != 123000 || o.Subtotal.IntPart() != 105000 {
		t.Fatalf("total = %s, subtotal = %s", o.Total, o.Subtotal)
	}
	var flashItem *entity.OrderItem
	for i := range o.Items {
		if o.Items[i].VariantID == f.v1 {
			flashItem = &o.Items[i]
		}
	}
	if flashItem == nil || flashItem.FlashSaleItemID == nil || *flashItem.FlashSaleItemID != item ||
		flashItem.Price.IntPart() != 40000 {
		t.Fatalf("flash item = %+v", flashItem)
	}
	if f.w.flash[item].Sold != 2 {
		t.Fatalf("sold = %d, want 2", f.w.flash[item].Sold)
	}
	// 30 minutes to pay, not the usual hour.
	if left := time.Until(o.ExpiresAt); left > 31*time.Minute || left < 29*time.Minute {
		t.Fatalf("expires in %s", left)
	}
}

func TestFlashQuotaRunsOutWhilePlacing(t *testing.T) {
	f := newFixture(t)
	// The cart saw 5 left; meanwhile others bought 4 of them.
	f.withFlash(5, 0, 4, nil)
	_, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000002"))
	if codeOf(err) != apperror.FlashSaleSoldOut {
		t.Fatalf("err = %v, want FLASH_SALE_SOLD_OUT", err)
	}
}

func TestFlashLimitNeedsSignIn(t *testing.T) {
	f := newFixture(t)
	limit := 2
	f.withFlash(5, 0, 0, &limit)
	_, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000003"))
	if codeOf(err) != apperror.FlashSaleLoginRequired {
		t.Fatalf("err = %v, want FLASH_SALE_LOGIN_REQUIRED", err)
	}
}

func TestFlashCartOverAllowanceIsNotReady(t *testing.T) {
	f := newFixture(t)
	// Only 1 left at the flash price, 2 in the cart.
	f.withFlash(5, 4, 4, nil)
	_, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000004"))
	if codeOf(err) != apperror.CartNotReady {
		t.Fatalf("err = %v, want CART_NOT_READY", err)
	}
}

func TestFlashQuotaReturnsOnExpiryAndLatePaymentIsRefunded(t *testing.T) {
	f := newFixture(t)
	item := f.withFlash(5, 0, 0, nil)
	placed, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000005"))
	if err != nil {
		t.Fatal(err)
	}
	defer clock.Set(nil)
	clock.Set(func() time.Time { return time.Now().Add(31 * time.Minute) })
	if n, err := f.uc.ExpireDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if f.w.flash[item].Sold != 0 {
		t.Fatalf("sold = %d after expiry, want 0", f.w.flash[item].Sold)
	}
	// Paid after expiry: a flash price is not filled late, the money goes back.
	o := placed.Order
	if err := f.notify(o.OrderNo+"-P1", payment.StatusPaid, 123000); err != nil {
		t.Fatal(err)
	}
	if got := f.w.orders[o.ID]; got.Status != entity.OrderExpired || !got.NeedsRefund {
		t.Fatalf("late payment = %s, needs refund %v", got.Status, got.NeedsRefund)
	}
	if f.w.flash[item].Sold != 0 {
		t.Fatal("late payment took the quota again")
	}
}

func TestFlashQuotaReturnsWhenAdminCancelsPaidOrder(t *testing.T) {
	f := newFixture(t)
	item := f.withFlash(5, 0, 0, nil)
	placed, err := f.uc.Place(context.Background(), f.flashInput("key-flash-000000006"))
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	if err := f.notify(o.OrderNo+"-P1", payment.StatusPaid, 123000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.AdminCancel(context.Background(), o.OrderNo, adminA,
		usecase.AdminCancelInput{Reason: "stok rusak"}); err != nil {
		t.Fatal(err)
	}
	if f.w.flash[item].Sold != 0 {
		t.Fatalf("sold = %d after cancel, want 0", f.w.flash[item].Sold)
	}
}
