// Command demo keeps a demo store alive: it plays every day since its last run
// (orders, store sales and what is owed for them, payments, deliveries, purchases, costs, payouts) up to yesterday.
//
//	go run ./cmd/demo                      up to yesterday
//	go run ./cmd/demo -now                 up to this moment
//	go run ./cmd/demo -until 2027-01-31    up to and including that day
//
// Everything goes through the usecases under a simulated clock, so stock, cash
// and journals follow as if people had done it. It never reconciles a bank
// account and never closes a month or a year: those are left to whoever gives
// the demo. A day in a closed month is skipped.
//
// Where it got to is kept in store_settings ("demo_seed"), step by step, so
// running it again adds nothing twice and a run that was cut off goes on.
// It refuses a store with real payments or https.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
)

const (
	dateLayout  = "2006-01-02"
	settingsKey = "demo_seed"
	// lockKey keeps two runs apart.
	lockKey = 20270101
)

// wall is the real time; a try-out may move it ahead.
var wall = time.Now

func main() {
	until := flag.String("until", "", "last day to play, YYYY-MM-DD (default yesterday)")
	now := flag.Bool("now", false, "play today too, up to this moment")
	flag.Parse()
	if err := run(context.Background(), *until, *now); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

// demo is one run.
type demo struct {
	ctx context.Context
	db  *gorm.DB
	ctn *container.Container
	staff
	// at is the simulated moment; it only moves forward.
	at time.Time
	// end is where the play stops; nothing may happen after it.
	end time.Time
	// rng is the current step's own: a day always plays the same way.
	rng   *rand.Rand
	count tally
	// habits tells how a bon gets paid.
	habits func(saleID string) []instalment
}

type tally struct{ orders, store, customers, delivered, purchases, payments, skipped int }

func run(ctx context.Context, until string, now bool) error {
	cfg := config.Load()
	// Refused steps are part of the play and are counted instead.
	logger.Init(os.Stderr, "error")
	end, err := endOf(until, now)
	if err != nil {
		return err
	}
	db, err := driver.NewPostgresDB(cfg.DatabaseURL(), "error")
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	ctn, err := container.New(cfg, db)
	if err != nil {
		return err
	}
	if err := ctn.ProviderUsecase.Load(ctx); err != nil {
		return err
	}
	if err := sandboxOnly(cfg, ctn); err != nil {
		return err
	}

	lock, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	var free bool
	if err := lock.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", lockKey).Scan(&free); err != nil {
		return err
	}
	if !free {
		return fmt.Errorf("another run is busy")
	}

	d := &demo{ctx: ctx, db: db, ctn: ctn, habits: habit}
	if err := d.loadStaff(); err != nil {
		return err
	}
	from, err := d.reached()
	if err != nil {
		return err
	}
	if !from.Before(end) {
		fmt.Println("already up to", from.In(clock.Jakarta).Format("2006-01-02 15:04"), "- nothing to add")
		return nil
	}
	clock.Set(func() time.Time { return d.at })
	defer clock.Set(nil)
	d.at, d.end = from, end
	for day := midnight(from); day.Before(end); day = day.AddDate(0, 0, 1) {
		if err := d.day(day, from, end); err != nil {
			return fmt.Errorf("%s: %w (run again to go on from here)", d.at.In(clock.Jakarta).Format("2006-01-02 15:04"), err)
		}
	}
	return nil
}

// endOf is the moment the play stops, never in the future.
func endOf(until string, now bool) (time.Time, error) {
	real := wall()
	switch {
	case now && until != "":
		return time.Time{}, fmt.Errorf("use -now or -until, not both")
	case now:
		return real, nil
	case until == "":
		return midnight(real), nil
	}
	d, err := time.ParseInLocation(dateLayout, until, clock.Jakarta)
	if err != nil {
		return time.Time{}, fmt.Errorf("-until: want YYYY-MM-DD")
	}
	if end := d.AddDate(0, 0, 1); !end.After(real) {
		return end, nil
	}
	return time.Time{}, fmt.Errorf("-until: %s is not over yet; use -now for today", until)
}

// sandboxOnly refuses a store that could be real: made-up orders must never
// reach a payment gateway, a courier or its books.
func sandboxOnly(cfg *config.Config, ctn *container.Container) error {
	// The store's own bank accounts reach no gateway.
	methods := slices.DeleteFunc(ctn.OrderUsecase.PaymentOptions(context.Background()).Methods, func(m payment.Method) bool {
		return m.Kind == payment.KindTransfer
	})
	real := cfg.CookieSecure || ctn.PaymentSandbox == nil || ctn.ShippingSandbox == nil || len(methods) == 0
	for _, m := range methods {
		real = real || !strings.HasPrefix(m.Code, "SANDBOX_")
	}
	if real {
		return fmt.Errorf("this store is not a sandbox (real payments, couriers or https); refusing to add made-up data")
	}
	return nil
}

func midnight(t time.Time) time.Time {
	y, m, d := t.In(clock.Jakarta).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, clock.Jakarta)
}

// reached is the moment everything before which has been played: the last
// step, else the end of the closed books, else of the last day with an order.
func (d *demo) reached() (time.Time, error) {
	var at, closed, last *time.Time
	row := d.db.WithContext(d.ctx).Raw(`
SELECT (SELECT (value->>'reached')::timestamptz FROM store_settings WHERE key = ?),
       (SELECT closed_through FROM ledger_state),
       (SELECT max(created_at) FROM orders)`, settingsKey).Row()
	if err := row.Scan(&at, &closed, &last); err != nil {
		return time.Time{}, err
	}
	var from time.Time
	switch {
	case at != nil:
		from = *at
	case closed == nil && last != nil:
		from = midnight(*last).AddDate(0, 0, 1)
	case closed == nil:
		from = midnight(wall()).AddDate(0, 0, -1)
	}
	if closed != nil {
		y, m, day := closed.Date()
		if open := time.Date(y, m, day+1, 0, 0, 0, 0, clock.Jakarta); from.Before(open) {
			from = open
		}
	}
	return from, nil
}

func (d *demo) save(at time.Time) error {
	b, err := json.Marshal(map[string]string{"reached": at.UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return d.db.WithContext(d.ctx).Exec(`
INSERT INTO store_settings (key, value, updated_at) VALUES (?, ?::jsonb, ?)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		settingsKey, string(b), at).Error
}

// step is something that happens at a moment of the day.
type step struct {
	at  time.Time
	key string
	do  func() error
}

// day plays the steps of one day later than from and before end.
func (d *demo) day(day, from, end time.Time) error {
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	steps := []step{
		{at(6, 10), "settle", d.settleOld},
		{at(8, 15), "pack", func() error { return d.pack(1) }},
		{at(8, 40), "refund", d.refund},
		{at(9, 10), "ship", d.ship},
		{at(9, 40), "office", func() error { return d.office(day) }},
		{at(10, 30), "trips", d.trips},
		{at(11, 15), "bons", func() error { return d.settleBons(day) }},
		{at(13, 20), "couriers", d.couriersArrive},
		{at(14, 5), "pack2", func() error { return d.pack(0.6) }},
		{at(15, 30), "ship2", d.ship},
		{at(16, 30), "pickup", d.pickups},
		{at(20, 30), "received", d.received},
		{at(23, 50), "monthend", func() error { return d.monthEnd(day) }},
	}
	d.rng = dice(day, "plan")
	for i, t := range d.orderTimes(day) {
		steps = append(steps, step{t, fmt.Sprintf("order%d", i), func() error {
			return d.order(fmt.Sprintf("demo-%s-%03d", day.Format("20060102"), i))
		}})
	}
	steps = append(steps, d.counterSteps(day)...)
	slices.SortStableFunc(steps, func(a, b step) int { return a.at.Compare(b.at) })

	d.count = tally{}
	for _, s := range steps {
		if !s.at.After(from) {
			continue
		}
		if !s.at.Before(end) {
			break
		}
		d.advance(s.at)
		d.rng = dice(day, s.key)
		if err := s.do(); err != nil {
			return fmt.Errorf("%s: %w", s.key, err)
		}
		if err := d.save(s.at); err != nil {
			return err
		}
	}
	if err := d.journals(); err != nil {
		return err
	}
	if err := d.backdate(day); err != nil {
		return err
	}
	if next := day.AddDate(0, 0, 1); !next.After(end) {
		if err := d.save(next); err != nil {
			return err
		}
	}
	c := d.count
	fmt.Printf("%s  %2d orders, %d store sales, %d new customers, %d delivered, %d purchases, %d payments and costs, %d skipped\n",
		day.Format(dateLayout), c.orders, c.store, c.customers, c.delivered, c.purchases, c.payments, c.skipped)
	return nil
}

// backdate corrects created_at where the database fills it with the real time,
// which is later than what the row itself tells. Journals keep theirs: they
// are append-only.
func (d *demo) backdate(day time.Time) error {
	date, tomorrow := day.Format(dateLayout), day.AddDate(0, 0, 1)
	for _, q := range []string{
		`UPDATE cash_transactions SET created_at = @office WHERE client_id LIKE 'demo-%' AND business_date = @date AND created_at >= @tomorrow`,
		`UPDATE clearing_settlements SET created_at = @office WHERE client_id LIKE 'demo-%' AND received_date = @date AND created_at >= @tomorrow`,
		`UPDATE delivery_stops s SET created_at = t.started_at - interval '5 minutes' FROM delivery_trips t
WHERE t.id = s.trip_id AND t.started_at >= @day AND t.started_at < @tomorrow AND s.created_at > t.started_at`,
		`UPDATE delivery_trips SET created_at = started_at - interval '5 minutes' WHERE started_at >= @day AND started_at < @tomorrow AND created_at > started_at`,
		`UPDATE order_refunds r SET created_at = @office FROM orders o JOIN checkouts c ON c.id = o.checkout_id
WHERE o.id = r.order_id AND c.idempotency_key LIKE 'demo-%' AND r.refund_date = @date AND r.created_at >= @tomorrow`,
		`UPDATE point_entries p SET created_at = o.completed_at FROM orders o
WHERE o.id = p.order_id AND o.completed_at >= @day AND o.completed_at < @tomorrow AND p.created_at >= @tomorrow`,
	} {
		if err := d.db.WithContext(d.ctx).Exec(q, map[string]any{"date": date, "day": day, "tomorrow": tomorrow,
			"office": day.Add(10 * time.Hour)}).Error; err != nil {
			return err
		}
	}
	return nil
}

// journals writes what waits, in case the server is not running. The queue is
// stamped with the real time, which the simulated clock has not reached.
func (d *demo) journals() error {
	clock.Set(nil)
	defer clock.Set(func() time.Time { return d.at })
	for {
		_, more, err := d.ctn.LedgerUsecase.Sync(d.ctx)
		if err != nil || !more {
			return err
		}
	}
}

// advance moves the clock to t; a step that ran long pushes the next one.
func (d *demo) advance(t time.Time) {
	if t.After(d.at) {
		d.at = t
	} else {
		d.at = d.at.Add(time.Second)
	}
	d.stop()
}

func (d *demo) stop() {
	if d.at.After(d.end) {
		d.at = d.end
	}
}

func (d *demo) wait(min, max time.Duration) {
	d.at = d.at.Add(min + time.Duration(d.rng.Int64N(int64(max-min)+1)))
	d.stop()
}

func (d *demo) chance(p float64) bool { return d.rng.Float64() < p }

func dice(day time.Time, key string) *rand.Rand {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return rand.New(rand.NewPCG(uint64(day.Unix()), h.Sum64()))
}

// soft passes over what the store refuses (sold out, already cancelled by
// someone using the demo); only a real failure ends the run.
func (d *demo) soft(what string, err error) error {
	if err == nil {
		return nil
	}
	if apperror.Unexpected(err) {
		return fmt.Errorf("%s: %w", what, err)
	}
	d.count.skipped++
	fmt.Fprintf(os.Stderr, "  %s skipped %s: %v\n", d.at.In(clock.Jakarta).Format("2006-01-02 15:04"), what, err)
	return nil
}
