package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// InventoryUsecase is the admin's stock module: stock per variant and the
// ledger of every change. Changing stock stays with ProductUsecase.AdjustStock.
type InventoryUsecase interface {
	Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error)
	Movements(ctx context.Context, f entity.StockMovementFilter) (*entity.StockLedger, error)
}
