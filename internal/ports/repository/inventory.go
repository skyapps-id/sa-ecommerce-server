package repository

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// InventoryRepository reads stock for the admin and keeps warehouses and units.
type InventoryRepository interface {
	Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error)
	Ledger(ctx context.Context, f entity.LedgerFilter) (*entity.Ledger, error)
	Batches(ctx context.Context, variantID string) ([]entity.BatchRow, error)

	// Warehouses lists those of the chosen branch, or with all of every branch
	// the admin reaches.
	Warehouses(ctx context.Context, all bool) ([]entity.Warehouse, error)
	// Warehouse reads one; with tx it is locked FOR UPDATE.
	Warehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error)
	// UseWarehouse reads one for a document: it cannot be switched off until tx
	// ends, and any number of documents may use it at once.
	UseWarehouse(ctx context.Context, tx *gorm.DB, id string) (*entity.Warehouse, error)
	WarehouseCodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error)
	CreateWarehouse(ctx context.Context, tx *gorm.DB, w *entity.Warehouse) error
	UpdateWarehouse(ctx context.Context, tx *gorm.DB, w *entity.Warehouse) error
	SetWarehouseActive(ctx context.Context, tx *gorm.DB, id string, active bool) error
	// SetOnlineWarehouse makes id the only online warehouse of its branch.
	SetOnlineWarehouse(ctx context.Context, tx *gorm.DB, id string) error
	// WarehouseReserved reports whether orders still hold stock there.
	WarehouseReserved(ctx context.Context, tx *gorm.DB, id string) (bool, error)

	Units(ctx context.Context) ([]entity.Unit, error)
	Unit(ctx context.Context, tx *gorm.DB, id string) (*entity.Unit, error)
	UnitByCode(ctx context.Context, tx *gorm.DB, code string) (*entity.Unit, error)
	UnitCodeTaken(ctx context.Context, tx *gorm.DB, code, exceptID string) (bool, error)
	CreateUnit(ctx context.Context, tx *gorm.DB, u *entity.Unit) error
	UpdateUnit(ctx context.Context, tx *gorm.DB, u *entity.Unit) error
}

// StockDocRepository keeps the stock documents (RFC 0010 §9).
type StockDocRepository interface {
	ListAdjustments(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	// GetAdjustment loads the lines; lock takes the header FOR UPDATE.
	GetAdjustment(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockAdjustment, error)
	// SaveAdjustment writes the header and replaces the lines of a draft.
	SaveAdjustment(ctx context.Context, tx *gorm.DB, a *entity.StockAdjustment, create bool) error
	SetAdjustmentStatus(ctx context.Context, tx *gorm.DB, a *entity.StockAdjustment) error
	DeleteAdjustment(ctx context.Context, tx *gorm.DB, id string) error

	// ItemsByCode finds variants by exact SKU, or else barcode, keyed by the code asked for.
	ItemsByCode(ctx context.Context, tx *gorm.DB, codes []string) (map[string]entity.StockItem, error)

	ListOpnames(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	GetOpname(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockOpname, error)
	CreateOpname(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error
	UpdateOpname(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error
	UpsertOpnameLine(ctx context.Context, tx *gorm.DB, opnameID string, l *entity.OpnameLine) error
	DeleteOpnameLine(ctx context.Context, tx *gorm.DB, opnameID, lineID string) error
	SetOpnameStatus(ctx context.Context, tx *gorm.DB, o *entity.StockOpname) error
	DeleteOpname(ctx context.Context, tx *gorm.DB, id string) error
	// OpnameItems lists the variants in an opname's scope with their stock.
	OpnameItems(ctx context.Context, o *entity.StockOpname, search string, uncountedOnly bool, limit int) ([]entity.OpnameItem, error)

	ListTransfers(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	GetTransfer(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.StockTransfer, error)
	SaveTransfer(ctx context.Context, tx *gorm.DB, t *entity.StockTransfer, create bool) error
	SetTransferStatus(ctx context.Context, tx *gorm.DB, t *entity.StockTransfer) error
	DeleteTransfer(ctx context.Context, tx *gorm.DB, id string) error
}
