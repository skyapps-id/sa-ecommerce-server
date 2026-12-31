// Package provider keeps the payment gateways and carriers the store is
// connected to (RFC 0022 §5): their keys, encrypted, and which of them serves
// what. It hands the order and shipping logic the adapters as they are now.
package provider

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/secretbox"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.ProviderUsecase = (*Usecase)(nil)

const (
	paymentKey  = "payment_routes"
	shippingKey = "shipping_routes"

	maxValue    = 300
	testTimeout = 20 * time.Second
)

func providerKey(id string) string { return "provider:" + id }

// ref tells providers apart: both kinds have a "sandbox".
func ref(kind, id string) string { return kind + ":" + id }

// Pinger is an adapter that can check its own keys without doing anything.
// An error with KeysRefused() is a clear no; any other means no answer.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Adapter is a provider the server knows how to talk to.
type Adapter struct {
	Spec entity.ProviderSpec
	// Methods are all a gateway can offer.
	Methods []payment.Method
	// Build makes the payment.Gateway, shipping.Carrier or storage.Remote from
	// its fields.
	Build func(fields map[string]string) (any, error)
	// Env are its fields from the environment, used until the dashboard saves
	// something; nil when there are none.
	Env map[string]string
}

type Config struct {
	// Secret encrypts the keys; empty keeps the dashboard from saving any.
	Secret   string
	Adapters []Adapter
	// Payment and Shipping apply until the dashboard saves its own.
	Payment   entity.PaymentRoutes
	Shipping  entity.ShippingRoutes
	PublicURL string
}

// record is a provider's row in store_settings.
type record struct {
	Values map[string]string `json:"values"`
	// Secrets are sealed.
	Secrets       map[string]string `json:"secrets"`
	KeysUpdatedAt *time.Time        `json:"keys_updated_at"`
}

// connection is one provider as it stands now.
type connection struct {
	fields     map[string]string
	source     string
	keysAt     *time.Time
	unreadable bool
	adapter    any
}

type state struct {
	conns    map[string]*connection // by ref
	gateways []payment.Gateway
	carriers []shipping.Carrier
	remotes  []storage.Remote
	store    entity.StorageRoutes
	pay      entity.PaymentRoutes
	ship     entity.ShippingRoutes
	methods  []payment.Method
	owner    map[string]string // method code -> gateway
}

type Usecase struct {
	settings repository.SettingsRepository
	cfg      Config
	box      *secretbox.Box
	saving   sync.Mutex
	now      atomic.Pointer[state]
}

func NewUsecase(settings repository.SettingsRepository, cfg Config) (*Usecase, error) {
	u := &Usecase{settings: settings, cfg: cfg}
	if cfg.Secret != "" {
		box, err := secretbox.New(cfg.Secret)
		if err != nil {
			return nil, fmt.Errorf("SETTINGS_SECRET: %w", err)
		}
		u.box = box
	}
	// Until Load: what the environment says.
	u.now.Store(u.assemble(context.Background(), nil, map[string]*record{}, cfg.Payment, cfg.Shipping, entity.StorageRoutes{}))
	return u, nil
}

func (u *Usecase) CanStoreKeys() bool { return u.box != nil }

func (u *Usecase) Load(ctx context.Context) error {
	u.saving.Lock()
	defer u.saving.Unlock()
	return u.load(ctx)
}

func (u *Usecase) load(ctx context.Context) error {
	records := map[string]*record{}
	for _, a := range u.cfg.Adapters {
		if a.Spec.Sandbox {
			continue
		}
		var r record
		found, err := u.settings.Get(ctx, providerKey(a.Spec.ID), &r)
		if err != nil {
			return internal(ctx, "failed to read provider settings", err)
		}
		if found {
			records[a.Spec.ID] = &r
		}
	}
	var pay entity.PaymentRoutes
	found, err := u.settings.Get(ctx, paymentKey, &pay)
	if err != nil {
		return internal(ctx, "failed to read payment routes", err)
	}
	if !found {
		pay = u.cfg.Payment
	}
	var ship entity.ShippingRoutes
	if found, err = u.settings.Get(ctx, shippingKey, &ship); err != nil {
		return internal(ctx, "failed to read shipping routes", err)
	}
	if !found {
		ship = u.cfg.Shipping
	}
	var store entity.StorageRoutes
	if _, err = u.settings.Get(ctx, storageKey, &store); err != nil {
		return internal(ctx, "failed to read storage routes", err)
	}
	u.now.Store(u.assemble(ctx, u.now.Load(), records, pay, ship, store))
	return nil
}

// assemble builds the adapters; one whose fields did not change is kept with
// what it remembers.
func (u *Usecase) assemble(ctx context.Context, old *state, records map[string]*record, pay entity.PaymentRoutes, ship entity.ShippingRoutes, store entity.StorageRoutes) *state {
	st := &state{conns: map[string]*connection{}, pay: pay, ship: ship, store: store, owner: map[string]string{}}
	for i := range u.cfg.Adapters {
		a := &u.cfg.Adapters[i]
		id, at := a.Spec.ID, ref(a.Spec.Kind, a.Spec.ID)
		c := &connection{fields: defaults(a.Spec)}
		if r := records[id]; r != nil && !a.Spec.Sandbox {
			c.source, c.keysAt = entity.ProviderFromDashboard, r.KeysUpdatedAt
			maps.Copy(c.fields, r.Values)
			for k, sealed := range r.Secrets {
				plain, err := u.open(id, k, sealed)
				if err != nil {
					c.unreadable = true
					continue
				}
				c.fields[k] = plain
			}
		} else if a.Env != nil {
			c.source = entity.ProviderFromEnv
			for k, v := range a.Env {
				if v != "" {
					c.fields[k] = v
				}
			}
		}
		st.conns[at] = c
		if !complete(a.Spec, c.fields) {
			continue
		}
		if old != nil && old.conns[at] != nil && old.conns[at].adapter != nil && maps.Equal(old.conns[at].fields, c.fields) {
			c.adapter = old.conns[at].adapter
		} else {
			made, err := a.Build(c.fields)
			if err != nil {
				logger.ErrorCtx(ctx, "provider settings do not work", "provider", id, "error", err)
				continue
			}
			c.adapter = made
		}
		switch x := c.adapter.(type) {
		case payment.Gateway:
			st.gateways = append(st.gateways, x)
		case shipping.Carrier:
			st.carriers = append(st.carriers, x)
		case storage.Remote:
			st.remotes = append(st.remotes, x)
		}
	}
	if st.pay.Hosted == "" {
		u.offer(st)
	}
	return st
}

// offer lists the methods on offer: those of each kind's gateway.
func (u *Usecase) offer(st *state) {
	for _, kind := range entity.PaymentKinds {
		id := st.pay.Routes[kind]
		if id == "" || st.gateway(id) == nil {
			continue
		}
		for _, m := range u.adapter(entity.ProviderPayment, id).Methods {
			if m.Kind != kind || st.owner[m.Code] != "" ||
				st.pay.Methods != nil && !slices.Contains(st.pay.Methods, entity.Qualified(id, m.Code)) {
				continue
			}
			st.owner[m.Code] = id
			st.methods = append(st.methods, m)
		}
	}
}

func defaults(s entity.ProviderSpec) map[string]string {
	out := map[string]string{}
	for _, f := range s.Fields {
		if f.Default != "" {
			out[f.Key] = f.Default
		}
	}
	return out
}

func complete(s entity.ProviderSpec, fields map[string]string) bool {
	return !slices.ContainsFunc(s.Fields, func(f entity.ProviderField) bool { return f.Required && fields[f.Key] == "" })
}

func (u *Usecase) open(id, key, sealed string) (string, error) {
	if u.box == nil {
		return "", secretbox.ErrOpen
	}
	return u.box.Open(id+"."+key, sealed)
}

func (u *Usecase) adapter(kind, id string) *Adapter {
	i := slices.IndexFunc(u.cfg.Adapters, func(a Adapter) bool { return a.Spec.Kind == kind && a.Spec.ID == id })
	if i < 0 {
		return nil
	}
	return &u.cfg.Adapters[i]
}

func (s *state) gateway(name string) payment.Gateway {
	for _, g := range s.gateways {
		if g.Name() == name {
			return g
		}
	}
	return nil
}

// usedFor are the groups that go to a provider.
func (s *state) usedFor(spec entity.ProviderSpec) []string {
	routes, groups := s.ship.Routes, entity.ServiceGroups
	switch spec.Kind {
	case entity.ProviderStorage:
		routes, groups = map[string]string{entity.StorageImages: s.store.Images, entity.StorageBackups: s.store.Backups}, entity.StorageUses
	case entity.ProviderPayment:
		if s.pay.Hosted != "" {
			if s.pay.Hosted == spec.ID {
				return []string{"hosted"}
			}
			return []string{}
		}
		routes, groups = s.pay.Routes, entity.PaymentKinds
	}
	out := []string{}
	for _, g := range groups {
		if routes[g] == spec.ID {
			out = append(out, g)
		}
	}
	return out
}

func (u *Usecase) States() []entity.ProviderState {
	st := u.now.Load()
	out := make([]entity.ProviderState, 0, len(u.cfg.Adapters))
	for _, a := range u.cfg.Adapters {
		c := st.conns[ref(a.Spec.Kind, a.Spec.ID)]
		s := entity.ProviderState{Spec: a.Spec, Configured: c.adapter != nil, Unreadable: c.unreadable, Source: c.source,
			Values: map[string]string{}, Hints: map[string]string{}, KeysUpdatedAt: c.keysAt, UsedFor: st.usedFor(a.Spec)}
		for _, f := range a.Spec.Fields {
			if !f.Secret {
				s.Values[f.Key] = c.fields[f.Key]
			} else if v := c.fields[f.Key]; v != "" {
				s.Hints[f.Key] = hint(v)
			}
		}
		if !a.Spec.Sandbox && a.Spec.Kind != entity.ProviderStorage {
			path := "/v1/webhooks/payments/"
			if a.Spec.Kind == entity.ProviderShipping {
				path = "/v1/webhooks/shipping/"
			}
			s.WebhookURL = strings.TrimRight(u.cfg.PublicURL, "/") + path + a.Spec.ID
		}
		out = append(out, s)
	}
	return out
}

// hint shows the end of a long secret, enough to tell two keys apart.
func hint(v string) string {
	if r := []rune(v); len(r) >= 16 {
		return "••••" + string(r[len(r)-4:])
	}
	return "••••"
}

// merge checks what was filled in and lays it over what is there.
func (u *Usecase) merge(a *Adapter, in entity.ProviderInput) (map[string]string, error) {
	old := u.now.Load().conns[ref(a.Spec.Kind, a.Spec.ID)].fields
	out, known := maps.Clone(old), map[string]bool{}
	rebound := false
	for _, f := range a.Spec.Fields {
		if f.Secret {
			continue
		}
		known["values."+f.Key] = true
		v, given := in.Values[f.Key]
		if !given {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			v = f.Default
		}
		if err := checkField("values."+f.Key, f, v); err != nil {
			return nil, err
		}
		if f.Rebinds && old[f.Key] != "" && v != old[f.Key] {
			rebound = true
		}
		out[f.Key] = v
	}
	for _, f := range a.Spec.Fields {
		if !f.Secret {
			continue
		}
		name := "secrets." + f.Key
		known[name] = true
		v, given := in.Secrets[f.Key]
		if v = strings.TrimSpace(v); !given && !rebound {
			v = old[f.Key]
		}
		if err := checkField(name, f, v); err != nil {
			return nil, err
		}
		out[f.Key] = v
	}
	for k := range in.Values {
		if !known["values."+k] {
			return nil, invalid("values."+k, "unknown field")
		}
	}
	for k := range in.Secrets {
		if !known["secrets."+k] {
			return nil, invalid("secrets."+k, "unknown field")
		}
	}
	return out, nil
}

func checkField(name string, f entity.ProviderField, v string) error {
	switch {
	case v == "" && f.Required:
		return invalid(name, "required")
	case v != "" && len(f.Options) > 0 && !slices.Contains(f.Options, v):
		return invalid(name, "one of "+strings.Join(f.Options, ", "))
	case utf8.RuneCountInString(v) > maxValue:
		return invalid(name, fmt.Sprintf("at most %d characters", maxValue))
	case strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r > unicode.MaxASCII }):
		// They end up in HTTP headers.
		return invalid(name, "no spaces or special characters")
	}
	return nil
}

// editable finds a provider the dashboard can set up.
func (u *Usecase) editable(id string) (*Adapter, error) {
	i := slices.IndexFunc(u.cfg.Adapters, func(a Adapter) bool { return a.Spec.ID == id && !a.Spec.Sandbox })
	if i < 0 {
		return nil, apperror.New(apperror.NotFound, "unknown provider")
	}
	return &u.cfg.Adapters[i], nil
}

func (u *Usecase) Save(ctx context.Context, id string, in entity.ProviderInput) error {
	a, err := u.editable(id)
	if err != nil {
		return err
	}
	if u.box == nil {
		return apperror.New(apperror.SettingsSecretMissing, "set SETTINGS_SECRET on the server before saving keys")
	}
	u.saving.Lock()
	defer u.saving.Unlock()
	if err := u.load(ctx); err != nil {
		return err
	}
	fields, err := u.merge(a, in)
	if err != nil {
		return err
	}
	made, err := a.Build(fields)
	if err != nil {
		return refusedField(err)
	}
	if r, ok := made.(storage.Remote); ok {
		for _, use := range u.now.Load().usedFor(a.Spec) {
			if bucketFor(r, use) == nil {
				return invalid(map[string]string{entity.StorageImages: "values.image_bucket", entity.StorageBackups: "values.backup_bucket"}[use],
					entity.ReasonInUse)
			}
		}
		if err := mustWork(ctx, id, made); err != nil {
			return err
		}
	}
	old := u.now.Load().conns[ref(a.Spec.Kind, id)]
	r := record{Values: map[string]string{}, Secrets: map[string]string{}, KeysUpdatedAt: old.keysAt}
	for _, f := range a.Spec.Fields {
		v := fields[f.Key]
		if !f.Secret {
			r.Values[f.Key] = v
			continue
		}
		if v != old.fields[f.Key] || r.KeysUpdatedAt == nil {
			now := clock.Now()
			r.KeysUpdatedAt = &now
		}
		if v != "" {
			r.Secrets[f.Key] = u.box.Seal(id+"."+f.Key, v)
		}
	}
	return u.put(ctx, providerKey(id), r)
}

// put saves and applies. The caller holds saving.
func (u *Usecase) put(ctx context.Context, key string, v any) error {
	if err := u.settings.Put(ctx, key, v); err != nil {
		return internal(ctx, "failed to save provider settings", err)
	}
	return u.load(ctx)
}

func (u *Usecase) Test(ctx context.Context, id string, in entity.ProviderInput) (*usecase.ProviderTest, error) {
	a, err := u.editable(id)
	if err != nil {
		return nil, err
	}
	fields, err := u.merge(a, in)
	if err != nil {
		return nil, err
	}
	made, err := a.Build(fields)
	if err != nil {
		return nil, refusedField(err)
	}
	ok, reason, tested := ping(ctx, id, made)
	if !tested {
		return nil, apperror.New(apperror.NotFound, "this provider cannot be tested")
	}
	return &usecase.ProviderTest{OK: ok, Reason: reason}, nil
}

func refusedField(err error) error {
	var f *entity.ProviderFieldError
	if errors.As(err, &f) {
		return invalid("values."+f.Key, f.Reason)
	}
	return apperror.New(apperror.ValidationFailed, err.Error())
}

func (u *Usecase) Disconnect(ctx context.Context, id string) error {
	a, err := u.editable(id)
	if err != nil {
		return err
	}
	u.saving.Lock()
	defer u.saving.Unlock()
	if err := u.load(ctx); err != nil {
		return err
	}
	if len(u.now.Load().usedFor(a.Spec)) > 0 {
		return apperror.New(apperror.ProviderInUse, "something still goes to this provider; choose another one for it first")
	}
	// An empty row, not none: the environment's keys must not come back.
	return u.put(ctx, providerKey(id), record{Values: map[string]string{}, Secrets: map[string]string{}})
}

func (u *Usecase) PaymentRoutes() (entity.PaymentRoutes, []usecase.PaymentMethodChoice) {
	st := u.now.Load()
	out := entity.PaymentRoutes{Hosted: st.pay.Hosted, Routes: map[string]string{}, Methods: []string{}}
	maps.Copy(out.Routes, st.pay.Routes)
	all := []usecase.PaymentMethodChoice{}
	for _, a := range u.cfg.Adapters {
		for _, m := range a.Methods {
			all = append(all, usecase.PaymentMethodChoice{Provider: a.Spec.ID, Kind: m.Kind, Code: m.Code, Name: m.Name})
			if q := entity.Qualified(a.Spec.ID, m.Code); st.pay.Hosted == "" && st.pay.Routes[m.Kind] == a.Spec.ID && st.pay.Methods == nil ||
				slices.Contains(st.pay.Methods, q) {
				out.Methods = append(out.Methods, q)
			}
		}
	}
	return out, all
}

func (u *Usecase) SavePaymentRoutes(ctx context.Context, in entity.PaymentRoutes) error {
	u.saving.Lock()
	defer u.saving.Unlock()
	if err := u.load(ctx); err != nil {
		return err
	}
	out := entity.PaymentRoutes{Hosted: in.Hosted, Methods: []string{}}
	if in.Hosted != "" {
		a := u.adapter(entity.ProviderPayment, in.Hosted)
		if a == nil || !a.Spec.Hosted || !u.connected(a) {
			return invalid("hosted", "not a connected gateway with its own page")
		}
	}
	var err error
	if out.Routes, err = u.cleanRoutes(entity.ProviderPayment, entity.PaymentKinds, in.Routes); err != nil {
		return err
	}
	_, all := u.PaymentRoutes()
	for i, q := range in.Methods {
		id, code := entity.CutQualified(q)
		if !slices.ContainsFunc(all, func(c usecase.PaymentMethodChoice) bool { return c.Provider == id && c.Code == code }) {
			return invalid(fmt.Sprintf("methods[%d]", i), "unknown method")
		}
		if !slices.Contains(out.Methods, q) {
			out.Methods = append(out.Methods, q)
		}
	}
	return u.put(ctx, paymentKey, out)
}

func (u *Usecase) ShippingRoutes() entity.ShippingRoutes {
	out := entity.ShippingRoutes{Routes: map[string]string{}}
	maps.Copy(out.Routes, u.now.Load().ship.Routes)
	return out
}

func (u *Usecase) SaveShippingRoutes(ctx context.Context, in entity.ShippingRoutes) error {
	u.saving.Lock()
	defer u.saving.Unlock()
	if err := u.load(ctx); err != nil {
		return err
	}
	routes, err := u.cleanRoutes(entity.ProviderShipping, entity.ServiceGroups, in.Routes)
	if err != nil {
		return err
	}
	return u.put(ctx, shippingKey, entity.ShippingRoutes{Routes: routes})
}

func (u *Usecase) connected(a *Adapter) bool {
	return u.now.Load().conns[ref(a.Spec.Kind, a.Spec.ID)].adapter != nil
}

// cleanRoutes keeps the groups that are on, each at a connected provider that has it.
func (u *Usecase) cleanRoutes(kind string, groups []string, in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for g, id := range in {
		key := "routes." + g
		if !slices.Contains(groups, g) {
			return nil, invalid(key, "unknown")
		}
		if id == "" {
			continue
		}
		a := u.adapter(kind, id)
		if a == nil || !slices.Contains(a.Spec.Groups, g) {
			return nil, invalid(key, "this provider does not have it")
		}
		if !u.connected(a) {
			return nil, invalid(key, "connect this provider first")
		}
		out[g] = id
	}
	return out, nil
}

// Payments and Carriers are what the order and shipping logic see.
func (u *Usecase) Payments() payment.Providers  { return payments{u} }
func (u *Usecase) Carriers() shipping.Providers { return carriers{u} }

type payments struct{ u *Usecase }

func (p payments) Options() payment.Options {
	st := p.u.now.Load()
	out := payment.Options{Methods: slices.Clone(st.methods)}
	// The simulator of a gateway that has one, while the store uses it.
	for _, g := range st.gateways {
		if url := g.Options().SimulatorURL; url != "" && len(st.usedFor(p.u.adapter(entity.ProviderPayment, g.Name()).Spec)) > 0 {
			out.SimulatorURL = url
		}
	}
	return out
}

func (p payments) For(method string) (payment.Gateway, error) {
	st := p.u.now.Load()
	id := st.owner[method]
	if method == "" {
		id = st.pay.Hosted
	}
	if g := st.gateway(id); g != nil {
		return g, nil
	}
	return nil, payment.ErrUnavailable
}

func (p payments) Named(name string) (payment.Gateway, bool) {
	g := p.u.now.Load().gateway(name)
	return g, g != nil
}

func (p payments) All() []payment.Gateway { return p.u.now.Load().gateways }

type carriers struct{ u *Usecase }

func (c carriers) Serving(group string) string { return c.u.now.Load().ship.Routes[group] }

func (c carriers) Named(name string) (shipping.Carrier, bool) {
	for _, x := range c.All() {
		if x.Name() == name {
			return x, true
		}
	}
	return nil, false
}

func (c carriers) All() []shipping.Carrier { return c.u.now.Load().carriers }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
