package shipping

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	portshipping "sa-ecommerce/server/internal/ports/shipping"
)

type memSettings map[string][]byte

func (m memSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	b, ok := m[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, dst)
}

func (m memSettings) Put(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	m[key] = b
	return err
}

// fakeBranches is one head office.
type fakeBranches struct{ saved entity.ShippingSettings }

func (f *fakeBranches) Get(context.Context, *gorm.DB, string) (*entity.Branch, error) {
	return &entity.Branch{ID: "hq", IsHQ: true}, nil
}

func (f *fakeBranches) Shipping(context.Context, string) (entity.ShippingSettings, error) {
	return f.saved, nil
}

func (f *fakeBranches) SaveShipping(_ context.Context, _ string, s entity.ShippingSettings) error {
	f.saved = s
	return nil
}

type fakeRegions map[string]entity.Region

func (f fakeRegions) Children(context.Context, string) ([]entity.Region, error) { return nil, nil }

func (f fakeRegions) FindMany(_ context.Context, codes []string) ([]entity.Region, error) {
	var out []entity.Region
	for _, c := range codes {
		if r, ok := f[c]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

var regions = fakeRegions{
	"32":            {Code: "32", Level: 1, Name: "Jawa Barat"},
	"32.73":         {Code: "32.73", Level: 2, Name: "Kota Bandung"},
	"32.73.01":      {Code: "32.73.01", Level: 3, Name: "Sukasari"},
	"32.73.01.1001": {Code: "32.73.01.1001", Level: 4, Name: "Gegerkalong", PostalCode: "40153"},
}

func newUC() *Usecase {
	return NewUsecase(memSettings{}, &fakeBranches{}, regions, portshipping.Only(sandbox.New("", "http://api.test")))
}

func rp(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

func codeOf(err error) string {
	var e *apperror.AppError
	if errors.As(err, &e) {
		return e.BizCode
	}
	return ""
}

func TestOptionsMergeStoreProviderAndPickup(t *testing.T) {
	uc := newUC()
	ctx := context.Background()
	if _, err := uc.SaveCouriers(ctx, []string{"kilat", "sandbox:kilat"}); err != nil {
		t.Fatal(err)
	}
	// A branch does not decide on the couriers of all.
	_, err := uc.SaveSettings(ctx, "", entity.ShippingSettings{
		Origin: entity.ShippingOrigin{RegionCode: "32.73.01.1001", AddressLine: "Jl. Contoh 1",
			Latitude: fp(-6.87), Longitude: fp(107.59)},
		EnabledCouriers: []string{"other"},
		StoreCourier: entity.StoreCourier{Enabled: true, MaxWeightGram: 10000, Zones: []entity.StoreCourierZone{
			{RegionCode: "32.73", Price: rp(10000), Etd: "Hari ini"},
			{RegionCode: "32.73.01", Price: rp(5000)},
		}},
		Pickup: entity.StorePickup{Enabled: true, Address: "Toko, Jl. Contoh 1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := uc.Settings(ctx, "")
	if s.Origin.City != "Kota Bandung" || s.Origin.PostalCode != "40153" || len(s.EnabledCouriers) != 1 {
		t.Fatalf("origin not filled or couriers not deduped: %+v", s)
	}
	if s.StoreCourier.Name != defaultCourier || s.StoreCourier.Zones[0].Name != "Kota Bandung" {
		t.Fatalf("defaults not applied: %+v", s.StoreCourier)
	}

	dest := &portshipping.Location{RegionCode: "32.73.01.1001", PostalCode: "40153"}
	opts, err := uc.Options(ctx, "", dest, 1500, rp(100000))
	if err != nil {
		t.Fatal(err)
	}
	if opts[0].CourierCode != entity.CourierStore || !opts[0].Price.Equal(rp(5000)) {
		t.Errorf("most specific store zone first, got %+v", opts[0])
	}
	last := opts[len(opts)-1]
	if last.CourierCode != entity.CourierPickup || !last.Price.IsZero() {
		t.Errorf("pick-up last, got %+v", last)
	}
	for _, o := range opts[1 : len(opts)-1] {
		if o.CourierCode != "kilat" {
			t.Errorf("courier %s is not enabled", o.CourierCode)
		}
	}

	// Too heavy for the store courier; outside its zones; no address at all.
	if heavy, _ := uc.Options(ctx, "", dest, 20000, rp(1)); heavy[0].CourierCode == entity.CourierStore {
		t.Error("store courier ignored its weight cap")
	}
	far, _ := uc.Options(ctx, "", &portshipping.Location{RegionCode: "31.71.01.1001"}, 1000, rp(1))
	for _, o := range far {
		if o.CourierCode == entity.CourierStore {
			t.Error("store courier outside its zones")
		}
	}
	none, _ := uc.Options(ctx, "", nil, 1000, rp(1))
	if len(none) != 1 || none[0].CourierCode != entity.CourierPickup {
		t.Errorf("without an address only pick-up applies, got %+v", none)
	}
}

func TestSaveSettingsRejects(t *testing.T) {
	uc := newUC()
	cases := map[string]entity.ShippingSettings{
		"store without zones": {StoreCourier: entity.StoreCourier{Enabled: true}},
		"unknown zone":        {StoreCourier: entity.StoreCourier{Zones: []entity.StoreCourierZone{{RegionCode: "99"}}}},
		"twice": {StoreCourier: entity.StoreCourier{Zones: []entity.StoreCourierZone{
			{RegionCode: "32"}, {RegionCode: "32"}}}},
		"fractional fee": {StoreCourier: entity.StoreCourier{Zones: []entity.StoreCourierZone{
			{RegionCode: "32", Price: decimal.RequireFromString("1000.5")}}}},
		"pickup without address": {Pickup: entity.StorePickup{Enabled: true}},
		"origin not a village":   {Origin: entity.ShippingOrigin{RegionCode: "32.73"}},
		"origin without pin":     {Origin: entity.ShippingOrigin{RegionCode: "32.73.01.1001"}},
		"origin pin abroad": {Origin: entity.ShippingOrigin{RegionCode: "32.73.01.1001",
			Latitude: fp(35.6), Longitude: fp(139.7)}},
	}
	for name, in := range cases {
		if _, err := uc.SaveSettings(context.Background(), "", in); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, code := range []string{"jne", "other:kilat"} {
		if _, err := uc.SaveCouriers(context.Background(), []string{code}); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("courier %s: err = %v", code, err)
		}
	}
}

func TestNoOriginSkipsProvider(t *testing.T) {
	uc := newUC()
	opts, err := uc.Options(context.Background(), "", &portshipping.Location{RegionCode: "32.73.01.1001"}, 1000, rp(1))
	if err != nil || len(opts) != 0 {
		t.Fatalf("nothing configured should quote nothing: %+v, %v", opts, err)
	}
}

func fp(v float64) *float64 { return &v }

// counting is a provider that counts its quotes, and may fail.
type counting struct {
	portshipping.Carrier
	n   int
	req portshipping.RateRequest
	err error
}

func (c *counting) Rates(ctx context.Context, req portshipping.RateRequest) ([]entity.ShippingRate, error) {
	c.n, c.req = c.n+1, req
	if c.err != nil {
		return nil, c.err
	}
	return c.Carrier.Rates(ctx, req)
}

func TestQuotesAreKeptAWhile(t *testing.T) {
	c := &counting{Carrier: sandbox.New("", "http://api.test"), err: errors.New("down")}
	uc := NewUsecase(memSettings{}, &fakeBranches{}, regions, portshipping.Only(c))
	ctx := context.Background()
	if _, err := uc.SaveCouriers(ctx, []string{"kilat"}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.SaveSettings(ctx, "", entity.ShippingSettings{
		Origin: entity.ShippingOrigin{RegionCode: "32.73.01.1001", AddressLine: "Jl. A", Latitude: fp(-6.87), Longitude: fp(107.59)}}); err != nil {
		t.Fatal(err)
	}
	dest := &portshipping.Location{RegionCode: "32.73.01.1001", PostalCode: "40153"}
	ask := func(gram int) int {
		t.Helper()
		opts, err := uc.Options(ctx, "", dest, gram, rp(1000))
		if err != nil {
			t.Fatal(err)
		}
		return len(opts)
	}
	if ask(500) != 0 {
		t.Fatal("quoted while the provider is down")
	}
	c.err = nil
	first := ask(500)
	if first == 0 || ask(500) != first || c.n != 2 {
		t.Fatalf("%d quotes, asked %d times", first, c.n)
	}
	if ask(900); c.n != 3 {
		t.Fatal("another weight got the old price")
	}
	if c.req.Origin.District != "Sukasari" || len(c.req.Couriers) != 1 {
		t.Fatalf("asked %+v", c.req)
	}
}

func TestCouriersOfAnotherProviderAreForgotten(t *testing.T) {
	m := memSettings{}
	_ = m.Put(context.Background(), settingsKey, entity.ShippingSettings{EnabledCouriers: []string{"jne", "kilat"}})
	s, err := NewUsecase(m, &fakeBranches{}, regions, portshipping.Only(sandbox.New("", "http://api.test"))).Settings(context.Background(), "")
	if err != nil || len(s.EnabledCouriers) != 1 || s.EnabledCouriers[0] != "sandbox:kilat" {
		t.Fatalf("%+v, %v", s, err)
	}
}

// named is a carrier with fixed rates, or a failure.
type named struct {
	name  string
	rates []entity.ShippingRate
	err   error
	asked []string
}

func (n *named) Name() string { return n.name }
func (n *named) Couriers() []entity.Courier {
	return []entity.Courier{{Code: "jne", Name: "JNE"}, {Code: "gosend", Name: "GoSend"}}
}
func (n *named) Rates(_ context.Context, r portshipping.RateRequest) ([]entity.ShippingRate, error) {
	n.asked = r.Couriers
	return n.rates, n.err
}
func (n *named) ParseNotification(context.Context, portshipping.Notification) ([]portshipping.Event, error) {
	return nil, nil
}

type routed struct {
	routes map[string]string
	list   []portshipping.Carrier
}

func (r routed) Serving(g string) string                   { return r.routes[g] }
func (r routed) All() []portshipping.Carrier               { return r.list }
func (r routed) Named(string) (portshipping.Carrier, bool) { return nil, false }

func TestServiceGroupsAreSplit(t *testing.T) {
	rate := func(courier, service, group string, price int64) entity.ShippingRate {
		return entity.ShippingRate{CourierCode: courier, ServiceCode: service, Group: group, Price: rp(price)}
	}
	all := func() []entity.ShippingRate {
		return []entity.ShippingRate{rate("jne", "REG", entity.ServiceRegular, 10000), rate("gosend", "SAME", entity.ServiceSameDay, 20000),
			rate("gosend", "NOW", entity.ServiceInstant, 30000)}
	}
	a, b := &named{name: "a", rates: all()}, &named{name: "b", rates: all()}
	idle := &named{name: "idle", rates: all()}
	providers := routed{map[string]string{entity.ServiceSameDay: "a", entity.ServiceRegular: "b"}, []portshipping.Carrier{a, b, idle}}
	uc := NewUsecase(memSettings{}, &fakeBranches{}, regions, providers)
	ctx := context.Background()
	origin := entity.ShippingOrigin{RegionCode: "32.73.01.1001", AddressLine: "Jl. A", Latitude: fp(-6.87), Longitude: fp(107.59)}
	if _, err := uc.SaveSettings(ctx, "", entity.ShippingSettings{Origin: origin}); err != nil {
		t.Fatal(err)
	}
	gram := 100
	ask := func() map[string]string {
		t.Helper()
		gram++ // past the kept quotes
		opts, err := uc.Options(ctx, "", &portshipping.Location{RegionCode: "32.73.01.1001"}, gram, rp(1000))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, o := range opts {
			out[o.ServiceCode] = o.Provider
		}
		return out
	}
	if got := ask(); len(got) != 2 || got["SAME"] != "a" || got["REG"] != "b" {
		t.Fatalf("split = %v", got)
	}
	if n := len(uc.ProviderCouriers()); n != 4 {
		t.Fatalf("%d couriers of the two in use", n)
	}
	b.err = errors.New("down")
	if got := ask(); len(got) != 1 || got["SAME"] != "a" {
		t.Fatalf("one down hides the other: %v", got)
	}
	b.err = nil
	// Choosing couriers of one says nothing about the other's.
	if _, err := uc.SaveCouriers(ctx, []string{"a:jne"}); err != nil {
		t.Fatal(err)
	}
	if got := ask(); len(got) != 1 || got["REG"] != "b" || len(a.asked) != 1 || len(b.asked) != 0 {
		t.Fatalf("couriers mixed up: %v, asked %v and %v", got, a.asked, b.asked)
	}
}
