package container_test

import (
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// road is a shop with its own courier and two drivers.
type road struct {
	*shop
	village, postal string
	budi, amrul     string
}

func openRoad(t *testing.T) *road {
	s := openShop(t)
	r := &road{shop: s, budi: utils.NewID(), amrul: utils.NewID()}
	if err := s.db.Raw("SELECT code, postal_code FROM regions WHERE level = 4 AND postal_code IS NOT NULL ORDER BY code LIMIT 1").
		Row().Scan(&r.village, &r.postal); err != nil {
		t.Fatal(err)
	}
	r.settings(true)
	for id, name := range map[string]string{r.budi: "Budi", r.amrul: "Amrul"} {
		s.exec("INSERT INTO admins (id, email, name, password_hash) VALUES (?, ?, ?, 'x')", id, strings.ToLower(name)+"@toko.test", name)
		s.exec("INSERT INTO admin_roles (admin_id, role_id) SELECT ?, id FROM roles WHERE code = 'courier'", id)
		s.exec("INSERT INTO admin_branches (admin_id) VALUES (?)", id)
		if _, err := s.c.DeliveryUsecase.AddDriver(ctx, entity.Driver{ID: id, Phone: "0812-3456-7890", Vehicle: "motorcycle", PlateNo: "b 12 cd"}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *road) settings(guests bool) {
	r.exec(`INSERT INTO branch_shipping (branch_id, store_courier) VALUES (?, ?::jsonb)
		ON CONFLICT (branch_id) DO UPDATE SET store_courier = excluded.store_courier`, r.hq,
		fmt.Sprintf(`{"enabled":true,"name":"Kurir Toko","zones":[{"region_code":%q,"name":"Sini","price":"5000","etd":"Hari ini"}],
			"cod":{"enabled":true,"max_total":"100000","guest_allowed":%t}}`, r.village, guests))
}

// buy orders one of the first variant: 10.000 + 5.000.
func (r *road) buy(method string) (*usecase.PlacedOrder, error) {
	v, err := r.c.CartUsecase.AddItem(ctx, usecase.CartOwner{}, r.variants[0], 1)
	if err != nil {
		return nil, err
	}
	return r.c.OrderUsecase.Place(ctx, usecase.CheckoutInput{Owner: usecase.CartOwner{Token: v.Token}, ContactName: "Siti", Email: "siti@mail.id",
		Phone: "081234567890", Shipments: r.ships(entity.CourierStore, r.village), ExpectedTotal: decimal.NewFromInt(15000),
		Destination: &usecase.Destination{Address: &entity.Address{RecipientName: "Siti", Phone: "081234567890", AddressLine: "Jl. A 1",
			RegionCode: r.village, PostalCode: r.postal, Latitude: new(-6.9), Longitude: new(107.6)}},
		IdempotencyKey: utils.NewID(), PaymentMethod: method})
}

// packed places a COD order and packs it.
func (r *road) packed() *usecase.PlacedOrder {
	r.t.Helper()
	p, err := r.buy(entity.PaymentCOD)
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.c.OrderUsecase.Process(ctx, p.Order.OrderNo, r.admin); err != nil {
		r.t.Fatal(err)
	}
	return p
}

func (r *road) trip(driver string, orders ...*usecase.PlacedOrder) *entity.DeliveryTrip {
	r.t.Helper()
	nos := []string{}
	for _, o := range orders {
		nos = append(nos, o.Order.OrderNo)
	}
	t, err := r.c.DeliveryUsecase.SaveTrip(ctx, r.admin, "", entity.TripInput{DriverID: driver, OrderNos: nos})
	if err != nil {
		r.t.Fatal(err)
	}
	return t
}

func (r *road) state(no string) *entity.Order {
	r.t.Helper()
	o, err := r.c.OrderUsecase.AdminGet(ctx, no)
	if err != nil {
		r.t.Fatal(err)
	}
	return o
}

func TestStoreDeliveryEndToEnd(t *testing.T) {
	r := openRoad(t)
	uc, orders := r.c.DeliveryUsecase, r.c.OrderUsecase
	if _, err := r.c.LedgerUsecase.SetStart(ctx, new(clock.Today())); err != nil {
		t.Fatal(err)
	}
	must := func(tr *entity.DeliveryTrip, err error) *entity.DeliveryTrip {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	refused := func(what string, err error, code string) {
		t.Helper()
		if bizCode(err) != code {
			t.Fatalf("%s: %v, want %s", what, err, code)
		}
	}

	r.settings(false)
	_, err := r.buy(entity.PaymentCOD)
	refused("guest", err, apperror.CODUnavailable)
	r.settings(true)

	a, b, c := r.packed(), r.packed(), r.packed()
	if o := r.state(a.Order.OrderNo); !o.COD || o.PaidAt != nil || o.Invoice != nil || !o.Owes() || !o.Deliverable() {
		t.Fatalf("packed = %+v", o)
	}
	ready, _, err := uc.ReadyOrders(ctx, "")
	if err != nil || len(ready) != 3 {
		t.Fatalf("ready = %d, %v", len(ready), err)
	}

	// Several orders on one trip, visited in the order given.
	trip := r.trip(r.budi, b, a, c)
	if len(trip.Stops) != 3 || trip.Stops[0].Order.OrderNo != b.Order.OrderNo || !strings.HasPrefix(trip.Number, "JLN") {
		t.Fatalf("trip = %+v", trip)
	}
	_, err = uc.SaveTrip(ctx, r.admin, "", entity.TripInput{DriverID: r.amrul, OrderNos: []string{a.Order.OrderNo}})
	refused("on two trips", err, apperror.OrderInTrip)
	budi, amrul := usecase.TripActor{ID: r.budi}, usecase.TripActor{ID: r.amrul}
	_, err = uc.Start(ctx, amrul, trip.ID)
	refused("another's trip", err, apperror.TripNotFound)

	pos := entity.DriverPosition{Latitude: -6.9, Longitude: 107.6, Accuracy: 8}
	work := func(driver string, remaining, collect, held, delivered, failed int64) {
		t.Helper()
		s, err := uc.DriverSummary(ctx, driver)
		if err != nil || len(s.Days) != 7 {
			t.Fatalf("summary = %+v, %v", s, err)
		}
		today := s.Days[6]
		if !today.Date.Equal(clock.Today()) || int64(s.Remaining) != remaining || !s.ToCollect.Equal(decimal.NewFromInt(collect)) ||
			!s.CashHeld.Equal(decimal.NewFromInt(held)) || int64(today.Delivered) != delivered || int64(today.Failed) != failed {
			t.Fatalf("summary = %+v", s)
		}
	}
	work(r.budi, 3, 45000, 0, 0, 0)
	work(r.amrul, 0, 0, 0, 0, 0)
	_, err = uc.Pin(ctx, amrul, trip.ID, trip.Stops[0].ID, entity.Point{Latitude: -6.91, Longitude: 107.61})
	refused("another's pin", err, apperror.TripNotFound)
	_, err = uc.Pin(ctx, budi, trip.ID, trip.Stops[0].ID, entity.Point{Latitude: 48, Longitude: 2})
	refused("abroad", err, apperror.ValidationFailed)
	if at := must(uc.Pin(ctx, budi, trip.ID, trip.Stops[0].ID, entity.Point{Latitude: -6.91, Longitude: 107.61})).Stops[0].Order.Address; *at.Latitude != -6.91 ||
		*at.Longitude != 107.61 || at.AddressLine != "Jl. A 1" {
		t.Fatalf("pinned = %+v", at)
	}
	refused("position before start", uc.SetPosition(ctx, r.budi, trip.ID, pos), apperror.TripInvalidState)
	must(uc.Start(ctx, budi, trip.ID))
	if o := r.state(a.Order.OrderNo); o.Status != entity.OrderShipped {
		t.Fatalf("started: %s", o.Status)
	}
	if err := uc.SetPosition(ctx, r.budi, trip.ID, pos); err != nil {
		t.Fatal(err)
	}

	// Both shoppers see the driver; the waiting one also how many come first.
	stopB, stopA, stopC := trip.Stops[0].ID, trip.Stops[1].ID, trip.Stops[2].ID
	must(uc.Head(ctx, budi, trip.ID, stopB))
	see := func(p *usecase.PlacedOrder) (*entity.OrderDelivery, *entity.DriverPosition) {
		t.Helper()
		d, err := uc.DriverOf(ctx, p.Order.OrderNo, usecase.OrderAccess{Token: p.AccessToken})
		if err != nil {
			t.Fatal(err)
		}
		return d.Delivery, d.Position
	}
	if d, at := see(b); d == nil || d.Driver.Name != "Budi" || at == nil || at.Latitude != pos.Latitude {
		t.Fatalf("b sees %+v at %+v", d, at)
	}
	if d, at := see(a); d == nil || at == nil { // waiting
		t.Fatalf("a sees %+v at %+v", d, at)
	}
	if d, err := uc.DriverOf(ctx, a.Order.OrderNo, usecase.OrderAccess{Token: a.AccessToken}); err != nil || len(d.Stops) != 3 || !d.Stops[0].Done && d.Stops[0].Mine || !d.Stops[1].Mine {
		t.Fatalf("a waits for %+v, %v", d, err)
	}
	_, err = uc.DriverOf(ctx, b.Order.OrderNo, usecase.OrderAccess{Token: "x"})
	refused("a stranger", err, apperror.OrderNotFound)

	// Cash.
	_, err = uc.Arrive(ctx, budi, trip.ID, stopB, usecase.ArriveInput{ReceiverName: "Siti"})
	refused("not paid", err, apperror.CODUnpaid)
	for range 2 { // sent twice, booked once
		must(uc.Arrive(ctx, budi, trip.ID, stopB, usecase.ArriveInput{ReceiverName: "Siti", Cash: true}))
	}
	if o := r.state(b.Order.OrderNo); o.Status != entity.OrderDelivered || o.PaidAt == nil || o.Invoice == nil || o.Owes() {
		t.Fatalf("cash = %+v", o)
	}

	// QRIS: paid on the shopper's phone, then no cash may be taken.
	must(uc.Head(ctx, budi, trip.ID, stopA))
	p, err := uc.QRIS(ctx, budi, trip.ID, stopA)
	if err != nil || p.Code == "" || !strings.HasSuffix(p.SimulatorURL, "/v1/sandbox/payments?code="+url.QueryEscape(p.Code)) {
		t.Fatalf("qris = %+v, %v", p, err)
	}
	if again, err := uc.QRIS(ctx, budi, trip.ID, stopA); err != nil || again.InvoiceNo != p.InvoiceNo || again.SimulatorURL != p.SimulatorURL {
		t.Fatalf("again = %+v, %v", again, err)
	}
	// A failed attempt: asking again gives a new code.
	n, err := r.c.PaymentSandbox.Notify(sandbox.Body{InvoiceNo: p.InvoiceNo, Status: "failed", Amount: p.Amount.String(), Method: "SANDBOX_QRIS"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orders.HandlePaymentNotification(ctx, "sandbox", n); err != nil {
		t.Fatal(err)
	}
	failed := p.InvoiceNo
	if p, err = uc.QRIS(ctx, budi, trip.ID, stopA); err != nil || p.InvoiceNo == failed || p.Code == "" {
		t.Fatalf("after a failure = %+v, %v", p, err)
	}
	n, err = r.c.PaymentSandbox.Notify(sandbox.Body{InvoiceNo: p.InvoiceNo, Status: "paid", Amount: p.Amount.String(), Method: "SANDBOX_QRIS"})
	if err != nil {
		t.Fatal(err)
	}
	if err := orders.HandlePaymentNotification(ctx, "sandbox", n); err != nil {
		t.Fatal(err)
	}
	if o := r.state(a.Order.OrderNo); o.Status != entity.OrderShipped || o.PaidAt == nil || o.Invoice == nil {
		t.Fatalf("qris paid = %+v", o)
	}
	_, err = uc.Arrive(ctx, budi, trip.ID, stopA, usecase.ArriveInput{ReceiverName: "Siti", Cash: true})
	refused("paid twice", err, apperror.CODPaid)
	must(uc.Arrive(ctx, budi, trip.ID, stopA, usecase.ArriveInput{ReceiverName: "Siti"}))

	// Nobody home: another driver tries again.
	_, err = uc.Finish(ctx, budi, trip.ID)
	refused("unfinished", err, apperror.TripInvalidState)
	must(uc.Fail(ctx, budi, trip.ID, stopC, "not_home", ""))
	_, err = orders.AdminCancel(ctx, c.Order.OrderNo, r.admin, usecase.AdminCancelInput{Reason: "x"})
	if err == nil {
		t.Fatal("cancelled while the driver has it")
	}
	trip = must(uc.Finish(ctx, budi, trip.ID))
	if trip.Status != entity.TripDone || !trip.Cash.Held.Equal(decimal.NewFromInt(15000)) || trip.DeliveredCount != 2 || trip.FailedCount != 1 {
		t.Fatalf("done = %+v", trip)
	}
	work(r.budi, 0, 0, 15000, 2, 1)
	second := r.trip(r.amrul, c)
	must(uc.Start(ctx, amrul, second.ID))
	must(uc.Fail(ctx, amrul, second.ID, second.Stops[0].ID, "refused", "Salah pesan"))
	must(uc.Finish(ctx, amrul, second.ID))
	var before, after int
	r.get(&before, "SELECT sum(qty_on_hand)::int FROM stock_balances WHERE variant_id = ?", r.variants[0])
	o, err := orders.AdminCancel(ctx, c.Order.OrderNo, r.admin, usecase.AdminCancelInput{Reason: "Ditolak", Restock: true})
	if err != nil || o.Status != entity.OrderCancelled || o.NeedsRefund {
		t.Fatalf("brought back: %+v, %v", o, err)
	}
	if r.get(&after, "SELECT sum(qty_on_hand)::int FROM stock_balances WHERE variant_id = ?", r.variants[0]); after != before+1 {
		t.Fatalf("stock %d, then %d", before, after)
	}

	// Handing over 14.000 of 15.000.
	var kas string
	r.get(&kas, "SELECT id FROM cash_accounts WHERE type = 'cash' ORDER BY code LIMIT 1")
	in := entity.TripDeposit{ClientID: utils.NewID(), CashAccountID: kas, Amount: decimal.NewFromInt(14000), Note: "Kurang seribu"}
	for range 2 {
		if trip = must(uc.Deposit(ctx, r.admin, trip.ID, in)); !trip.Cash.Held.IsZero() || !trip.Cash.Collected.Equal(decimal.NewFromInt(15000)) {
			t.Fatalf("deposited = %+v", trip.Cash)
		}
	}
	work(r.budi, 0, 0, 0, 2, 1)
	work(r.amrul, 0, 0, 0, 0, 1)
	in.ClientID = utils.NewID()
	_, err = uc.Deposit(ctx, r.admin, trip.ID, in)
	refused("nothing left", err, apperror.TripInvalidState)
	var balance decimal.Decimal
	if r.get(&balance, "SELECT balance FROM cash_accounts WHERE id = ?", kas); !balance.Equal(decimal.NewFromInt(14000)) {
		t.Fatalf("balance = %s", balance)
	}

	// The books agree.
	for more := true; more; {
		if _, more, err = r.c.LedgerUsecase.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	tb, err := r.c.LedgerUsecase.TrialBalance(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range tb.Rows {
		want, ok := map[string]int64{"Kas Toko": 14000, "Selisih Kas": 1000, "Piutang Payment Gateway": 15000}[row.Name]
		if ok && !row.Closing.Equal(decimal.NewFromInt(want)) {
			t.Fatalf("%s = %s, want %d", row.Name, row.Closing, want)
		}
	}
	if !tb.Debit.Equal(tb.Credit) || len(tb.Rows) < 6 {
		t.Fatalf("trial balance = %+v", tb)
	}
	var waiting int
	if r.get(&waiting, "SELECT count(*) FROM ledger_queue"); waiting != 0 {
		t.Fatalf("%d documents wait", waiting)
	}
}

// The order page puts an order on a trip that has not started.
func TestAddOrderToTrip(t *testing.T) {
	r := openRoad(t)
	uc := r.c.DeliveryUsecase
	a, b, c, d := r.packed(), r.packed(), r.packed(), r.packed()
	trip, other := r.trip(r.budi, a), r.trip(r.amrul, d)
	add := func(id string, o *usecase.PlacedOrder, code string) *entity.DeliveryTrip {
		t.Helper()
		got, err := uc.AddOrder(ctx, id, o.Order.OrderNo)
		if bizCode(err) != code {
			t.Fatalf("add: %v, want %q", err, code)
		}
		return got
	}

	// Many clicks and a cancelled neighbour at once: each order once, in no lost place.
	var wg sync.WaitGroup
	for range 4 {
		for _, o := range []*usecase.PlacedOrder{b, c} {
			wg.Go(func() {
				if _, err := uc.AddOrder(ctx, trip.ID, o.Order.OrderNo); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Go(func() {
		if _, err := r.c.OrderUsecase.AdminCancel(ctx, a.Order.OrderNo, r.admin, usecase.AdminCancelInput{Reason: "x"}); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	got := add(trip.ID, b, "")
	if len(got.Stops) != 2 || got.Stops[0].Seq == got.Stops[1].Seq || got.Driver.ID != r.budi {
		t.Fatalf("trip = %+v", got)
	}

	add(trip.ID, d, apperror.OrderInTrip)
	add(trip.ID, a, apperror.OrderNotDeliverable)
	add(utils.NewID(), b, apperror.TripNotFound)
	if _, err := uc.Start(ctx, usecase.TripActor{ID: r.amrul}, other.ID); err != nil {
		t.Fatal(err)
	}
	add(other.ID, r.packed(), apperror.TripInvalidState)
}

// Two drivers finish their trips while the office cancels, deposits and plans.
func TestTripsNeverDeadlock(t *testing.T) {
	r := openRoad(t)
	uc := r.c.DeliveryUsecase
	var kas string
	r.get(&kas, "SELECT id FROM cash_accounts WHERE type = 'cash' ORDER BY code LIMIT 1")
	var wg sync.WaitGroup
	for _, driver := range []string{r.budi, r.amrul} {
		for range 3 {
			list := []*usecase.PlacedOrder{r.packed(), r.packed(), r.packed()}
			trip := r.trip(driver, list...)
			me := usecase.TripActor{ID: driver}
			wg.Go(func() {
				if _, err := uc.Start(ctx, me, trip.ID); err != nil {
					t.Error(err)
					return
				}
				var doors sync.WaitGroup
				doors.Go(func() {
					if _, err := r.c.OrderUsecase.AdminCancel(ctx, list[0].Order.OrderNo, r.admin, usecase.AdminCancelInput{Reason: "x"}); err == nil {
						t.Error("cancelled an order on a trip")
					}
				})
				for _, s := range trip.Stops {
					for range 2 {
						doors.Go(func() {
							if _, err := uc.Arrive(ctx, me, trip.ID, s.ID, usecase.ArriveInput{ReceiverName: "Siti", Cash: true}); err != nil {
								t.Error(err)
							}
						})
					}
					doors.Go(func() { _ = uc.SetPosition(ctx, driver, trip.ID, entity.DriverPosition{Latitude: 1, Longitude: 1}) })
				}
				doors.Wait()
				for range 2 {
					doors.Go(func() {
						_, err := uc.Deposit(ctx, r.admin, trip.ID, entity.TripDeposit{ClientID: utils.NewID(), CashAccountID: kas, Amount: decimal.NewFromInt(45000)})
						if err != nil && bizCode(err) != apperror.TripInvalidState {
							t.Error(err)
						}
					})
				}
				doors.Wait()
			})
		}
	}
	wg.Wait()
	var balance decimal.Decimal
	if r.get(&balance, "SELECT balance FROM cash_accounts WHERE id = ?", kas); !balance.Equal(decimal.NewFromInt(6 * 45000)) {
		t.Fatalf("balance = %s", balance)
	}
	var deadlocks int
	if r.get(&deadlocks, "SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()"); deadlocks != 0 {
		t.Fatalf("%d deadlocks", deadlocks)
	}
}
