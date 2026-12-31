package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// VariantStockInfo is what the posting engine needs to know about a variant.
type VariantStockInfo struct {
	VariantID    string
	ProductID    string
	ProductName  string
	SKU          string
	VariantLabel string
	CostMethod   entity.CostMethod
	LotTracked   bool
	BaseUnitID   string
	IsActive     bool
}

// StockRepository is the posting engine's storage (RFC 0010 §3–4): stock
// cells, the ledger, FIFO layers, batches and order allocations. Every method
// runs in the caller's transaction.
type StockRepository interface {
	VariantInfo(ctx context.Context, tx *gorm.DB, variantIDs []string) (map[string]VariantStockInfo, error)
	// UnitFactor is how many base units unitID holds for the variant; ok is
	// false when the variant is not counted in that unit.
	UnitFactor(ctx context.Context, tx *gorm.DB, variantID, unitID string) (factor decimal.Decimal, allowDecimal, ok bool, err error)

	// EnsureCell creates an empty cell if missing.
	EnsureCell(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) error
	// LockPair makes postings of one lot-tracked variant × warehouse wait for each
	// other even while the pair has no cells to lock yet.
	LockPair(ctx context.Context, tx *gorm.DB, variantID, warehouseID string) error
	// LockCells locks every cell of variant × warehouse (all batches) FOR UPDATE.
	LockCells(ctx context.Context, tx *gorm.DB, variantID, warehouseID string) ([]entity.Balance, error)
	SaveCell(ctx context.Context, tx *gorm.DB, b *entity.Balance, at time.Time) error
	// OnHand reads one cell without locking (stock count snapshot).
	OnHand(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) (decimal.Decimal, error)

	CreateMovement(ctx context.Context, tx *gorm.DB, m *entity.Movement) error
	MovementsByIDs(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.Movement, error)
	MovementsByReference(ctx context.Context, tx *gorm.DB, refType, refID string) ([]entity.Movement, error)
	// HasMovements reports whether any variant of the product has moved.
	HasMovements(ctx context.Context, tx *gorm.DB, productID string) (bool, error)

	CreateLayer(ctx context.Context, tx *gorm.DB, l *entity.CostLayer) error
	// LockOpenLayers locks the open FIFO layers of one cell, oldest first.
	LockOpenLayers(ctx context.Context, tx *gorm.DB, variantID, warehouseID string, batchID *string) ([]entity.CostLayer, error)
	LockLayers(ctx context.Context, tx *gorm.DB, ids []string) ([]entity.CostLayer, error)
	SetLayerQty(ctx context.Context, tx *gorm.DB, id string, qty decimal.Decimal) error
	CreateConsumption(ctx context.Context, tx *gorm.DB, c *entity.LayerConsumption) error
	Consumptions(ctx context.Context, tx *gorm.DB, movementID string) ([]entity.LayerConsumption, error)

	CreateBatch(ctx context.Context, tx *gorm.DB, b *entity.Batch) error
	GetBatch(ctx context.Context, tx *gorm.DB, id string) (*entity.Batch, error)
	// FindBatchByCode looks a batch up by code (case-insensitive); nil when unknown.
	FindBatchByCode(ctx context.Context, tx *gorm.DB, variantID, code string) (*entity.Batch, error)

	// OnlineWarehouseID is the warehouse a branch ships online orders from; ""
	// is the head office.
	OnlineWarehouseID(ctx context.Context, tx *gorm.DB, branchID string) (string, error)
	SaveAllocations(ctx context.Context, tx *gorm.DB, a []entity.OrderAllocation) error
	// Allocations lists what the items of an order hold.
	Allocations(ctx context.Context, tx *gorm.DB, orderID string) ([]entity.OrderAllocation, error)
	DeleteAllocations(ctx context.Context, tx *gorm.DB, orderID string) error
	SetItemCogs(ctx context.Context, tx *gorm.DB, itemID string, cogs decimal.Decimal) error
}

// NumberingRepository issues document numbers (SA-POS RFC-003 Bagian 3).
type NumberingRepository interface {
	// Config reads one config and holds it until commit, so the format cannot
	// change while a number is being issued.
	Config(ctx context.Context, tx *gorm.DB, docType entity.DocType) (*entity.NumberConfig, error)
	// Next takes the next number of a counter: INSERT … ON CONFLICT DO UPDATE.
	Next(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string, start, increment int) (int, error)

	Configs(ctx context.Context, tx *gorm.DB) (map[entity.DocType]entity.NumberConfig, error)
	// LockConfig waits for every document being numbered and keeps new ones waiting.
	LockConfig(ctx context.Context, tx *gorm.DB, docType entity.DocType) (*entity.NumberConfig, error)
	SaveConfig(ctx context.Context, tx *gorm.DB, c *entity.NumberConfig) error
	// Last is the last number of a counter; nil when the period has none.
	Last(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string) (*int, error)
	SetLast(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string, last int) error
	// HighestUsed is the highest sequence on documents already numbered in this
	// format on day, 0 when there is none.
	HighestUsed(ctx context.Context, tx *gorm.DB, c *entity.NumberConfig, day time.Time) (int, error)
}
