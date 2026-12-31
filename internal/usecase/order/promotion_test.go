package order

import (
	"context"
	"errors"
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

// fakePromotions prices with the real engine and counts uses in the world.
type fakePromotions struct{ w *world }

func (f fakePromotions) Cart(_ context.Context, _ *gorm.DB, in usecase.PromotionCartInput) (*entity.PromotionCart, error) {
	c := &entity.PromotionCart{Now: clock.Now(), Autos: f.w.autos}
	for _, code := range in.Codes {
		v := f.w.vouchers[code]
		v.Code = code
		c.Vouchers = append(c.Vouchers, v)
	}
	for _, l := range in.Lines {
		c.Lines = append(c.Lines, entity.PromotionLine{BranchID: l.BranchID, VariantID: l.Variant.ID, ProductID: l.Product.ID,
			Quantity: l.Item.Quantity, UnitPrice: l.UnitPrice(), IsFlash: l.Flash() != nil})
	}
	return c, nil
}

func (f fakePromotions) Claim(_ context.Context, _ *gorm.DB, orders []*entity.Order) error {
	for _, o := range orders {
		if f.w.usedUp && len(o.Promotions) > 0 {
			return apperror.New(apperror.PromotionUsedUp, "used up")
		}
		if err := f.count(o, 1); err != nil {
			return err
		}
	}
	return nil
}

func (f fakePromotions) Release(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	return f.count(o, -1)
}
func (f fakePromotions) Reclaim(_ context.Context, _ *gorm.DB, o *entity.Order) error {
	return f.count(o, 1)
}

func (f fakePromotions) count(o *entity.Order, by int) error {
	if f.w.claims == nil {
		f.w.claims, f.w.held = map[string]int{}, map[string]map[string]bool{}
	}
	for _, p := range o.Promotions {
		held := f.w.held[p.PromotionID]
		if held == nil {
			held = map[string]bool{}
			f.w.held[p.PromotionID] = held
		}
		if held[o.ID] == (by > 0) {
			return errors.New("claimed or released twice")
		}
		held[o.ID] = by > 0
		// One use for a whole checkout, whatever the number of parcels.
		uses := map[string]bool{}
		for id, yes := range held {
			if yes {
				uses[f.w.orders[id].CheckoutID] = true
			}
		}
		f.w.claims[p.PromotionID] = len(uses)
	}
	// The order as stored was copied before; keep what it got.
	if s := f.w.orders[o.ID]; s != nil {
		s.Promotions = o.Promotions
	}
	return nil
}

func promo(reward entity.PromotionReward, change func(p *entity.Promotion)) entity.Promotion {
	p := entity.Promotion{ID: utils.NewID(), Kind: entity.PromotionAuto, Status: entity.PromotionActive, Name: string(reward),
		StartsAt: clock.Now().Add(-time.Hour), Audience: entity.AudienceEveryone, Scope: entity.PromotionScopeAll,
		Reward: reward, IsCombinable: true}
	change(&p)
	return p
}

func (f *fixture) voucher(code string, p entity.Promotion) {
	p.Kind = entity.PromotionVoucher
	if f.w.vouchers == nil {
		f.w.vouchers = map[string]entity.PromotionVoucherInput{}
	}
	f.w.vouchers[code] = entity.PromotionVoucherInput{
		Voucher: &entity.PromotionCode{ID: utils.NewID(), Code: code, IsActive: true}, Promotion: &p}
}

func TestPlaceWithPromotions(t *testing.T) {
	f := newFixture(t)
	f.w.autos = []entity.Promotion{promo(entity.RewardPercentage, func(p *entity.Promotion) { p.Percent = rp(10) })}
	most := rp(10000)
	f.voucher("ONGKIR", promo(entity.RewardFreeShipping, func(p *entity.Promotion) { p.MaxDiscount = &most }))

	in := f.input("key-promo-00000001")
	in.VoucherCodes = []string{"ONGKIR"}
	_, err := f.uc.Place(context.Background(), in)
	var e *apperror.AppError
	if !errors.As(err, &e) || e.BizCode != apperror.PriceChanged {
		t.Fatalf("old total: %v", err)
	}
	// 125.000 - 12.500 + 18.000 - 10.000
	in.ExpectedTotal = rp(120500)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	if !o.Discount.Equal(rp(12500)) || !o.ShippingCost.Equal(rp(8000)) || !o.Total.Equal(rp(120500)) || len(o.Promotions) != 2 {
		t.Fatalf("order = %s off, %s shipping, %s total, %d promotions", o.Discount, o.ShippingCost, o.Total, len(o.Promotions))
	}
	if !o.Subtotal.Add(o.ShippingCost).Sub(o.Discount).Equal(o.Total) {
		t.Error("amounts do not add up")
	}
	for id, n := range f.w.claims {
		if n != 1 {
			t.Errorf("%s claimed %d times", id, n)
		}
	}

	// Expired: given back; paid late and filled: taken again.
	f.w.orders[o.ID].ExpiresAt = clock.Now().Add(-time.Minute)
	if n, err := f.uc.ExpireDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("expire = %d, %v", n, err)
	}
	for id, n := range f.w.claims {
		if n != 0 {
			t.Errorf("%s still claimed after expiry", id)
		}
	}
	if err := f.notify(o.OrderNo+"-P1", payment.StatusPaid, 120500); err != nil {
		t.Fatal(err)
	}
	for id, n := range f.w.claims {
		if n != 1 {
			t.Errorf("%s claimed %d times after a late payment", id, n)
		}
	}
}

func TestPlaceStopsWhenAPromotionRunsOut(t *testing.T) {
	f := newFixture(t)
	f.w.autos = []entity.Promotion{promo(entity.RewardFixedAmount, func(p *entity.Promotion) { p.Amount = rp(25000) })}
	f.w.usedUp = true
	in := f.input("key-promo-00000002")
	in.ExpectedTotal = rp(118000)
	if _, err := f.uc.Place(context.Background(), in); codeOf(err) != apperror.PromotionUsedUp {
		t.Fatalf("error = %v", err)
	}
}

func TestFreeOrderIsPaidAtOnce(t *testing.T) {
	f := newFixture(t)
	f.voucher("GRATIS", promo(entity.RewardPercentage, func(p *entity.Promotion) { p.Percent = rp(100) }))
	in := f.input("key-promo-00000003")
	in.Shipments = ships(entity.CourierPickup, "PICKUP")
	in.VoucherCodes = []string{"GRATIS"}
	in.ExpectedTotal = rp(0)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	o := placed.Order
	if o.Status != entity.OrderPaid || o.Invoice == nil || len(f.w.payments) != 0 || placed.RedirectURL != "" {
		t.Fatalf("order = %s, invoice %v, %d payments", o.Status, o.Invoice, len(f.w.payments))
	}
	if v := f.w.variants[f.v1]; v.StockOnHand != 3 || v.StockReserved != 0 {
		t.Errorf("stock = %d on hand, %d reserved", v.StockOnHand, v.StockReserved)
	}
	// No money came in, so none goes back.
	if _, err := f.uc.Cancel(context.Background(), o.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}, cancelWith("salah pesan")); err != nil {
		t.Fatal(err)
	}
	if f.w.orders[o.ID].NeedsRefund {
		t.Error("a free order asks for a refund")
	}
	for _, n := range f.w.claims {
		if n != 0 {
			t.Error("the voucher was not given back")
		}
	}
}
