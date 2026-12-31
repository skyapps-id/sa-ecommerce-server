package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/usecase"
)

type ProviderFieldResponse struct {
	Key      string `json:"key" example:"api_key"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	// Options are the values allowed; empty for free text.
	Options []string `json:"options"`
	// Rebinds: another value belongs to another account, so the secrets must be sent again.
	Rebinds bool `json:"rebinds"`
}

type ProviderResponse struct {
	ID   string `json:"id" example:"doku"`
	Name string `json:"name" example:"DOKU"`
	Kind string `json:"kind" enums:"payment,shipping,storage"`
	// Configured: everything needed is filled in.
	Configured bool `json:"configured"`
	// Unreadable: the saved keys were encrypted with another SETTINGS_SECRET and must be filled in again.
	Unreadable bool `json:"unreadable"`
	// Source of the keys: the server's environment, the dashboard, or empty.
	Source string `json:"source" enums:"env,dashboard,"`
	// Sandbox is built in, for development.
	Sandbox bool `json:"sandbox"`
	// Hosted: its own page can ask how to pay.
	Hosted     bool   `json:"hosted"`
	WebhookURL string `json:"webhook_url"`
	// Groups are the payment kinds, service groups or storage uses it can be chosen for; UsedFor those that go to it.
	Groups  []string                `json:"groups"`
	UsedFor []string                `json:"used_for"`
	Fields  []ProviderFieldResponse `json:"fields"`
	Values  map[string]string       `json:"values"`
	// Secrets are hints of the ones that are set, never the secrets.
	Secrets       map[string]string `json:"secrets"`
	KeysUpdatedAt *time.Time        `json:"keys_updated_at"`
}

type ProviderListResponse struct {
	// CanStoreKeys is false while SETTINGS_SECRET is missing on the server.
	CanStoreKeys bool               `json:"can_store_keys"`
	List         []ProviderResponse `json:"list"`
}

func ToProviderListResponse(can bool, list []entity.ProviderState) ProviderListResponse {
	out := ProviderListResponse{CanStoreKeys: can, List: make([]ProviderResponse, len(list))}
	for i, s := range list {
		r := ProviderResponse{ID: s.Spec.ID, Name: s.Spec.Name, Kind: s.Spec.Kind, Configured: s.Configured, Unreadable: s.Unreadable,
			Source: s.Source, Sandbox: s.Spec.Sandbox, Hosted: s.Spec.Hosted, WebhookURL: s.WebhookURL,
			Groups: s.Spec.Groups, UsedFor: s.UsedFor, Fields: make([]ProviderFieldResponse, len(s.Spec.Fields)),
			Values: s.Values, Secrets: s.Hints, KeysUpdatedAt: s.KeysUpdatedAt}
		for j, f := range s.Spec.Fields {
			r.Fields[j] = ProviderFieldResponse{Key: f.Key, Secret: f.Secret, Required: f.Required,
				Options: append([]string{}, f.Options...), Rebinds: f.Rebinds}
		}
		out.List[i] = r
	}
	return out
}

type ProviderRequest struct {
	Values map[string]string `json:"values"`
	// Secrets: one left out keeps what is saved, an empty one removes it.
	Secrets map[string]string `json:"secrets"`
}

func (r ProviderRequest) Entity() entity.ProviderInput {
	return entity.ProviderInput{Values: r.Values, Secrets: r.Secrets}
}

type ProviderTestResponse struct {
	OK bool `json:"ok"`
	// Reason is the provider's own text when it refused the keys; empty when it could not be reached.
	Reason string `json:"reason"`
}

type PaymentRoutesRequest struct {
	// Hosted names the provider whose own page asks how to pay; routes and methods are then unused.
	Hosted string `json:"hosted"`
	// Routes maps a payment kind to a provider; one left out is off.
	Routes map[string]string `json:"routes"`
	// Methods on offer, "provider:code".
	Methods []string `json:"methods" validate:"max=200"`
}

func (r PaymentRoutesRequest) Entity() entity.PaymentRoutes {
	return entity.PaymentRoutes{Hosted: r.Hosted, Routes: r.Routes, Methods: r.Methods}
}

type PaymentMethodChoiceResponse struct {
	Provider string `json:"provider" example:"doku"`
	Kind     string `json:"kind" enums:"qris,va,ewallet,card,store"`
	Code     string `json:"code" example:"VIRTUAL_ACCOUNT_BCA"`
	Name     string `json:"name"`
}

type PaymentRoutesResponse struct {
	Hosted  string            `json:"hosted"`
	Routes  map[string]string `json:"routes"`
	Methods []string          `json:"methods"`
	// Available are all methods of every provider.
	Available []PaymentMethodChoiceResponse `json:"available"`
}

func ToPaymentRoutesResponse(r entity.PaymentRoutes, all []usecase.PaymentMethodChoice) PaymentRoutesResponse {
	out := PaymentRoutesResponse{Hosted: r.Hosted, Routes: r.Routes, Methods: r.Methods,
		Available: make([]PaymentMethodChoiceResponse, len(all))}
	for i, m := range all {
		out.Available[i] = PaymentMethodChoiceResponse(m)
	}
	return out
}

type ShippingRoutes struct {
	// Routes maps a service group (instant, same_day, next_day, regular, cargo) to a provider; one left out is off.
	Routes map[string]string `json:"routes"`
}

// StorageRoutes names the account that holds each; empty is this server alone.
type StorageRoutes struct {
	Images  string `json:"images" example:"r2"`
	Backups string `json:"backups" example:""`
}
