package order

import (
	"context"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

const bdgID = "00000000-0000-0000-0000-0000000000b2"

// twoBranches has v1 only at the head office and v2 only in Bandung, with one
// percentage off everything and one voucher for the delivery.
func twoBranches(t *testing.T) (*fixture, usecase.CheckoutInput) {
	f := newFixture(t)
	f.w.branches = []entity.BranchStock{
		{Branch: entity.Branch{ID: hqID, Name: "Pusat", City: "Jakarta", IsHQ: true, IsActive: true}, Available: map[string]int{f.v1: 5}},
		{Branch: entity.Branch{ID: bdgID, Name: "Bandung", IsActive: true}, Available: map[string]int{f.v2: 1}},
	}
	f.w.autos = []entity.Promotion{promo(entity.RewardPercentage, func(p *entity.Promotion) { p.Percent = rp(10) })}
	most := rp(10000)
	f.voucher("ONGKIR", promo(entity.RewardFreeShipping, func(p *entity.Promotion) { p.MaxDiscount = &most }))
	in := f.input("key-branches-0000001")
	in.VoucherCodes = []string{"ONGKIR"}
	in.Shipments = append(ships("kilat", "REG"), usecase.ShipmentChoice{BranchID: bdgID, CourierCode: "kilat", ServiceCode: "REG"})
	// 125.000 - 12.500 + 2 × 18.000 - 10.000
	in.ExpectedTotal = rp(138500)
	return f, in
}

func (f *fixture) at(branch string) *entity.Order {
	f.t.Helper()
	for _, o := range f.w.orders {
		if o.BranchID == branch {
			return o
		}
	}
	f.t.Fatalf("no order ships from %s", branch)
	return nil
}

func (f *fixture) uses(want int) {
	f.t.Helper()
	if len(f.w.claims) != 2 {
		f.t.Fatalf("%d promotions claimed", len(f.w.claims))
	}
	for id, n := range f.w.claims {
		if n != want {
			f.t.Errorf("promotion %s used %d times, want %d", id, n, want)
		}
	}
}

func placeTwo(t *testing.T) (*fixture, *entity.Order, *entity.Order, *usecase.PlacedOrder) {
	t.Helper()
	f, in := twoBranches(t)
	placed, err := f.uc.Place(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.w.orders) != 2 {
		t.Fatalf("%d orders", len(f.w.orders))
	}
	return f, f.at(hqID), f.at(bdgID), placed
}

func TestTwoBranchesMakeTwoOrdersAndOneBill(t *testing.T) {
	f, jkt, bdg, placed := placeTwo(t)
	if jkt.CheckoutID != bdg.CheckoutID || jkt.OrderNo == bdg.OrderNo {
		t.Fatal("not two orders of one checkout")
	}
	if len(jkt.Items) != 1 || jkt.Items[0].VariantID != f.v1 || len(bdg.Items) != 1 || bdg.Items[0].VariantID != f.v2 {
		t.Fatalf("items: %+v / %+v", jkt.Items, bdg.Items)
	}
	for _, o := range []*entity.Order{jkt, bdg} {
		if !o.Subtotal.Add(o.ShippingCost).Sub(o.Discount).Equal(o.Total) {
			t.Errorf("%s does not add up", o.OrderNo)
		}
		if !o.ExpiresAt.Equal(jkt.ExpiresAt) {
			t.Error("two deadlines for one bill")
		}
	}
	// 10% of each, and the delivery voucher shared by the fees.
	if !jkt.Discount.Equal(rp(10000)) || !bdg.Discount.Equal(rp(2500)) || !jkt.ShippingCost.Equal(rp(13000)) || !bdg.ShippingCost.Equal(rp(13000)) {
		t.Errorf("discount %s/%s, delivery %s/%s", jkt.Discount, bdg.Discount, jkt.ShippingCost, bdg.ShippingCost)
	}
	if len(f.w.payments) != 1 {
		t.Fatalf("%d payments", len(f.w.payments))
	}
	p := placed.Order.Payment
	if !p.Amount.Equal(rp(138500)) || !p.PartOf(jkt.ID).Equal(jkt.Total) || !p.PartOf(bdg.ID).Equal(bdg.Total) {
		t.Fatalf("payment = %s, parts %+v", p.Amount, p.Parts)
	}
	f.uses(1)

	// The one link opens both orders.
	for _, o := range []*entity.Order{jkt, bdg} {
		if _, err := f.uc.Get(context.Background(), o.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}); err != nil {
			t.Errorf("%s: %v", o.OrderNo, err)
		}
	}
}

// Paid together, then one is cancelled: the other goes on at the price it had.
func TestCancelOneOfTwoPaidOrders(t *testing.T) {
	f, jkt, bdg, placed := placeTwo(t)
	if err := f.notify(placed.Order.Payment.InvoiceNo, payment.StatusPaid, 138500); err != nil {
		t.Fatal(err)
	}
	if jkt.Status != entity.OrderPaid || bdg.Status != entity.OrderPaid || jkt.Invoice == nil || bdg.Invoice == nil {
		t.Fatalf("after paying: %s, %s", jkt.Status, bdg.Status)
	}
	// Paid once, whatever the number of parcels; the gateway may repeat itself.
	if err := f.notify(placed.Order.Payment.InvoiceNo, payment.StatusPaid, 138500); err != nil {
		t.Fatal(err)
	}
	if len(f.w.money) != 1 || f.w.money[0] != "received 138500" {
		t.Fatalf("money = %v", f.w.money)
	}

	total := jkt.Total
	access := usecase.OrderAccess{Token: placed.AccessToken}
	if _, err := f.uc.Cancel(context.Background(), bdg.OrderNo, access, cancelWith("salah pesan")); err != nil {
		t.Fatal(err)
	}
	if bdg.Status != entity.OrderCancelled || !bdg.NeedsRefund || jkt.Status != entity.OrderPaid || jkt.NeedsRefund || !jkt.Total.Equal(total) {
		t.Fatalf("Bandung %s, Jakarta %s at %s", bdg.Status, jkt.Status, jkt.Total)
	}
	// The promotions stay used while one of the orders has them.
	f.uses(1)
	if _, err := f.uc.Cancel(context.Background(), jkt.OrderNo, access, cancelWith("salah pesan")); err != nil {
		t.Fatal(err)
	}
	f.uses(0)
}

func TestCancelBeforePayingEndsTheWholeBill(t *testing.T) {
	f, jkt, bdg, placed := placeTwo(t)
	if _, err := f.uc.Cancel(context.Background(), bdg.OrderNo, usecase.OrderAccess{Token: placed.AccessToken}, usecase.CancelInput{}); err != nil {
		t.Fatal(err)
	}
	if jkt.Status != entity.OrderCancelled || bdg.Status != entity.OrderCancelled {
		t.Fatalf("Jakarta %s, Bandung %s", jkt.Status, bdg.Status)
	}
	if f.w.variants[f.v1].StockReserved != 0 || f.w.variants[f.v2].StockReserved != 0 {
		t.Error("stock still held")
	}
	f.uses(0)
}

// The bill expires as one; paid too late, each order is filled if it still can.
func TestTwoOrdersPaidLate(t *testing.T) {
	f, jkt, bdg, placed := placeTwo(t)
	for _, o := range f.w.orders {
		o.ExpiresAt = clock.Now().Add(-time.Minute)
	}
	if n, err := f.uc.ExpireDue(context.Background()); err != nil || n != 1 {
		t.Fatalf("expire = %d, %v", n, err)
	}
	if jkt.Status != entity.OrderExpired || bdg.Status != entity.OrderExpired {
		t.Fatalf("Jakarta %s, Bandung %s", jkt.Status, bdg.Status)
	}
	f.uses(0)

	f.w.variants[f.v2].StockOnHand = 0 // sold to somebody else meanwhile
	if err := f.notify(placed.Order.Payment.InvoiceNo, payment.StatusPaid, 138500); err != nil {
		t.Fatal(err)
	}
	if jkt.Status != entity.OrderPaid || jkt.NeedsRefund || bdg.Status != entity.OrderExpired || !bdg.NeedsRefund {
		t.Fatalf("Jakarta %s (%v), Bandung %s (%v)", jkt.Status, jkt.NeedsRefund, bdg.Status, bdg.NeedsRefund)
	}
	f.uses(1)
}

// Another branch ships by now: the shopper has to see it first.
func TestPlaceStopsWhenTheBranchesChanged(t *testing.T) {
	f, in := twoBranches(t)
	f.w.branches[1].Available[f.v1] = 5
	if _, err := f.uc.Place(context.Background(), in); codeOf(err) != apperror.BranchChanged {
		t.Fatalf("error = %v", err)
	}
	if len(f.w.orders) != 0 || f.w.cart == nil {
		t.Error("something was ordered")
	}
}
