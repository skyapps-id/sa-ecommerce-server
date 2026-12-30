package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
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

type gateway struct {
	payment.Gateway
	name, key, mode string
}

func (g *gateway) Name() string             { return g.name }
func (g *gateway) Options() payment.Options { return payment.Options{} }

type no string

func (n no) Error() string       { return string(n) }
func (n no) KeysRefused() string { return string(n) }

func (g *gateway) Ping(context.Context) error {
	switch g.key {
	case "wrong":
		return no("invalid key")
	case "offline":
		return errors.New("connection refused")
	}
	return nil
}

type carrier struct {
	shipping.Carrier
	name string
}

func (c *carrier) Name() string { return c.name }

const secret = "0123456789abcdef0123456789abcdef"

func pay(id string, env map[string]string) Adapter {
	return Adapter{
		Spec: entity.ProviderSpec{ID: id, Kind: entity.ProviderPayment, Hosted: id == "a", Groups: []string{"qris", "va"},
			Fields: []entity.ProviderField{
				{Key: "mode", Required: true, Options: []string{"sandbox", "production"}, Default: "sandbox", Rebinds: true},
				{Key: "api_key", Secret: true, Required: true},
				{Key: "pin", Secret: true},
			}},
		Methods: []payment.Method{{Code: "QRIS", Kind: "qris"}, {Code: "BCA", Kind: "va"}, {Code: "BNI", Kind: "va"}},
		Build: func(f map[string]string) (any, error) {
			return &gateway{name: id, key: f["api_key"], mode: f["mode"]}, nil
		},
		Env: env,
	}
}

func ship(id string, sandbox bool, groups ...string) Adapter {
	return Adapter{Spec: entity.ProviderSpec{ID: id, Kind: entity.ProviderShipping, Sandbox: sandbox, Groups: groups},
		Build: func(map[string]string) (any, error) { return &carrier{name: id}, nil }}
}

func config(env map[string]string) Config {
	return Config{Secret: secret, PublicURL: "https://api.test/", Adapters: []Adapter{pay("a", env), pay("b", nil),
		ship("x", false, entity.ServiceSameDay), ship("sandbox", true, entity.ServiceGroups...),
		{Spec: entity.ProviderSpec{ID: "sandbox", Kind: entity.ProviderPayment, Sandbox: true, Groups: []string{"qris"}},
			Methods: []payment.Method{{Code: "SBX", Kind: "qris"}},
			Build:   func(map[string]string) (any, error) { return &gateway{name: "sandbox"}, nil }}}}
}

func open(t *testing.T, m memSettings, cfg Config) *Usecase {
	t.Helper()
	u, err := NewUsecase(m, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return u
}

func codeOf(err error) string {
	var e *apperror.AppError
	if errors.As(err, &e) {
		return e.BizCode
	}
	return ""
}

func (u *Usecase) key(t *testing.T, id string) string {
	t.Helper()
	g, ok := u.Payments().Named(id)
	if !ok {
		return ""
	}
	return g.(*gateway).key
}

func in(kv ...string) entity.ProviderInput {
	out := entity.ProviderInput{Values: map[string]string{}, Secrets: map[string]string{}}
	for i := 0; i < len(kv); i += 2 {
		if kv[i] == "mode" {
			out.Values[kv[i]] = kv[i+1]
		} else {
			out.Secrets[kv[i]] = kv[i+1]
		}
	}
	return out
}

func TestKeys(t *testing.T) {
	ctx, m := context.Background(), memSettings{}
	u := open(t, m, config(nil))
	if err := u.Save(ctx, "a", in()); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("saved without a key: %v", err)
	}
	const key = "live-key-1234567890"
	if err := u.Save(ctx, "a", in("api_key", key, "pin", "4321")); err != nil {
		t.Fatal(err)
	}
	if u.key(t, "a") != key {
		t.Fatal("not in use at once")
	}
	if raw := string(m["provider:a"]); strings.Contains(raw, key) || strings.Contains(raw, "4321") {
		t.Fatalf("stored readable: %s", raw)
	}
	s := u.States()[0]
	if !s.Configured || s.Source != entity.ProviderFromDashboard || s.Hints["api_key"] != "••••7890" || s.Hints["pin"] != "••••" ||
		s.WebhookURL != "https://api.test/v1/webhooks/payments/a" || s.KeysUpdatedAt == nil {
		t.Fatalf("state = %+v", s)
	}

	// Left out is kept, empty is removed.
	before := *s.KeysUpdatedAt
	if err := u.Save(ctx, "a", in("mode", "sandbox")); err != nil || u.key(t, "a") != key || !u.States()[0].KeysUpdatedAt.Equal(before) {
		t.Fatalf("lost the key: %v", err)
	}
	if err := u.Save(ctx, "a", in("pin", "")); err != nil || u.States()[0].Hints["pin"] != "" {
		t.Fatalf("kept the pin: %v", err)
	}
	// The key of the sandbox account must not go to the live one.
	if err := u.Save(ctx, "a", in("mode", "production")); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("old key kept for another account: %v", err)
	}
	for name, bad := range map[string]entity.ProviderInput{"option": in("mode", "live", "api_key", "k"), "newline": in("api_key", "a\nb"),
		"unknown field": in("other", "x"), "long": in("api_key", strings.Repeat("x", 301))} {
		if err := u.Save(ctx, "a", bad); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, id := range []string{"sandbox", "nobody"} {
		if err := u.Save(ctx, id, in()); codeOf(err) != apperror.NotFound {
			t.Errorf("%s: %v", id, err)
		}
	}

	// Another server sees it; with another secret nobody can read it.
	if again := open(t, m, config(nil)); again.key(t, "a") != key {
		t.Fatal("not read back")
	}
	cfg := config(nil)
	cfg.Secret = strings.Repeat("z", 32)
	lost := open(t, m, cfg)
	if s := lost.States()[0]; !s.Unreadable || s.Configured || lost.key(t, "a") != "" {
		t.Fatalf("state = %+v", s)
	}
	if err := lost.Save(ctx, "a", in("api_key", "new")); err != nil || lost.key(t, "a") != "new" || lost.States()[0].Unreadable {
		t.Fatalf("could not fill it in again: %v", err)
	}
	cfg.Secret = ""
	none := open(t, m, cfg)
	if none.CanStoreKeys() || codeOf(none.Save(ctx, "b", in("api_key", "k"))) != apperror.SettingsSecretMissing {
		t.Fatal("saved keys without a secret")
	}
	cfg.Secret = "short"
	if _, err := NewUsecase(m, cfg); err == nil {
		t.Fatal("took a short secret")
	}
}

func TestEnvironmentUntilSaved(t *testing.T) {
	ctx := context.Background()
	cfg := config(map[string]string{"api_key": "from-env", "mode": "production"})
	cfg.Payment = entity.PaymentRoutes{Hosted: "a"}
	u := open(t, memSettings{}, cfg)
	if s := u.States()[0]; s.Source != entity.ProviderFromEnv || s.Values["mode"] != "production" || u.key(t, "a") != "from-env" ||
		len(s.UsedFor) != 1 || s.UsedFor[0] != "hosted" {
		t.Fatalf("state = %+v", s)
	}
	if g, err := u.Payments().For(""); err != nil || g.Name() != "a" {
		t.Fatalf("hosted: %v", err)
	}
	if err := u.Disconnect(ctx, "a"); codeOf(err) != apperror.ProviderInUse {
		t.Fatalf("disconnected in use: %v", err)
	}
	if err := u.SavePaymentRoutes(ctx, entity.PaymentRoutes{}); err != nil {
		t.Fatal(err)
	}
	if err := u.Disconnect(ctx, "a"); err != nil || u.key(t, "a") != "" {
		t.Fatalf("the environment's key came back: %v", err)
	}
	if _, err := u.Payments().For(""); !errors.Is(err, payment.ErrUnavailable) {
		t.Fatalf("still taking payments: %v", err)
	}
}

func TestPaymentRoutes(t *testing.T) {
	ctx := context.Background()
	u := open(t, memSettings{}, config(nil))
	for _, id := range []string{"a", "b"} {
		if id == "b" {
			if err := u.SavePaymentRoutes(ctx, entity.PaymentRoutes{Routes: map[string]string{"va": "b"}}); codeOf(err) != apperror.ValidationFailed {
				t.Fatalf("routed to one not connected: %v", err)
			}
		}
		if err := u.Save(ctx, id, in("api_key", "key-"+id)); err != nil {
			t.Fatal(err)
		}
	}
	kept, _ := u.Payments().Named("a")
	if err := u.SavePaymentRoutes(ctx, entity.PaymentRoutes{Routes: map[string]string{"qris": "a", "va": "b"},
		Methods: []string{"a:QRIS", "a:BCA", "b:BNI"}}); err != nil {
		t.Fatal(err)
	}
	opts := u.Payments().Options()
	if len(opts.Methods) != 2 || opts.Methods[0].Code != "QRIS" || opts.Methods[1].Code != "BNI" {
		t.Fatalf("on offer: %+v", opts.Methods)
	}
	for method, want := range map[string]string{"QRIS": "a", "BNI": "b"} {
		if g, err := u.Payments().For(method); err != nil || g.Name() != want {
			t.Errorf("%s goes to %v, %v", method, g, err)
		}
	}
	for _, method := range []string{"BCA", "", "nothing"} {
		if _, err := u.Payments().For(method); !errors.Is(err, payment.ErrUnavailable) {
			t.Errorf("%q: %v", method, err)
		}
	}
	if now, _ := u.Payments().Named("a"); now != kept {
		t.Error("an adapter whose keys did not change was rebuilt")
	}
	for name, r := range map[string]entity.PaymentRoutes{
		"unknown kind": {Routes: map[string]string{"crypto": "a"}}, "carrier": {Routes: map[string]string{"qris": "x"}},
		"not its kind": {Routes: map[string]string{"va": "sandbox"}}, "no own page": {Hosted: "b"}, "unknown method": {Methods: []string{"a:X"}},
	} {
		if err := u.SavePaymentRoutes(ctx, r); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The store may offer nothing at all, or let the gateway's page ask.
	if err := u.SavePaymentRoutes(ctx, entity.PaymentRoutes{Hosted: "a", Routes: map[string]string{"qris": "a"}}); err != nil ||
		len(u.Payments().Options().Methods) != 0 {
		t.Fatalf("hosted: %v", err)
	}
}

func TestShippingRoutes(t *testing.T) {
	ctx := context.Background()
	u := open(t, memSettings{}, config(nil))
	if err := u.SaveShippingRoutes(ctx, entity.ShippingRoutes{Routes: map[string]string{"same_day": "x", "regular": "sandbox", "cargo": ""}}); err != nil {
		t.Fatal(err)
	}
	c := u.Carriers()
	if c.Serving("same_day") != "x" || c.Serving("regular") != "sandbox" || c.Serving("cargo") != "" || len(c.All()) != 2 {
		t.Fatalf("routes = %+v", u.ShippingRoutes())
	}
	if got, ok := c.Named("sandbox"); !ok || got.Name() != "sandbox" {
		t.Fatal("the sandboxes of both kinds got mixed up")
	}
	for name, r := range map[string]map[string]string{"not its service": {"regular": "x"}, "gateway": {"regular": "a"}, "unknown": {"drone": "x"}} {
		if err := u.SaveShippingRoutes(ctx, entity.ShippingRoutes{Routes: r}); codeOf(err) != apperror.ValidationFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := u.Disconnect(ctx, "x"); codeOf(err) != apperror.ProviderInUse {
		t.Errorf("disconnected in use: %v", err)
	}
}

func TestTest(t *testing.T) {
	ctx, m := context.Background(), memSettings{}
	u := open(t, m, config(nil))
	for key, want := range map[string]struct {
		ok     bool
		reason string
	}{"good": {true, ""}, "wrong": {false, "invalid key"}, "offline": {false, ""}} {
		got, err := u.Test(ctx, "a", in("api_key", key))
		if err != nil || got.OK != want.ok || got.Reason != want.reason {
			t.Errorf("%s: %+v, %v", key, got, err)
		}
	}
	if len(m) != 0 || u.key(t, "a") != "" {
		t.Fatal("a test saved something")
	}
	if _, err := u.Test(ctx, "a", in()); codeOf(err) != apperror.ValidationFailed {
		t.Errorf("tested without a key: %v", err)
	}
	if _, err := u.Test(ctx, "x", in()); codeOf(err) != apperror.NotFound {
		t.Errorf("tested what cannot be: %v", err)
	}
}
