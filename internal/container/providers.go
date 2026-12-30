package container

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/payment/doku"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/gateway/shipping/biteship"
	"sa-ecommerce/server/internal/gateway/shipping/kiriminaja"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	usecaseprovider "sa-ecommerce/server/internal/usecase/provider"
)

const (
	modeSandbox    = "sandbox"
	modeProduction = "production"
)

// providers lists every payment gateway and carrier the server can talk to
// (RFC 0022): a new one is an adapter package and an entry here. The sandboxes
// are nil outside local development.
func providers(cfg *config.Config, settings repository.SettingsRepository) (*usecaseprovider.Usecase, *paymentsandbox.Gateway, *shippingsandbox.Carrier, error) {
	list := []usecaseprovider.Adapter{dokuAdapter(cfg), biteshipAdapter(cfg), kiriminajaAdapter(cfg)}
	var gw *paymentsandbox.Gateway
	var carrier *shippingsandbox.Carrier
	if !cfg.CookieSecure {
		gw = paymentsandbox.New(cfg.Payment.SandboxSecret, cfg.PublicURL)
		carrier = shippingsandbox.New(cfg.Shipping.SandboxSecret, cfg.PublicURL)
		list = append(list,
			usecaseprovider.Adapter{
				Spec: entity.ProviderSpec{ID: gw.Name(), Name: "Sandbox", Kind: entity.ProviderPayment, Sandbox: true,
					Groups: []string{"qris", "va", "ewallet", "card"}},
				Methods: gw.Options().Methods,
				Build:   func(map[string]string) (any, error) { return gw, nil },
			},
			usecaseprovider.Adapter{
				Spec: entity.ProviderSpec{ID: carrier.Name(), Name: "Sandbox", Kind: entity.ProviderShipping, Sandbox: true,
					Groups: entity.ServiceGroups},
				Build: func(map[string]string) (any, error) { return carrier, nil },
			})
	}
	pay, err := envPayments(cfg, list)
	if err != nil {
		return nil, nil, nil, err
	}
	ship, err := envShipping(cfg, list)
	if err != nil {
		return nil, nil, nil, err
	}
	uc, err := usecaseprovider.NewUsecase(settings, usecaseprovider.Config{Secret: cfg.SettingsSecret, Adapters: list,
		Payment: pay, Shipping: ship, PublicURL: cfg.PublicURL})
	if err != nil {
		return nil, nil, nil, err
	}
	if err := uc.Load(context.Background()); err != nil {
		return nil, nil, nil, err
	}
	for _, kind := range []string{entity.ProviderPayment, entity.ProviderShipping} {
		if !slices.ContainsFunc(uc.States(), func(s entity.ProviderState) bool {
			return s.Spec.Kind == kind && s.Configured && len(s.UsedFor) > 0
		}) {
			logger.Warn("no provider in use; connect one from the dashboard's settings", "kind", kind)
		}
	}
	return uc, gw, carrier, nil
}

// adapterOf finds the provider an environment variable names. The sandbox
// does not exist outside development: nothing is in use until the dashboard
// says what is.
func adapterOf(list []usecaseprovider.Adapter, kind, id, env string) (*usecaseprovider.Adapter, error) {
	for i := range list {
		if list[i].Spec.Kind == kind && list[i].Spec.ID == id {
			return &list[i], nil
		}
	}
	if id == modeSandbox {
		return nil, nil
	}
	return nil, fmt.Errorf("unknown %s %q", env, id)
}

// envPayments are the payment routes PAYMENT_PROVIDER and DOKU_METHODS ask for.
func envPayments(cfg *config.Config, list []usecaseprovider.Adapter) (entity.PaymentRoutes, error) {
	out := entity.PaymentRoutes{Routes: map[string]string{}}
	a, err := adapterOf(list, entity.ProviderPayment, cfg.Payment.Provider, "PAYMENT_PROVIDER")
	if a == nil || err != nil {
		return out, err
	}
	id := a.Spec.ID
	if a.Spec.Sandbox {
		for _, g := range a.Spec.Groups {
			out.Routes[g] = id
		}
		return out, nil
	}
	if len(cfg.Payment.DOKU.Methods) == 0 {
		out.Hosted = id
		return out, nil
	}
	out.Methods = []string{}
	for _, code := range cfg.Payment.DOKU.Methods {
		found := false
		for _, m := range a.Methods {
			if m.Code == code {
				found = true
				out.Routes[m.Kind] = id
				out.Methods = append(out.Methods, entity.Qualified(id, code))
			}
		}
		if !found {
			return out, fmt.Errorf("unknown method %q in DOKU_METHODS", code)
		}
	}
	return out, nil
}

func envShipping(cfg *config.Config, list []usecaseprovider.Adapter) (entity.ShippingRoutes, error) {
	out := entity.ShippingRoutes{Routes: map[string]string{}}
	a, err := adapterOf(list, entity.ProviderShipping, cfg.Shipping.Provider, "SHIPPING_PROVIDER")
	if a == nil || err != nil {
		return out, err
	}
	for _, g := range a.Spec.Groups {
		out.Routes[g] = a.Spec.ID
	}
	return out, nil
}

func modeField() entity.ProviderField {
	return entity.ProviderField{Key: "mode", Required: true, Options: []string{modeSandbox, modeProduction},
		Default: modeSandbox, Rebinds: true}
}

func mode(production bool) string {
	if production {
		return modeProduction
	}
	return modeSandbox
}

func dokuAdapter(cfg *config.Config) usecaseprovider.Adapter {
	d := cfg.Payment.DOKU
	a := usecaseprovider.Adapter{
		Spec: entity.ProviderSpec{ID: "doku", Name: "DOKU", Kind: entity.ProviderPayment, Hosted: true, Groups: entity.PaymentKinds,
			Fields: []entity.ProviderField{
				modeField(),
				{Key: "client_id", Required: true, Rebinds: true},
				{Key: "secret_key", Secret: true, Required: true},
			}},
		Methods: doku.Methods(),
		Build: func(f map[string]string) (any, error) {
			return build(doku.New(doku.Config{ClientID: f["client_id"], SecretKey: f["secret_key"], Production: f["mode"] == modeProduction,
				NotifyURL: strings.TrimRight(cfg.PublicURL, "/") + "/v1/webhooks/payments/doku"}))
		},
	}
	if d.ClientID != "" || d.SecretKey != "" {
		a.Env = map[string]string{"mode": mode(d.Production), "client_id": d.ClientID, "secret_key": d.SecretKey}
	}
	return a
}

func biteshipAdapter(cfg *config.Config) usecaseprovider.Adapter {
	b := cfg.Shipping.Biteship
	a := usecaseprovider.Adapter{
		Spec: entity.ProviderSpec{ID: "biteship", Name: "Biteship", Kind: entity.ProviderShipping, Groups: entity.ServiceGroups,
			Fields: []entity.ProviderField{
				{Key: "api_key", Secret: true, Required: true},
				{Key: "collection", Required: true, Options: []string{"pickup", "drop_off"}, Default: "pickup"},
				{Key: "webhook_header", Required: true, Default: biteship.DefaultWebhookHeader},
				{Key: "webhook_secret", Secret: true, Required: true},
			}},
		Build: func(f map[string]string) (any, error) {
			return build(biteship.New(biteship.Config{APIKey: f["api_key"], WebhookSecret: f["webhook_secret"],
				WebhookHeader: f["webhook_header"], DropOff: f["collection"] == "drop_off"}))
		},
	}
	if b.APIKey != "" {
		a.Env = map[string]string{"api_key": b.APIKey, "webhook_secret": b.WebhookSecret,
			"webhook_header": b.WebhookHeader, "collection": b.Collection}
	}
	return a
}

func kiriminajaAdapter(cfg *config.Config) usecaseprovider.Adapter {
	k := cfg.Shipping.KiriminAja
	a := usecaseprovider.Adapter{
		Spec: entity.ProviderSpec{ID: "kiriminaja", Name: "KiriminAja", Kind: entity.ProviderShipping,
			// Its instant couriers are another API, not built.
			Groups: []string{entity.ServiceSameDay, entity.ServiceNextDay, entity.ServiceRegular, entity.ServiceCargo},
			Fields: []entity.ProviderField{
				modeField(),
				{Key: "api_key", Secret: true, Required: true},
				{Key: "payment", Required: true, Options: []string{kiriminaja.PayCredit, kiriminaja.PayCash}, Default: kiriminaja.PayCredit},
				{Key: "pin", Secret: true},
			}},
		Build: func(f map[string]string) (any, error) {
			return build(kiriminaja.New(kiriminaja.Config{APIKey: f["api_key"], Production: f["mode"] == modeProduction,
				Payment: f["payment"], PIN: f["pin"]}))
		},
	}
	if k.APIKey != "" {
		a.Env = map[string]string{"mode": mode(k.Production), "api_key": k.APIKey, "payment": k.Payment, "pin": k.PIN}
	}
	return a
}

// build keeps a failed adapter from becoming a non-nil any.
func build[T any](v T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return v, nil
}
