package repository

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

type InventoryRepository interface {
	// Stock lists variants with their stock; low counts as available in [1, lowAt].
	Stock(ctx context.Context, f entity.StockFilter, lowAt int) (*entity.StockList, error)
	// Movements pages the ledger of every variant newest first, each row with
	// its variant's stock right after it.
	Movements(ctx context.Context, f entity.StockMovementFilter) (*entity.StockLedger, error)
}
