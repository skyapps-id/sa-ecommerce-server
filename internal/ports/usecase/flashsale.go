package usecase

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// FlashSaleInput is a whole session as the admin saves it, items included.
type FlashSaleInput struct {
	Title    string
	StartsAt time.Time
	EndsAt   time.Time
	IsActive bool
	// Items in display order.
	Items []FlashSaleItemInput
}

type FlashSaleItemInput struct {
	VariantID  string
	FlashPrice decimal.Decimal
	Quota      int
	// PerCustomerLimit nil means no limit.
	PerCustomerLimit *int
}

type FlashSaleUsecase interface {
	// List returns recent sessions, latest start first, with their items.
	List(ctx context.Context) ([]entity.FlashSale, error)
	Get(ctx context.Context, id string) (*entity.FlashSale, error)
	Create(ctx context.Context, in FlashSaleInput) (*entity.FlashSale, error)
	// Update follows the locks of a started session (RFC 0009 §1).
	Update(ctx context.Context, id string, in FlashSaleInput) (*entity.FlashSale, error)
	// Delete refuses a session that has orders: switch it off instead.
	Delete(ctx context.Context, id string) error
	// Current is the live session, else the next one within a day; nil when
	// none. Items that cannot be bought are left out.
	Current(ctx context.Context) (*entity.FlashSale, error)
	// SearchVariants finds variants to add to a session.
	SearchVariants(ctx context.Context, query string) ([]entity.FlashVariant, error)
}
