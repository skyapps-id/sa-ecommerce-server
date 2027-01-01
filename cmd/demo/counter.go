package main

import (
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// What is sold over the counter.

// visit is a buyer in a branch at a moment of the day.
type visit struct {
	at     time.Time
	branch *branch
}

// visits is who comes to each branch today: a handful, more at weekends.
func (d *demo) visits(day time.Time) []visit {
	hours := []int{10, 11, 11, 12, 13, 14, 15, 16, 16, 17, 18, 19}
	var out []visit
	for _, b := range d.branches {
		n := 2 + d.rng.IntN(4)
		if w := day.Weekday(); w == time.Saturday || w == time.Sunday {
			n += 2
		}
		for range n {
			h := hours[d.rng.IntN(len(hours))]
			out = append(out, visit{day.Add(time.Duration(h)*time.Hour + time.Duration(d.rng.IntN(3600))*time.Second), b})
		}
	}
	return out
}

// counterSale sells one to three things, paid at once. Now and then a piece
// comes back.
func (d *demo) counterSale(key string, b *branch) error {
	// A run cut off in this step plays it again at the same moment.
	var done struct{ ID, Status string }
	if err := d.db.WithContext(d.ctx).Raw("SELECT id, status FROM store_sales WHERE branch_id = ? AND created_at = ? AND created_by = ? LIMIT 1",
		b.ID, d.at, b.keeper).Scan(&done).Error; err != nil {
		return err
	}
	if done.Status == string(entity.StoreSalePosted) {
		return nil
	}
	if done.Status != string(entity.StoreSaleDraft) {
		in, err := d.basket(b)
		if err != nil || len(in.Lines) == 0 {
			return err
		}
		draft, err := d.ctn.StoreSaleUsecase.Save(d.ctx, b.keeper, "", in)
		if err != nil {
			return d.soft("store sale", err)
		}
		done.ID = draft.ID
	}
	sold, err := d.ctn.StoreSaleUsecase.Post(d.ctx, b.keeper, done.ID)
	if err != nil {
		return d.soft("store sale", err)
	}
	d.count.store++
	if !d.chance(0.04) {
		return nil
	}
	d.wait(15*time.Minute, 50*time.Minute)
	reasons := []string{"Salah beli ukuran", "Barang cacat", "Tidak jadi dipakai"}
	why := d.rng.IntN(len(reasons))
	_, err = d.ctn.StoreSaleUsecase.Return(d.ctx, b.keeper, sold.ID, entity.StoreSaleReturnInput{ClientID: key, CashAccountID: sold.CashAccountID,
		Reason: reasons[why], Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: sold.Lines[0].ID, Qty: rp(1), Restock: why != 1}}})
	return d.soft("store return", err)
}

// basket picks from what the branch has free; dear things sell less.
func (d *demo) basket(b *branch) (entity.StoreSaleInput, error) {
	var goods []struct {
		ID    string
		Price float64
		Free  float64
	}
	in := entity.StoreSaleInput{WarehouseID: b.warehouse}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT v.id, v.price, sum(sb.qty_available) AS free
FROM product_variants v
JOIN products p ON p.id = v.product_id AND p.status = 'active'
JOIN stock_balances sb ON sb.variant_id = v.id AND sb.warehouse_id = ?
WHERE v.is_active GROUP BY v.id HAVING sum(sb.qty_available) >= 4 ORDER BY v.id`, b.warehouse).Scan(&goods).Error; err != nil {
		return in, err
	}
	if len(goods) == 0 {
		d.count.skipped++
		return in, nil
	}
	weight := func(i int) float64 { return math.Min(1, math.Pow(200_000/math.Max(goods[i].Price, 1), 1.2)) }
	sum := 0.0
	for i := range goods {
		sum += weight(i)
	}
	total, taken := 0.0, map[int]bool{}
	for range 1 + d.rng.IntN(3) {
		x, pick := d.rng.Float64()*sum, 0
		for x -= weight(0); x > 0 && pick < len(goods)-1; x -= weight(pick) {
			pick++
		}
		if taken[pick] {
			continue
		}
		taken[pick] = true
		qty := int64(1)
		if goods[pick].Price < 150_000 {
			qty += int64(d.rng.IntN(3))
		}
		in.Lines = append(in.Lines, entity.StoreSaleLineInput{VariantID: goods[pick].ID, Qty: rp(qty), UnitPrice: decimal.NewFromFloat(goods[pick].Price)})
		total += goods[pick].Price * float64(qty)
	}
	// Haggling: a round amount off a bigger buy.
	if total > 300_000 && d.chance(0.25) {
		in.DiscountKind, in.DiscountValue = entity.DiscountAmount, rp(10_000)
		total -= 10_000
	}
	if d.chance(0.35) {
		who := d.newName()
		in.BuyerName, in.BuyerPhone = who.Name, who.Phone
	}
	switch x := d.rng.Float64(); {
	case x < 0.55 && total < 1_500_000:
		in.PaymentMethod, in.CashAccountID = entity.StorePayCash, b.till
		// Notes of 50,000, as they come.
		paid := rp(int64(math.Ceil(total/50_000)) * 50_000)
		in.ReceivedAmount = &paid
	case x < 0.85:
		in.PaymentMethod, in.CashAccountID = entity.StorePayQRIS, d.bank
	default:
		in.PaymentMethod, in.CashAccountID = entity.StorePayTransfer, d.bank
	}
	return in, nil
}

// counterSteps are the day's sales in the stores.
func (d *demo) counterSteps(day time.Time) []step {
	// Dice of its own, so the day's orders stay as they were.
	d.rng = dice(day, "store")
	var out []step
	for i, v := range d.visits(day) {
		key := fmt.Sprintf("store%d", i)
		out = append(out, step{v.at, key, func() error {
			return d.counterSale("demo-"+day.Format("20060102")+"-"+key, v.branch)
		}})
	}
	return out
}
