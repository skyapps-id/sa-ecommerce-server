package main

import (
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

// What is sold over the counter, at once or on credit; bons.go has what
// buyers on credit pay later.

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

// counterSale sells one to three things, now and then on credit. Now and then a piece
// comes back.
func (d *demo) counterSale(key string, b *branch, goods []good) error {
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
		in, err := d.basket(b, goods)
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
	from := sold.CashAccountID
	if from == "" {
		from = b.till
	}
	_, err = d.ctn.StoreSaleUsecase.Return(d.ctx, b.keeper, sold.ID, entity.StoreSaleReturnInput{ClientID: key, CashAccountID: from,
		Reason: reasons[why], Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: sold.Lines[0].ID, Qty: rp(1), Restock: why != 1}}})
	return d.soft("store return", err)
}

// good is a variant on a shelf.
type good struct {
	ID          string
	Price, Free float64
}

// shelf is what the branch's counter has enough of.
func (d *demo) shelf(b *branch) ([]good, error) {
	var goods []good
	err := d.db.WithContext(d.ctx).Raw(`
SELECT v.id, v.price, sum(sb.qty_available) AS free
FROM product_variants v
JOIN products p ON p.id = v.product_id AND p.status = 'active'
JOIN stock_balances sb ON sb.variant_id = v.id AND sb.warehouse_id = ?
WHERE v.is_active GROUP BY v.id HAVING sum(sb.qty_available) >= 4 ORDER BY v.id`, b.counter).Scan(&goods).Error
	return goods, err
}

// basket picks from the shelf; dear things sell less.
func (d *demo) basket(b *branch, goods []good) (entity.StoreSaleInput, error) {
	in := entity.StoreSaleInput{WarehouseID: b.counter}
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
			qty = min(qty+int64(d.rng.IntN(3)), int64(goods[pick].Free))
		}
		in.Lines = append(in.Lines, entity.StoreSaleLineInput{VariantID: goods[pick].ID, Qty: rp(qty), UnitPrice: decimal.NewFromFloat(goods[pick].Price)})
		total += goods[pick].Price * float64(qty)
	}
	// Haggling: a round amount off a bigger buy.
	if total > 300_000 && d.chance(0.25) {
		in.DiscountKind, in.DiscountValue = entity.DiscountAmount, rp(10_000)
		total -= 10_000
	}
	if total > 150_000 && d.chance(0.12) {
		if ok, err := d.onCredit(b, &in, total); ok || err != nil {
			return in, err
		}
	}
	if d.chance(0.35) {
		if err := d.named(&in); err != nil {
			return in, err
		}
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

// named says who buys: someone who bought before, online or here, someone the
// cashier adds so they earn points, or only a name on the receipt.
func (d *demo) named(in *entity.StoreSaleInput) error {
	x := d.rng.Float64()
	if x < 0.4 {
		// Registered before today: a run that stopped halfway picks the same again.
		var ids []string
		if err := d.db.WithContext(d.ctx).Raw("SELECT id FROM customers WHERE created_at < ? ORDER BY id", clock.Today()).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			in.CustomerID = ids[d.rng.IntN(len(ids))]
			return nil
		}
	}
	who := d.newName()
	if x < 0.6 {
		c, err := d.ctn.CustomerUsecase.Save(d.ctx, "", entity.CustomerInput{Name: who.Name, Phone: who.Phone, CreditAllowed: true})
		if err != nil {
			return d.soft("new customer", err)
		}
		in.CustomerID = c.ID
		return nil
	}
	in.BuyerName, in.BuyerPhone = who.Name, who.Phone
	return nil
}

// counterSteps are the day's sales in the stores.
func (d *demo) counterSteps(day time.Time) []step {
	// Dice of its own, so the day's orders stay as they were.
	d.rng = dice(day, "store")
	var out []step
	for i, v := range d.visits(day) {
		key := fmt.Sprintf("store%d", i)
		out = append(out, step{v.at, key, func() error {
			goods, err := d.shelf(v.branch)
			if err != nil {
				return err
			}
			return d.counterSale("demo-"+day.Format("20060102")+"-"+key, v.branch, goods)
		}})
	}
	return out
}
