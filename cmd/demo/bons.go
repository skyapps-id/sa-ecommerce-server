package main

import (
	"fmt"
	"hash/fnv"
	"math"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

// Sales on credit: who gets one, and when they pay.

// onCredit turns the sale into a bon for a regular of the branch who can still
// owe that much and is not late; now and then a new one. False leaves the sale as it is.
func (d *demo) onCredit(b *branch, in *entity.StoreSaleInput, total float64) (bool, error) {
	down := decimal.Zero
	if total > 400_000 && d.chance(0.4) {
		down = decimal.NewFromFloat(math.Floor(total*(0.2+0.3*d.rng.Float64())/10_000) * 10_000)
	}
	var known []string
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT b.id FROM customers b
WHERE b.credit_allowed AND EXISTS (SELECT 1 FROM store_sales s WHERE s.customer_id = b.id AND s.payment_method = 'credit')
  AND NOT EXISTS (SELECT 1 FROM store_sales s WHERE s.customer_id = b.id AND s.payment_method = 'credit' AND (s.branch_id <> @branch
      OR s.status = 'posted' AND s.owed_amount > 0 AND s.due_date < @today))
  AND (b.credit_limit IS NULL OR b.credit_limit >= @more + (SELECT COALESCE(sum(s.owed_amount), 0) FROM store_sales s
      WHERE s.customer_id = b.id AND s.status = 'posted'))
ORDER BY b.id`, map[string]any{"branch": b.ID, "today": clock.Today(), "more": decimal.NewFromFloat(total).Sub(down)}).Scan(&known).Error; err != nil {
		return false, err
	}
	// The first few are all new; later mostly the same people come back.
	if len(known) > 0 && !d.chance(math.Max(0.05, 0.9-0.1*float64(len(known)))) {
		in.CustomerID = known[d.rng.IntN(len(known))]
	} else {
		c, err := d.ctn.CustomerUsecase.Save(d.ctx, "", d.newRegular(total))
		if err != nil {
			return false, d.soft("new customer", err)
		}
		in.CustomerID = c.ID
	}
	days := 30
	if d.chance(0.3) {
		days = 14
	}
	due := clock.Today().AddDate(0, 0, days)
	in.PaymentMethod, in.DueDate, in.DownAmount = entity.StorePayCredit, &due, down
	if down.IsPositive() {
		in.CashAccountID = b.till
	}
	return true, nil
}

// newRegular is a person or a small business nearby.
func (d *demo) newRegular(total float64) entity.CustomerInput {
	who := d.newName()
	in := entity.CustomerInput{Name: who.Name, Phone: who.Phone, CreditAllowed: true}
	if d.chance(0.4) {
		kinds := []string{"Toko", "Salon", "Kafe", "Butik", "Laundry", "Warung", "Kos"}
		names := []string{"Rejeki", "Barokah", "Melati", "Cempaka", "Sinar Jaya", "Mekar Sari", "Anugerah", "Harapan", "Kenanga", "Maju Bersama"}
		in.Name = kinds[d.rng.IntN(len(kinds))] + " " + names[d.rng.IntN(len(names))]
		in.Notes = "Kontak: " + who.Name
	}
	streets := []string{"Jl. Melati", "Jl. Kenanga", "Jl. Anggrek", "Jl. Merdeka", "Jl. Cendana", "Jl. Mawar", "Jl. Flamboyan", "Jl. Pahlawan"}
	in.Address = fmt.Sprintf("%s No. %d", streets[d.rng.IntN(len(streets))], 1+d.rng.IntN(90))
	if limits := []int64{1_000_000, 2_000_000, 3_000_000, 5_000_000}; d.chance(0.8) {
		limit := rp(limits[d.rng.IntN(len(limits))])
		if limit.LessThan(decimal.NewFromFloat(total)) {
			limit = rp(5_000_000)
		}
		in.CreditLimit = &limit
	}
	return in
}

// instalment is a part of a bon and when it is paid; the last one of a list
// pays what is left unless it is open.
type instalment struct {
	days int // after the due date
	part float64
	open bool
}

// habit is how this bon gets paid. It follows from its id alone, so a later
// run of the demo goes on with it.
func habit(saleID string) []instalment {
	h := fnv.New32a()
	_, _ = h.Write([]byte(saleID))
	n := int(h.Sum32())
	vary := func(lo, hi int) int { return lo + n/100%(hi-lo+1) }
	switch x := n % 100; {
	case x < 55: // on time
		return []instalment{{days: vary(-6, 1)}}
	case x < 74: // in two parts
		return []instalment{{days: -10, part: 0.5}, {days: vary(0, 4)}}
	case x < 90: // late
		return []instalment{{days: vary(6, 18), part: 0.4}, {days: vary(24, 58)}}
	case x < 96: // very late
		return []instalment{{days: vary(70, 115)}}
	default: // a little, then nothing
		return []instalment{{days: 10, part: 0.3, open: true}}
	}
}

// settleBons takes what buyers come to pay today.
func (d *demo) settleBons(time.Time) error {
	var bons []struct {
		ID, Number, CustomerID, BranchID string
		DueDate, BusinessDate            time.Time
		Owed, Total                      decimal.Decimal
		Paid                             int
	}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT s.id, s.number, s.customer_id, s.branch_id, s.due_date, s.business_date, s.owed_amount AS owed, s.total_amount AS total,
       (SELECT count(*) FROM receivable_payments p WHERE p.client_id LIKE 'demo-bon-' || s.id || '-%') AS paid
FROM store_sales s WHERE s.status = 'posted' AND s.payment_method = 'credit' AND s.owed_amount > 0 AND s.business_date < ?
ORDER BY s.due_date, s.number`, clock.Today()).Scan(&bons).Error; err != nil {
		return err
	}
	for _, s := range bons {
		plan := d.habits(s.ID)
		if s.Paid >= len(plan) {
			continue
		}
		p := plan[s.Paid]
		if clock.Today().Before(s.DueDate.AddDate(0, 0, p.days)) {
			continue
		}
		var at *branch
		for _, b := range d.branches {
			if b.ID == s.BranchID {
				at = b
			}
		}
		if at == nil {
			continue
		}
		amount := s.Owed
		if s.Paid < len(plan)-1 || p.open {
			amount = decimal.Min(s.Owed, s.Total.Mul(decimal.NewFromFloat(p.part)).Div(rp(10_000)).Ceil().Mul(rp(10_000)))
		}
		in := entity.ReceivablePaymentInput{ClientID: fmt.Sprintf("demo-bon-%s-%d", s.ID, s.Paid), CustomerID: s.CustomerID, BranchID: s.BranchID,
			Method: entity.StorePayCash, CashAccountID: at.till, Amount: amount,
			Allocations: []entity.ReceivableAllocation{{StoreSaleID: s.ID, Amount: amount}}}
		if x := d.rng.Float64(); x > 0.85 {
			in.Method, in.CashAccountID = entity.StorePayQRIS, d.bank
		} else if x > 0.5 {
			in.Method, in.CashAccountID, in.Reference = entity.StorePayTransfer, d.bank, fmt.Sprintf("TRF%08d", d.rng.IntN(100_000_000))
		}
		if _, err := d.ctn.ReceivableUsecase.Pay(d.ctx, at.keeper, in); err != nil {
			if err := d.soft("payment of "+s.Number, err); err != nil {
				return err
			}
			continue
		}
		d.count.payments++
		d.wait(4*time.Minute, 15*time.Minute)
	}
	return nil
}
