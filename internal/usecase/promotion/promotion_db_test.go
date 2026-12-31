package promotion_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repoloyalty "sa-ecommerce/server/internal/repository/loyalty"
	repopromotion "sa-ecommerce/server/internal/repository/promotion"
	reposettings "sa-ecommerce/server/internal/repository/settings"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/usecase"
	"sa-ecommerce/server/internal/usecase/loyalty"
	"sa-ecommerce/server/internal/usecase/promotion"
	"sa-ecommerce/server/internal/utils"
)

// Counting uses is SQL, so this runs on a real, throwaway database: see
// TEST_DATABASE_URL in the finance tests.

var ctx = context.Background()

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

type fixture struct {
	t  *testing.T
	db *gorm.DB
	tm portsusecase.TransactionManager
	uc *promotion.Usecase
	// fashion > shirts holds shirt; food holds snack.
	fashion, food, shirt, snack string
	siti, budi                  string
	variant                     string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "promotion_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	tm := usecase.NewTransactionManager(db)
	f := &fixture{t: t, db: db, tm: tm, uc: promotion.NewUsecase(repopromotion.NewRepository(db),
		loyalty.NewUsecase(reposettings.NewRepository(db), repoloyalty.NewRepository(db)), tm)}

	category := func(name string, parent any) string {
		id := utils.NewID()
		f.exec(`INSERT INTO categories (id, name, slug, parent_id) VALUES (?, ?, ?, ?)`, id, name, id, parent)
		return id
	}
	f.fashion, f.food = category("Fashion", nil), category("Makanan", nil)
	shirts := category("Kaos", f.fashion)
	product := func(name, category string) string {
		id := utils.NewID()
		f.exec(`INSERT INTO products (id, name, slug, category_id, status) VALUES (?, ?, ?, ?, 'active')`, id, name, id, category)
		return id
	}
	f.shirt, f.snack = product("Kaos Polos", shirts), product("Keripik", f.food)
	f.variant = utils.NewID()
	f.exec(`INSERT INTO product_variants (id, product_id, sku, price, weight_gram, uom_id)
		SELECT ?, ?, 'SKU-1', 50000, 1, id FROM units_of_measure LIMIT 1`, f.variant, f.snack)
	customer := func(name string) string {
		id := utils.NewID()
		f.exec(`INSERT INTO customers (id, email, name) VALUES (?, ?, ?)`, id, name+"@mail.test", name)
		return id
	}
	f.siti, f.budi = customer("siti"), customer("budi")
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if err := f.db.Exec(q, args...).Error; err != nil {
		f.t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ae *apperror.AppError
	if !errors.As(err, &ae) || ae.BizCode != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

// input is a running promotion of Rp 10.000 off for everyone.
func input(name string, change func(in *portsusecase.PromotionInput)) portsusecase.PromotionInput {
	in := portsusecase.PromotionInput{Activate: true, Promotion: entity.Promotion{Kind: entity.PromotionAuto, Name: name,
		StartsAt: clock.Now().Add(-time.Hour), Audience: entity.AudienceEveryone, Scope: entity.PromotionScopeAll,
		Reward: entity.RewardFixedAmount, Amount: rp(10000), IsListed: true}}
	if change != nil {
		change(&in)
	}
	return in
}

func (f *fixture) create(name string, change func(in *portsusecase.PromotionInput)) *entity.Promotion {
	f.t.Helper()
	p, err := f.uc.Create(ctx, input(name, change))
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return p
}

func voucher(code string) func(in *portsusecase.PromotionInput) {
	return func(in *portsusecase.PromotionInput) { in.Kind, in.Code = entity.PromotionVoucher, code }
}

func (f *fixture) line(product string, qty int, price int64) entity.CartLine {
	return entity.CartLine{Item: entity.CartItem{Quantity: qty}, Product: entity.Product{ID: product},
		Variant: entity.ProductVariant{ID: utils.NewID(), Price: rp(price)}}
}

func (f *fixture) price(customer string, lines []entity.CartLine, codes ...string) entity.PromotionPricing {
	f.t.Helper()
	c, err := f.uc.Cart(ctx, nil, portsusecase.PromotionCartInput{CustomerID: customer, Lines: lines, Codes: codes})
	if err != nil {
		f.t.Fatal(err)
	}
	return c.Price(nil)
}

// place stores an order with what p gives and claims it, as checkout does.
func (f *fixture) place(customer string, p *entity.PromotionPricing) (*entity.Order, error) {
	o := &entity.Order{ID: utils.NewID()}
	if customer != "" {
		o.CustomerID = &customer
	}
	for _, a := range p.Applied {
		op := entity.OrderPromotion{PromotionID: a.Promotion.ID, Name: a.Promotion.Name, Discount: a.Discount, Items: map[string]decimal.Decimal{"v": a.Discount}}
		if a.Voucher != nil {
			op.VoucherID, op.Code = &a.Voucher.ID, a.Voucher.Code
		}
		o.Promotions = append(o.Promotions, op)
	}
	o.Items = []entity.OrderItem{{ID: utils.NewID(), VariantID: "v"}}
	return o, f.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := tx.Exec(testsql.Checkout+`INSERT INTO orders (id, order_no, customer_id, status, contact_name, email, phone, courier_code, courier_name,
			courier_service, service_name, subtotal, discount, shipping_cost, total, total_weight_gram, checkout_id, branch_id, expires_at)
			VALUES (?, ?, ?, 'PENDING_PAYMENT', 'a', 'a@b.c', '1', 'x', 'x', 'x', 'x', 50000, ?, 0, ?, 1, `+testsql.OrderKeys+`, now())`,
			o.ID, "SA-"+o.ID[24:], o.CustomerID, p.Discount, rp(50000).Sub(p.Discount)).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO order_items (id, order_id, product_id, variant_id, product_name, product_slug, variant_label, sku, price, quantity, weight_gram, line_total)
			VALUES (?, ?, ?, ?, 'a', 'a', '', 'a', 50000, 1, 1, 50000)`, o.Items[0].ID, o.ID, f.snack, f.variant).Error; err != nil {
			return err
		}
		return f.uc.Claim(ctx, tx, []*entity.Order{o})
	})
}

func (f *fixture) used(p *entity.Promotion, want int, total int64) {
	f.t.Helper()
	got, err := f.uc.Get(ctx, p.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	if got.Used != want || !got.DiscountTotal.Equal(rp(total)) {
		f.t.Fatalf("%s used %d for %s, want %d for %d", p.Name, got.Used, got.DiscountTotal, want, total)
	}
}

func TestManage(t *testing.T) {
	f := setup(t)
	p := f.create("Fashion Fest", func(in *portsusecase.PromotionInput) {
		in.Activate = false
		in.Scope, in.CategoryIDs, in.ExcludedIDs = entity.PromotionScopeCategories, []string{f.fashion}, []string{f.snack}
		in.Percent = rp(99) // not used by a fixed amount
		in.Translations = map[string]entity.PromotionTranslation{"en": {Name: "Fashion Party"}}
	})
	if p.Status != entity.PromotionDraft || !p.Percent.IsZero() || p.Names[f.fashion] != "Fashion" || p.Localized("en").Name != "Fashion Party" {
		t.Fatalf("created = %+v", p)
	}
	in := input("Fashion Fest 2", func(in *portsusecase.PromotionInput) {
		in.Scope, in.ProductIDs = entity.PromotionScopeProducts, []string{f.shirt, f.shirt}
		in.Audience, in.CustomerIDs = entity.AudienceCustomers, []string{f.siti}
	})
	p, err := f.uc.Update(ctx, p.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Fashion Fest 2" || p.Status != entity.PromotionDraft || len(p.CategoryIDs) != 0 || len(p.ProductIDs) != 1 || len(p.CustomerIDs) != 1 {
		t.Fatalf("updated = %+v", p)
	}

	wantCode(t, second(f.uc.Create(ctx, input("V", func(in *portsusecase.PromotionInput) { in.Kind = entity.PromotionVoucher }))), apperror.ValidationFailed)
	v := f.create("Hemat", voucher(" hemat50 "))
	wantCode(t, second(f.uc.Create(ctx, input("Hemat 2", voucher("HEMAT50")))), apperror.VoucherCodeTaken)
	later := f.create("Nanti", func(in *portsusecase.PromotionInput) { in.StartsAt = clock.Now().Add(time.Hour) })
	past := clock.Now().Add(-time.Minute)
	over := f.create("Lewat", func(in *portsusecase.PromotionInput) { in.Activate, in.EndsAt = false, &past })
	wantCode(t, second(f.uc.SetStatus(ctx, over.ID, portsusecase.PromotionActivate)), apperror.ValidationFailed)

	list := func(q string, states ...entity.PromotionState) []string {
		rows, _, err := f.uc.List(ctx, entity.PromotionFilter{Query: q, States: states, Page: 1, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			// The filter and the entity must agree on the state.
			if len(states) > 0 && !slices.Contains(states, r.State(clock.Now())) {
				t.Errorf("%s is %s", r.Name, r.State(clock.Now()))
			}
			out = append(out, r.ID)
		}
		return out
	}
	if got := list("hemat5"); !slices.Equal(got, []string{v.ID}) {
		t.Errorf("by code = %v", got)
	}
	if got := list("", entity.PromotionStateScheduled); !slices.Equal(got, []string{later.ID}) {
		t.Errorf("scheduled = %v", got)
	}
	if got := list("", entity.PromotionStateLive, entity.PromotionStateDraft); !slices.Equal(got, []string{over.ID, v.ID, p.ID}) {
		t.Errorf("live and draft = %v", got)
	}

	if n, err := f.uc.AddVouchers(ctx, v.ID, portsusecase.VoucherCodesInput{Count: 1000, Prefix: "vip-"}); err != nil || n != 1000 {
		t.Fatalf("bulk = %d, %v", n, err)
	}
	codes, more, err := f.uc.Vouchers(ctx, v.ID, "vip-", 1, 20)
	if err != nil || !more || len(codes) != 20 || len(codes[0].Code) != 12 {
		t.Fatalf("codes = %d, %v, %v", len(codes), more, err)
	}
	if err := f.uc.DeleteVoucher(ctx, v.ID, codes[0].ID); err != nil {
		t.Fatal(err)
	}

	// Live: it must be paused before its rules change.
	wantCode(t, second(f.uc.Update(ctx, v.ID, input("Hemat Lagi", voucher("")))), apperror.PromotionInvalidStatus)
	if _, err := f.uc.SetStatus(ctx, v.ID, portsusecase.PromotionPause); err != nil {
		t.Fatal(err)
	}
	if got, err := f.uc.Update(ctx, v.ID, input("Hemat Lagi", voucher(""))); err != nil || got.Name != "Hemat Lagi" || got.Status != entity.PromotionPaused {
		t.Fatalf("paused update = %+v, %v", got, err)
	}
	if _, err := f.uc.SetStatus(ctx, v.ID, portsusecase.PromotionActivate); err != nil {
		t.Fatal(err)
	}
	if _, err := f.uc.Update(ctx, later.ID, input("Nanti Saja", func(in *portsusecase.PromotionInput) { in.StartsAt = clock.Now().Add(time.Hour) })); err != nil {
		t.Fatalf("scheduled update = %v", err)
	}

	// Used: it can end, not disappear.
	lines := []entity.CartLine{f.line(f.snack, 1, 50000)}
	pr := f.price("", lines, "hemat50")
	if len(pr.Applied) != 1 || pr.Applied[0].Voucher == nil {
		t.Fatalf("applied = %+v, rejected = %+v", pr.Applied, pr.Rejected)
	}
	if _, err := f.place("", &pr); err != nil {
		t.Fatal(err)
	}
	wantCode(t, f.uc.Delete(ctx, v.ID), apperror.PromotionInUse)
	wantCode(t, f.uc.DeleteVoucher(ctx, v.ID, *voucherID(pr)), apperror.VoucherInUse)
	if _, err := f.uc.SetStatus(ctx, v.ID, portsusecase.PromotionEnd); err != nil {
		t.Fatal(err)
	}
	wantCode(t, second(f.uc.SetStatus(ctx, v.ID, portsusecase.PromotionActivate)), apperror.PromotionInvalidStatus)
	wantCode(t, second(f.uc.Update(ctx, v.ID, input("x", voucher("")))), apperror.PromotionInvalidStatus)
	if err := f.uc.Delete(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if uses, _, err := f.uc.Orders(ctx, v.ID, 1, 20); err != nil || len(uses) != 1 || uses[0].Code != "HEMAT50" {
		t.Fatalf("uses = %+v, %v", uses, err)
	}
}

func voucherID(p entity.PromotionPricing) *string { return &p.Applied[0].Voucher.ID }

func second[T any](_ T, err error) error { return err }

func TestCategoriesReachDown(t *testing.T) {
	f := setup(t)
	f.create("Fashion", func(in *portsusecase.PromotionInput) {
		in.Scope, in.CategoryIDs = entity.PromotionScopeCategories, []string{f.fashion}
	})
	if p := f.price("", []entity.CartLine{f.line(f.shirt, 1, 50000), f.line(f.snack, 1, 50000)}); !p.Discount.Equal(rp(10000)) {
		t.Errorf("shirt = %s", p.Discount)
	}
	if p := f.price("", []entity.CartLine{f.line(f.snack, 1, 50000)}); !p.Discount.IsZero() {
		t.Errorf("snack = %s", p.Discount)
	}
	if out, err := f.uc.Public(ctx, "", f.snack); err != nil || len(out) != 0 {
		t.Errorf("snack page shows %d, %v", len(out), err)
	}
	if out, err := f.uc.Public(ctx, "", f.shirt); err != nil || len(out) != 1 {
		t.Errorf("shirt page shows %d, %v", len(out), err)
	}
}

func TestWhoSeesWhichVoucher(t *testing.T) {
	f := setup(t)
	f.create("Semua", voucher("SEMUA"))
	f.create("Rahasia", func(in *portsusecase.PromotionInput) { voucher("RAHASIA")(in); in.IsListed = false })
	f.create("Untuk Siti", func(in *portsusecase.PromotionInput) {
		voucher("SITI")(in)
		in.IsListed, in.Audience, in.CustomerIDs = false, entity.AudienceCustomers, []string{f.siti}
	})
	f.create("Bronze", func(in *portsusecase.PromotionInput) {
		voucher("BRONZE")(in)
		in.Audience, in.TierIDs = entity.AudienceTiers, []string{"bronze"}
	})
	f.create("Gold", func(in *portsusecase.PromotionInput) {
		voucher("GOLD")(in)
		in.Audience, in.TierIDs = entity.AudienceTiers, []string{"gold"}
	})
	for _, tier := range []string{"bronze", "gold"} {
		f.create("auto "+tier, func(in *portsusecase.PromotionInput) {
			in.Audience, in.TierIDs = entity.AudienceTiers, []string{tier}
		})
	}
	mine := func(customer string) []string {
		rows, err := f.uc.Mine(ctx, customer)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			if r.Voucher == nil {
				out = append(out, r.Promotion.Name)
			} else {
				out = append(out, r.Voucher.Code)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := mine(f.siti); !slices.Equal(got, []string{"BRONZE", "SEMUA", "SITI", "auto bronze"}) {
		t.Errorf("siti = %v", got)
	}
	if got := mine(f.budi); !slices.Equal(got, []string{"BRONZE", "SEMUA", "auto bronze"}) {
		t.Errorf("budi = %v", got)
	}
	for range 2 {
		if err := f.uc.SaveCode(ctx, f.budi, "rahasia"); err != nil {
			t.Fatal(err)
		}
	}
	if got := mine(f.budi); !slices.Equal(got, []string{"BRONZE", "RAHASIA", "SEMUA", "auto bronze"}) {
		t.Errorf("budi after saving = %v", got)
	}
	wantCode(t, f.uc.SaveCode(ctx, f.budi, "SITI"), apperror.VoucherNotUsable)
	wantCode(t, f.uc.SaveCode(ctx, f.budi, "TIDAKADA"), apperror.VoucherNotFound)

	rows, err := f.uc.Public(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Guests are told about tier promotions, not about someone's own.
	if len(rows) != 5 {
		t.Errorf("guests see %d", len(rows))
	}
}

func TestLimitsHoldUnderLoad(t *testing.T) {
	f := setup(t)
	seven, one := 7, 1
	a := f.create("Kuota 7", func(in *portsusecase.PromotionInput) { in.UsageLimit, in.IsCombinable = &seven, true })
	b := f.create("Bebas", func(in *portsusecase.PromotionInput) { voucher("BEBAS")(in); in.IsCombinable = true })
	once := f.create("Sekali", func(in *portsusecase.PromotionInput) { voucher("SEKALI")(in); in.PerCustomerLimit = &one })
	lines := []entity.CartLine{f.line(f.snack, 1, 50000)}

	// Every order was priced before the others were placed. Half list the
	// promotions the other way round: claims must still not deadlock.
	const n = 30
	var mu sync.Mutex
	var placed []*entity.Order
	refused := 0
	run := func(jobs int, job func(i int) error) {
		var wg sync.WaitGroup
		for i := range jobs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := job(i); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	pr := f.price("", lines, "BEBAS")
	if len(pr.Applied) != 2 {
		t.Fatalf("applied %d", len(pr.Applied))
	}
	run(n, func(i int) error {
		p := pr
		p.Applied = slices.Clone(pr.Applied)
		if i%2 == 0 {
			slices.Reverse(p.Applied)
		}
		o, err := f.place("", &p)
		mu.Lock()
		defer mu.Unlock()
		var ae *apperror.AppError
		if errors.As(err, &ae) && ae.BizCode == apperror.PromotionUsedUp {
			refused++
			return nil
		}
		placed = append(placed, o)
		return err
	})
	if len(placed) != 7 || refused != n-7 {
		t.Fatalf("placed %d, refused %d", len(placed), refused)
	}
	f.used(a, 7, 70000)
	f.used(b, 7, 70000)

	// Released twice at once counts once; reclaimed beyond the limit still counts.
	release := func(o *entity.Order) error {
		return f.tm.WithTransaction(ctx, func(tx *gorm.DB) error { return f.uc.Release(ctx, tx, o) })
	}
	run(14, func(i int) error { return release(placed[i%7]) })
	f.used(a, 0, 0)
	for _, o := range placed {
		if err := f.tm.WithTransaction(ctx, func(tx *gorm.DB) error { return f.uc.Reclaim(ctx, tx, o) }); err != nil {
			t.Fatal(err)
		}
	}
	f.used(a, 7, 70000)
	f.used(b, 7, 70000)

	// One per customer, whoever is fastest.
	once1 := f.price(f.siti, lines, "SEKALI")
	if len(once1.Applied) != 1 || once1.Applied[0].Promotion.ID != once.ID {
		t.Fatalf("applied = %+v", once1.Applied)
	}
	ok := 0
	run(5, func(int) error {
		_, err := f.place(f.siti, &once1)
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			ok++
			return nil
		}
		var ae *apperror.AppError
		if errors.As(err, &ae) && ae.BizCode == apperror.PromotionUsedUp {
			return nil
		}
		return err
	})
	if ok != 1 {
		t.Fatalf("siti used it %d times", ok)
	}
	f.used(once, 1, 10000)
	if p := f.price(f.siti, lines, "SEKALI"); len(p.Rejected) != 1 || p.Rejected[0].Reason != entity.ReasonCustomerLimit {
		t.Errorf("second try = %+v", p.Rejected)
	}
	if p := f.price("", lines, "SEKALI"); len(p.Rejected) != 1 || p.Rejected[0].Reason != entity.ReasonLoginRequired {
		t.Errorf("guest = %+v", p.Rejected)
	}
}
