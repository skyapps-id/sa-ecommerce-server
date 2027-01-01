package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// What shoppers and the shop floor do.

// orderTimes is when today's orders come in: about a dozen, more at weekends
// and after payday, most of them at lunch and in the evening.
func (d *demo) orderTimes(day time.Time) []time.Time {
	n := 9 + d.rng.IntN(6)
	if w := day.Weekday(); w == time.Saturday || w == time.Sunday {
		n += 3
	}
	if day.Day() >= 25 || day.Day() <= 4 {
		n += 2
	}
	hours := []int{6, 7, 8, 9, 10, 11, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 19, 20, 20, 20, 20, 21, 21, 22}
	out := make([]time.Time, n)
	for i := range out {
		h := hours[d.rng.IntN(len(hours))]
		out[i] = day.Add(time.Duration(h)*time.Hour + time.Duration(d.rng.IntN(3600))*time.Second)
	}
	return out
}

type shopper struct {
	ID, Name, Email, Phone string
	// AddressID is their main address.
	AddressID string
}

// order is one shopper's visit: cart, checkout and payment.
func (d *demo) order(key string) error {
	var done int64
	if err := d.db.WithContext(d.ctx).Raw("SELECT count(*) FROM checkouts WHERE idempotency_key = ?", key).Scan(&done).Error; err != nil {
		return err
	}
	if done > 0 {
		return nil // placed before the last run was cut off
	}
	who, addr, err := d.shopper()
	if err != nil || addr == nil {
		return err
	}
	owner := usecase.CartOwner{CustomerID: who.ID}
	if owner, err = d.fillCart(owner); err != nil || owner == (usecase.CartOwner{}) {
		return err
	}

	dest := &usecase.Destination{Address: addr}
	if who.ID != "" {
		dest = &usecase.Destination{AddressID: addr.ID}
	}
	quote, err := d.ctn.OrderUsecase.Quote(d.ctx, owner, dest, nil, nil)
	if err != nil {
		return d.soft("order", err)
	}
	choices := make([]usecase.ShipmentChoice, 0, len(quote.Groups))
	for i := range quote.Groups {
		g := &quote.Groups[i]
		r := d.pickRate(g.Options)
		if r == nil {
			d.count.skipped++
			return nil
		}
		choices = append(choices, usecase.ShipmentChoice{BranchID: g.Branch.ID, CourierCode: r.CourierCode, ServiceCode: r.ServiceCode})
	}
	if quote, err = d.ctn.OrderUsecase.Quote(d.ctx, owner, dest, nil, choices); err != nil {
		return d.soft("order", err)
	}
	_, _, total := quote.Price(-1, nil)
	method := "SANDBOX_QRIS"
	switch {
	case quote.CODFor(-1, nil) && d.chance(0.25):
		method = entity.PaymentCOD
	case total.GreaterThan(decimal.NewFromInt(2_000_000)) || d.chance(0.42):
		method = "SANDBOX_VA_BCA"
	}
	placed, err := d.ctn.OrderUsecase.Place(d.ctx, usecase.CheckoutInput{Owner: owner, ContactName: who.Name, Email: who.Email,
		Phone: who.Phone, Destination: dest, Shipments: choices, ExpectedTotal: total, IdempotencyKey: key, Locale: "id", PaymentMethod: method})
	if err != nil {
		return d.soft("order", err)
	}
	d.count.orders += len(placed.Orders)
	if method == entity.PaymentCOD {
		return nil
	}

	access := usecase.OrderAccess{CustomerID: who.ID, Token: placed.AccessToken}
	no := placed.Order.OrderNo
	switch x := d.rng.Float64(); {
	case x < 0.06:
		return nil // forgotten: the order expires by itself
	case x < 0.09:
		d.wait(5*time.Minute, 30*time.Minute)
		_, err := d.ctn.OrderUsecase.Cancel(d.ctx, no, access, usecase.CancelInput{Reason: "Berubah pikiran"})
		return d.soft("cancel "+no, err)
	}
	d.wait(time.Minute, 12*time.Minute)
	if err := d.pay(placed.Order); err != nil {
		return d.soft("payment "+no, err)
	}
	if !d.chance(0.015) {
		return nil
	}
	d.wait(10*time.Minute, 40*time.Minute)
	reasons := []string{"Salah pilih varian", "Ingin ganti alamat kirim", "Menemukan harga lebih murah"}
	_, err = d.ctn.OrderUsecase.Cancel(d.ctx, no, access, usecase.CancelInput{Reason: reasons[d.rng.IntN(len(reasons))],
		RefundAccount: &usecase.RefundAccountInput{BankCode: "014", AccountNumber: fmt.Sprintf("%010d", 1_000_000_000+d.rng.IntN(900_000_000)),
			AccountHolder: who.Name}})
	return d.soft("cancel "+no, err)
}

func (d *demo) pay(o *entity.Order) error {
	p := o.Payment
	if p == nil {
		return fmt.Errorf("order %s has no payment", o.OrderNo)
	}
	b := paymentsandbox.Body{InvoiceNo: p.InvoiceNo, Status: payment.StatusPaid, Amount: p.Amount.String()}
	if p.Method != nil {
		b.Method = *p.Method
	}
	if p.ProviderRef != nil {
		b.ProviderRef = *p.ProviderRef
	}
	n, err := d.ctn.PaymentSandbox.Notify(b)
	if err != nil {
		return err
	}
	return d.ctn.OrderUsecase.HandlePaymentNotification(d.ctx, d.ctn.PaymentSandbox.Name(), n)
}

// shopper is a returning customer, a new one or a guest. Only made-up
// customers (@mail.test) shop: nobody's own test account is touched.
func (d *demo) shopper() (shopper, *entity.Address, error) {
	var rows []shopper
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT c.id, c.name, c.email, c.phone, a.id AS address_id
FROM customers c JOIN customer_addresses a ON a.customer_id = c.id AND a.is_default
WHERE c.email LIKE '%@mail.test' AND c.phone <> '' AND a.latitude IS NOT NULL AND a.region_code IS NOT NULL
ORDER BY c.id`).Scan(&rows).Error; err != nil {
		return shopper{}, nil, err
	}
	if len(rows) == 0 {
		return shopper{}, nil, fmt.Errorf("no sample customer with a pinned address to start from")
	}
	r := rows[d.rng.IntN(len(rows))]
	addr, err := d.ctn.AccountUsecase.FindAddress(d.ctx, r.ID, r.AddressID)
	if err != nil {
		return shopper{}, nil, err
	}
	x := d.rng.Float64()
	if x >= 0.30 {
		return r, addr, nil
	}

	// Someone new, living near a customer the store already has.
	who := d.newName()
	streets := []string{"Jl. Melati", "Jl. Kenanga", "Jl. Anggrek", "Jl. Merdeka", "Jl. Cendana", "Jl. Mawar", "Jl. Flamboyan", "Jl. Pahlawan"}
	lat, lng := jitter(*addr.Latitude, d.rng.Float64()), jitter(*addr.Longitude, d.rng.Float64())
	home := entity.Address{Label: "Rumah", RecipientName: who.Name, Phone: who.Phone,
		AddressLine: fmt.Sprintf("%s No. %d", streets[d.rng.IntN(len(streets))], 1+d.rng.IntN(120)),
		District:    addr.District, City: addr.City, Province: addr.Province, Village: addr.Village,
		RegionCode: addr.RegionCode, PostalCode: addr.PostalCode, Latitude: &lat, Longitude: &lng, IsDefault: true}
	if x < 0.15 {
		return who, &home, nil // a guest
	}
	// Registering is limited per address on the network; each has their own.
	from := entity.Client{IP: fmt.Sprintf("10.%d.%d.%d", d.rng.IntN(256), d.rng.IntN(256), 1+d.rng.IntN(254)), UserAgent: "demo", Locale: "id"}
	c, session, err := d.ctn.AuthUsecase.CustomerRegister(d.ctx, entity.Customer{Email: who.Email, Name: who.Name, Phone: &who.Phone}, utils.NewID(), from)
	if err != nil {
		return shopper{}, nil, d.soft("new customer", err)
	}
	if err := d.ctn.AuthUsecase.Logout(d.ctx, session.Token); err != nil {
		return shopper{}, nil, err
	}
	who.ID = c.ID
	saved, err := d.ctn.AccountUsecase.CreateAddress(d.ctx, c.ID, home)
	if err != nil {
		return shopper{}, nil, d.soft("new address", err)
	}
	d.count.customers++
	return who, saved, nil
}

// jitter moves a coordinate by at most about 200 m.
func jitter(v, r float64) float64 { return math.Round((v+(r-0.5)*0.004)*1e6) / 1e6 }

func (d *demo) newName() shopper {
	first := []string{"Aditya", "Ayu", "Bagas", "Bella", "Cahya", "Citra", "Danang", "Diah", "Eko", "Elisa", "Farhan", "Fitri", "Galih", "Gita",
		"Hana", "Ilham", "Indah", "Joko", "Kartika", "Laras", "Lukman", "Mega", "Nabila", "Naufal", "Olivia", "Puspita", "Rahma", "Reza", "Sari",
		"Satria", "Tania", "Taufik", "Vina", "Wahyu", "Yuni", "Zahra", "Zaki"}
	last := []string{"Anggraini", "Firmansyah", "Gunawan", "Halim", "Hartono", "Hidayat", "Kurniawan", "Kusuma", "Lestari", "Mahendra", "Nugroho",
		"Nurhaliza", "Permana", "Prakoso", "Puspitasari", "Rahayu", "Ramadhan", "Santoso", "Saputra", "Setiawan", "Siregar", "Suryani", "Utami", "Wibowo"}
	f, l := first[d.rng.IntN(len(first))], last[d.rng.IntN(len(last))]
	return shopper{Name: f + " " + l, Email: fmt.Sprintf("%s.%s%d@mail.test", strings.ToLower(f), strings.ToLower(l), 10+d.rng.IntN(9990)),
		Phone: fmt.Sprintf("08120000%04d", d.rng.IntN(10000))}
}

// fillCart buys one to three things; what sold before sells again, and dear
// things sell less. The zero owner means nothing could be bought.
func (d *demo) fillCart(owner usecase.CartOwner) (usecase.CartOwner, error) {
	var goods []struct {
		ID     string
		Price  float64
		Sold   float64
		Online float64
	}
	if err := d.db.WithContext(d.ctx).Raw(`
SELECT v.id, v.price, COALESCE(s.sold, 0) AS sold, b.online
FROM product_variants v
JOIN products p ON p.id = v.product_id AND p.status = 'active'
JOIN (SELECT sb.variant_id, max(sb.qty_available) AS online FROM stock_balances sb
      JOIN warehouses w ON w.id = sb.warehouse_id AND w.is_online AND w.is_active GROUP BY 1) b ON b.variant_id = v.id
LEFT JOIN (SELECT i.variant_id, sum(i.quantity) AS sold FROM order_items i JOIN orders o ON o.id = i.order_id
           WHERE o.created_at > ? AND o.paid_at IS NOT NULL GROUP BY 1) s ON s.variant_id = v.id
WHERE v.is_active AND b.online >= 2 ORDER BY v.id`, d.at.AddDate(0, 0, -60)).Scan(&goods).Error; err != nil {
		return usecase.CartOwner{}, err
	}
	if len(goods) == 0 {
		d.count.skipped++
		return usecase.CartOwner{}, nil
	}
	weight := func(i int) float64 {
		return (1 + min(goods[i].Sold, 20)) * math.Min(1, math.Pow(250_000/math.Max(goods[i].Price, 1), 1.2))
	}
	sum := 0.0
	for i := range goods {
		sum += weight(i)
	}
	lines := 1
	if d.chance(0.42) {
		lines++
	}
	if d.chance(0.15) {
		lines++
	}
	got := false
	for range lines {
		x, pick := d.rng.Float64()*sum, 0
		for x -= weight(0); x > 0 && pick < len(goods)-1; x -= weight(pick) {
			pick++
		}
		qty := 1
		if goods[pick].Price < 150_000 && d.chance(0.25) {
			qty = 2
		}
		view, err := d.ctn.CartUsecase.AddItem(d.ctx, owner, goods[pick].ID, qty)
		if err != nil {
			if err := d.soft("cart", err); err != nil {
				return usecase.CartOwner{}, err
			}
			continue
		}
		if view.Token != "" {
			owner.Token = view.Token
		}
		got = true
	}
	if !got {
		return usecase.CartOwner{}, nil
	}
	return owner, nil
}

// pickRate prefers the store's own courier where it comes, then what is cheap.
func (d *demo) pickRate(options []entity.ShippingRate) *entity.ShippingRate {
	sum := 0.0
	weight := func(r *entity.ShippingRate) float64 {
		switch r.CourierCode {
		case entity.CourierStore:
			return 4
		case entity.CourierPickup:
			return 0.8
		}
		price, _ := r.Price.Float64()
		return 20_000 / math.Max(price, 8_000)
	}
	for i := range options {
		sum += weight(&options[i])
	}
	x := d.rng.Float64() * sum
	for i := range options {
		if x -= weight(&options[i]); x <= 0 {
			return &options[i]
		}
	}
	return nil
}

// --- The shop floor ---------------------------------------------------------------

type parcel struct {
	OrderNo, BranchID, CourierCode, CourierService, TrackingNo string
	ShippedAt                                                  *time.Time
	DeliveredAt                                                *time.Time
	CustomerID                                                 *string
	// Far: it leaves the branch's province.
	Far bool
}

// parcels are the orders in any of the statuses, oldest first.
func (d *demo) parcels(where string, args ...any) ([]parcel, error) {
	var out []parcel
	err := d.db.WithContext(d.ctx).Raw(`
SELECT o.order_no, o.branch_id, o.courier_code, o.courier_service, o.shipped_at, o.delivered_at, o.customer_id,
       COALESCE((SELECT s.tracking_no FROM shipments s WHERE s.order_id = o.id LIMIT 1), '') AS tracking_no,
       COALESCE(left(o.shipping_address->>'region_code', 2) <> left(bs.origin->>'region_code', 2), false) AS far
FROM orders o LEFT JOIN branch_shipping bs ON bs.branch_id = o.branch_id
WHERE `+where+" ORDER BY o.created_at, o.id", args...).Scan(&out).Error
	return out, err
}

// settleOld does what the server's worker would have done by now.
func (d *demo) settleOld() error {
	if _, err := d.ctn.OrderUsecase.ExpireDue(d.ctx); err != nil {
		return err
	}
	_, err := d.ctn.OrderUsecase.CompleteDue(d.ctx)
	return err
}

func (d *demo) pack(p float64) error {
	rows, err := d.parcels("o.status IN ('PAID', 'CONFIRMED')")
	if err != nil {
		return err
	}
	for _, o := range rows {
		if !d.chance(p) {
			continue
		}
		_, err := d.ctn.OrderUsecase.Process(d.ctx, o.OrderNo, d.keeper(o.BranchID))
		if err := d.soft("packing "+o.OrderNo, err); err != nil {
			return err
		}
		d.wait(20*time.Second, 90*time.Second)
	}
	return nil
}

// ship hands packed parcels to the couriers; the store's own go by trips.
func (d *demo) ship() error {
	rows, err := d.parcels("o.status = 'PROCESSING' AND o.courier_code NOT IN (?, ?)", entity.CourierStore, entity.CourierPickup)
	if err != nil {
		return err
	}
	for _, o := range rows {
		_, err := d.ctn.OrderUsecase.Ship(d.ctx, o.OrderNo, d.keeper(o.BranchID),
			usecase.ShipInput{TrackingNo: fmt.Sprintf("SBX%012X", d.rng.Int64N(1<<48))})
		if err := d.soft("shipping "+o.OrderNo, err); err != nil {
			return err
		}
		d.wait(20*time.Second, 60*time.Second)
	}
	return nil
}

// couriersArrive delivers the parcels that have been on the way long enough.
func (d *demo) couriersArrive() error {
	rows, err := d.parcels("o.status = 'SHIPPED' AND o.courier_code <> ?", entity.CourierStore)
	if err != nil {
		return err
	}
	for _, o := range rows {
		days := map[string]int{"INST": 0, "SDS": 0, "YES": 1}
		need, quick := days[o.CourierService]
		if !quick {
			need = 1 + d.rng.IntN(2)
		}
		if o.Far {
			need++
		}
		if o.ShippedAt == nil || clock.BusinessDate(*o.ShippedAt).AddDate(0, 0, need).After(clock.Today()) {
			continue
		}
		d.count.delivered++
		if o.TrackingNo == "" {
			_, err = d.ctn.OrderUsecase.Deliver(d.ctx, o.OrderNo, d.keeper(o.BranchID))
		} else {
			n, nerr := d.ctn.ShippingSandbox.Notify(shippingsandbox.Body{CourierCode: o.CourierCode, TrackingNo: o.TrackingNo,
				Status: shipping.StatusDelivered, At: d.at})
			if nerr != nil {
				return nerr
			}
			err = d.ctn.OrderUsecase.HandleShippingNotification(d.ctx, d.ctn.ShippingSandbox.Name(), n)
		}
		if err := d.soft("delivery "+o.OrderNo, err); err != nil {
			return err
		}
		d.wait(time.Minute, 5*time.Minute)
	}
	return nil
}

func (d *demo) pickups() error {
	rows, err := d.parcels("o.status = 'PROCESSING' AND o.courier_code = ?", entity.CourierPickup)
	if err != nil {
		return err
	}
	for _, o := range rows {
		if !d.chance(0.8) {
			continue // comes another day
		}
		_, err := d.ctn.OrderUsecase.Deliver(d.ctx, o.OrderNo, d.keeper(o.BranchID))
		if err := d.soft("pick-up "+o.OrderNo, err); err != nil {
			return err
		}
		d.count.delivered++
		d.wait(time.Minute, 6*time.Minute)
	}
	return nil
}

// received is shoppers confirming; the rest completes by itself after three days.
func (d *demo) received() error {
	rows, err := d.parcels("o.status = 'DELIVERED' AND o.customer_id IS NOT NULL AND o.delivered_at < ?", d.at.Add(-8*time.Hour))
	if err != nil {
		return err
	}
	for _, o := range rows {
		if !d.chance(0.4) {
			continue
		}
		_, err := d.ctn.OrderUsecase.Complete(d.ctx, o.OrderNo, usecase.OrderAccess{CustomerID: *o.CustomerID})
		if err := d.soft("receipt "+o.OrderNo, err); err != nil {
			return err
		}
		d.wait(10*time.Second, 2*time.Minute)
	}
	return nil
}

// trips sends each branch's driver out with what is packed, and banks the cash
// they collect in the branch's till.
func (d *demo) trips() error {
	morning := d.at
	for _, b := range d.branches {
		if len(b.drivers) == 0 {
			continue
		}
		// Branches drive at the same time, but the clock cannot go back.
		if d.at.Before(morning) {
			d.at = morning
		}
		rows, err := d.parcels(`o.branch_id = ? AND o.courier_code = ? AND o.status IN ('PROCESSING', 'SHIPPED') AND NOT EXISTS (
	SELECT 1 FROM delivery_stops s JOIN delivery_trips t ON t.id = s.trip_id
	WHERE s.order_id = o.id AND t.status IN ('assigned', 'on_road'))`, b.ID, entity.CourierStore)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}
		in := entity.TripInput{DriverID: b.drivers[d.rng.IntN(len(b.drivers))]}
		for _, o := range rows[:min(len(rows), 12)] {
			in.OrderNos = append(in.OrderNos, o.OrderNo)
		}
		if err := d.soft("trip of "+b.Name, d.trip(b, in)); err != nil {
			return err
		}
	}
	return nil
}

func (d *demo) trip(b *branch, in entity.TripInput) error {
	t, err := d.ctn.DeliveryUsecase.SaveTrip(d.ctx, b.keeper, "", in)
	if err != nil {
		return err
	}
	who := usecase.TripActor{ID: in.DriverID}
	d.wait(5*time.Minute, 10*time.Minute)
	if t, err = d.ctn.DeliveryUsecase.Start(d.ctx, who, t.ID); err != nil {
		return err
	}
	for _, s := range t.Stops {
		d.wait(4*time.Minute, 9*time.Minute)
		if _, err := d.ctn.DeliveryUsecase.Head(d.ctx, who, t.ID, s.ID); err != nil {
			return err
		}
		d.wait(3*time.Minute, 6*time.Minute)
		if d.chance(0.03) {
			if _, err := d.ctn.DeliveryUsecase.Fail(d.ctx, who, t.ID, s.ID, "not_home", ""); err != nil {
				return err
			}
			continue // goes along again tomorrow
		}
		receiver, cash := "Penghuni rumah", false
		if s.Order != nil {
			cash = s.Order.Owes()
			if a := s.Order.Address; a != nil {
				receiver = a.RecipientName
			}
		}
		if _, err := d.ctn.DeliveryUsecase.Arrive(d.ctx, who, t.ID, s.ID, usecase.ArriveInput{ReceiverName: receiver, Cash: cash}); err != nil {
			return err
		}
		d.count.delivered++
	}
	if t, err = d.ctn.DeliveryUsecase.Finish(d.ctx, who, t.ID); err != nil {
		return err
	}
	if !t.Cash.Held.IsPositive() {
		return nil
	}
	d.wait(10*time.Minute, 20*time.Minute)
	_, err = d.ctn.DeliveryUsecase.Deposit(d.ctx, b.keeper, t.ID, entity.TripDeposit{ClientID: "demo-trip-" + t.ID,
		CashAccountID: b.till, Amount: t.Cash.Held})
	return err
}
