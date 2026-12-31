package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// PaymentMethodChoice is a method some gateway has, on offer or not.
type PaymentMethodChoice struct {
	Provider string
	Kind     string
	Code     string
	Name     string
}

// ProviderTest is what a provider said to the keys.
type ProviderTest struct {
	OK bool
	// Reason is the provider's own text, when it refused.
	Reason string
}

// ProviderUsecase connects payment gateways and carriers from the dashboard
// (RFC 0022 §5). Changes apply at once.
type ProviderUsecase interface {
	// Load reads the settings again: another server may have changed them.
	Load(ctx context.Context) error
	// CanStoreKeys is false until SETTINGS_SECRET is set.
	CanStoreKeys() bool
	States() []entity.ProviderState
	Save(ctx context.Context, id string, in entity.ProviderInput) error
	// Test asks the provider whether the keys work, saving nothing.
	Test(ctx context.Context, id string, in entity.ProviderInput) (*ProviderTest, error)
	// Disconnect forgets the keys; refused while anything goes to the provider.
	Disconnect(ctx context.Context, id string) error
	PaymentRoutes() (entity.PaymentRoutes, []PaymentMethodChoice)
	SavePaymentRoutes(ctx context.Context, in entity.PaymentRoutes) error
	ShippingRoutes() entity.ShippingRoutes
	SaveShippingRoutes(ctx context.Context, in entity.ShippingRoutes) error
}

// StorageUsecase connects object storage from the dashboard (RFC 0026). A
// change is refused unless the account passes its check.
type StorageUsecase interface {
	Load(ctx context.Context) error
	CanStoreKeys() bool
	States() []entity.ProviderState
	Save(ctx context.Context, id string, in entity.ProviderInput) error
	Test(ctx context.Context, id string, in entity.ProviderInput) (*ProviderTest, error)
	// Disconnect forgets the keys. The files stay with the provider.
	Disconnect(ctx context.Context, id string) error
	StorageRoutes() entity.StorageRoutes
	// SaveStorageRoutes says where new files go; those there are stay put.
	SaveStorageRoutes(ctx context.Context, in entity.StorageRoutes) error
}
