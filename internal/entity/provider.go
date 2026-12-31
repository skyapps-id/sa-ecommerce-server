package entity

import (
	"strings"
	"time"
)

// Kinds of provider (RFC 0022).
const (
	ProviderPayment  = "payment"
	ProviderShipping = "shipping"
	ProviderStorage  = "storage"
)

// PaymentKinds are the kinds of payment a gateway can be chosen for, in the
// order the dashboard and the store show them.
var PaymentKinds = []string{"qris", "va", "ewallet", "card", "store"}

// Service groups: how fast a parcel travels. Each goes to one provider.
const (
	ServiceInstant = "instant"
	ServiceSameDay = "same_day"
	ServiceNextDay = "next_day"
	ServiceRegular = "regular"
	ServiceCargo   = "cargo"
)

var ServiceGroups = []string{ServiceInstant, ServiceSameDay, ServiceNextDay, ServiceRegular, ServiceCargo}

// What object storage can be used for (RFC 0026).
const (
	StorageImages  = "images"
	StorageBackups = "backups"
)

var StorageUses = []string{StorageImages, StorageBackups}

// Reasons a storage account is refused, next to the provider's own codes.
const (
	// StorageImageURL: visitors do not get the images at the address given.
	StorageImageURL = "IMAGE_URL"
	// StorageBackupPublic: everyone can read the backups.
	StorageBackupPublic = "BACKUP_PUBLIC"
)

// Reasons for ProviderFieldError.
const (
	ReasonURL        = "must be a https url"
	ReasonFormat     = "not in the right form"
	ReasonBucketName = "not a bucket name"
	ReasonNoBucket   = "fill in a bucket"
	ReasonSameBucket = "must be another bucket"
	ReasonInUse      = "in use"
)

// ProviderFieldError is an adapter's no to one of its fields.
type ProviderFieldError struct{ Key, Reason string }

func (e *ProviderFieldError) Error() string { return e.Key + ": " + e.Reason }

// StorageRoutes says which account holds what; empty is this server alone.
type StorageRoutes struct {
	Images  string `json:"images"`
	Backups string `json:"backups"`
}

// ProviderField is one thing the admin fills in to connect a provider.
type ProviderField struct {
	Key string
	// Secret is stored encrypted and never shown again.
	Secret   bool
	Required bool
	// Options are the values allowed; empty for free text.
	Options []string
	Default string
	// Rebinds: another value means another account, so the secrets must be
	// given again.
	Rebinds bool
}

// ProviderSpec is what a provider needs and can do.
type ProviderSpec struct {
	ID   string
	Name string
	Kind string
	// Sandbox is built in: nothing to fill in, development only.
	Sandbox bool
	Fields  []ProviderField
	// Groups are the PaymentKinds, ServiceGroups or StorageUses it can be chosen for.
	Groups []string
	// Hosted: its own page can ask the shopper how to pay.
	Hosted bool
}

// Where a provider's settings come from.
const (
	ProviderFromEnv       = "env"
	ProviderFromDashboard = "dashboard"
)

// ProviderState is a provider as the dashboard shows it: no secret is in it.
type ProviderState struct {
	Spec       ProviderSpec
	Configured bool
	// Unreadable: the saved keys were encrypted with another SETTINGS_SECRET.
	Unreadable bool
	Source     string
	Values     map[string]string
	// Hints are the last characters of the secrets that are set.
	Hints         map[string]string
	KeysUpdatedAt *time.Time
	WebhookURL    string
	// UsedFor are the groups that go to it now.
	UsedFor []string
}

// ProviderInput changes a provider: a secret left out is kept, an empty one removed.
type ProviderInput struct {
	Values  map[string]string
	Secrets map[string]string
}

// PaymentRoutes says who takes each kind of payment.
type PaymentRoutes struct {
	// Hosted names the gateway whose own page asks how to pay; the rest is then unused.
	Hosted string `json:"hosted"`
	// Routes maps a payment kind to a gateway; a kind left out is off.
	Routes map[string]string `json:"routes"`
	// Methods are the ones on offer, "gateway:code"; nil offers all.
	Methods []string `json:"methods"`
}

// ShippingRoutes maps a service group to a carrier; a group left out is off.
type ShippingRoutes struct {
	Routes map[string]string `json:"routes"`
}

// Qualified names something of a provider: a payment method or a courier.
func Qualified(provider, code string) string { return provider + ":" + code }

// CutQualified splits it; provider is empty for a bare code.
func CutQualified(s string) (provider, code string) {
	if p, c, ok := strings.Cut(s, ":"); ok {
		return p, c
	}
	return "", s
}
