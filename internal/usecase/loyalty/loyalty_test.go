package loyalty

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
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

type memPoints struct{ entries []entity.PointEntry }

func (m *memPoints) AddPoints(_ context.Context, _ *gorm.DB, e entity.PointEntry) error {
	m.entries = append(m.entries, e)
	return nil
}

func (m *memPoints) SalePoints(context.Context, *gorm.DB, string) (entity.SalePoints, error) {
	return entity.SalePoints{}, nil
}

func (m *memPoints) AddSalePoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error {
	return m.AddPoints(ctx, tx, e)
}

func (m *memPoints) Points(_ context.Context, id string, year int) (int, error) {
	n := 0
	for _, e := range m.entries {
		if e.CustomerID == id && e.Year == year {
			n += e.Points
		}
	}
	return n, nil
}

func at(t *testing.T, s string) {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	clock.Set(func() time.Time { return v })
	t.Cleanup(func() { clock.Set(nil) })
}

func order(id, customer string, subtotal, discount, shipping int64) *entity.Order {
	o := &entity.Order{ID: id, Subtotal: decimal.NewFromInt(subtotal), Discount: decimal.NewFromInt(discount),
		ShippingCost: decimal.NewFromInt(shipping)}
	if customer != "" {
		o.CustomerID = &customer
	}
	return o
}

func TestAwardAndYearlyReset(t *testing.T) {
	ctx := context.Background()
	points := &memPoints{}
	u := NewUsecase(memSettings{}, points)
	s, err := u.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	award := func(orders ...*entity.Order) {
		t.Helper()
		if err := u.Award(ctx, nil, s, orders); err != nil {
			t.Fatal(err)
		}
	}

	// 31 December 23:30 WIB. Shipping earns nothing, parts of a point are
	// dropped, and guests and small orders earn nothing.
	at(t, "2026-12-31T16:30:00Z")
	award(order("1", "budi", 1_259_999, 200_000, 90_000), order("2", "", 500_000, 0, 0), order("3", "budi", 9_999, 0, 0))
	st, err := u.Status(ctx, "budi")
	if err != nil {
		t.Fatal(err)
	}
	if st.Points != 105 || st.Tier.ID != "silver" || st.Next.ID != "gold" || st.Year != 2026 ||
		st.ResetsOn().Format(time.DateOnly) != "2027-01-01" {
		t.Fatalf("2026: %+v tier %+v next %+v", st, st.Tier, st.Next)
	}
	if len(points.entries) != 1 {
		t.Fatalf("entries: %+v", points.entries)
	}

	// Half an hour later it is 2027 in WIB, still 2026 in UTC.
	at(t, "2026-12-31T17:00:00Z")
	if st, _ = u.Status(ctx, "budi"); st.Points != 0 || st.Tier.ID != "bronze" || st.Year != 2027 {
		t.Fatalf("2027: %+v tier %+v", st, st.Tier)
	}

	s.Enabled = false
	award(order("4", "budi", 1_000_000, 0, 0))
	if len(points.entries) != 1 {
		t.Fatal("points were given while loyalty is off")
	}
}

func TestSaveSettings(t *testing.T) {
	ctx := context.Background()
	base := func() entity.LoyaltySettings { return entity.DefaultLoyaltySettings() }
	for name, c := range map[string]struct {
		edit  func(*entity.LoyaltySettings)
		field string
	}{
		"zero amount":     {func(s *entity.LoyaltySettings) { s.AmountPerPoint = decimal.Zero }, "amount_per_point"},
		"part of rupiah":  {func(s *entity.LoyaltySettings) { s.AmountPerPoint = decimal.RequireFromString("0.5") }, "amount_per_point"},
		"no tiers":        {func(s *entity.LoyaltySettings) { s.Tiers = nil }, "tiers"},
		"none at 0":       {func(s *entity.LoyaltySettings) { s.Tiers = s.Tiers[1:] }, "tiers"},
		"blank name":      {func(s *entity.LoyaltySettings) { s.Tiers[1].Name = "  " }, "tiers[1].name"},
		"same name":       {func(s *entity.LoyaltySettings) { s.Tiers[1].Name = "bronze" }, "tiers[1].name"},
		"same limit":      {func(s *entity.LoyaltySettings) { s.Tiers[2].MinPoints = 100 }, "tiers[2].min_points"},
		"negative limit":  {func(s *entity.LoyaltySettings) { s.Tiers[2].MinPoints = -1 }, "tiers[2].min_points"},
		"made-up tier id": {func(s *entity.LoyaltySettings) { s.Tiers[2].ID = "vip" }, "tiers[2].id"},
		"same tier id":    {func(s *entity.LoyaltySettings) { s.Tiers[2].ID = "bronze" }, "tiers[2].id"},
	} {
		in := base()
		c.edit(&in)
		_, err := NewUsecase(memSettings{}, &memPoints{}).SaveSettings(ctx, in)
		var e *apperror.AppError
		if !errors.As(err, &e) {
			t.Errorf("%s: got %v", name, err)
			continue
		}
		if e.Details[c.field] == "" {
			t.Errorf("%s: details %v, want %s", name, e.Details, c.field)
		}
	}

	// Tiers are sorted, a new one gets an id, and a renamed one keeps its own.
	u := NewUsecase(memSettings{}, &memPoints{})
	in := base()
	in.Tiers[3].Name = "VIP"
	in.Tiers = append(in.Tiers, entity.LoyaltyTier{Name: "Emerald", MinPoints: 250})
	if _, err := u.SaveSettings(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, _ := u.Settings(ctx)
	if len(got.Tiers) != 5 || got.Tiers[2].Name != "Emerald" || got.Tiers[2].ID == "" ||
		got.Tiers[4].ID != "platinum" || got.Tiers[4].Name != "VIP" {
		t.Fatalf("%+v", got.Tiers)
	}
	if r, ok := got.RangeOf("silver"); !ok || r.Min != 100 || *r.Max != 250 {
		t.Fatalf("silver range %+v", r)
	}
}
