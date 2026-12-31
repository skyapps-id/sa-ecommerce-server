package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// InventoryUsecase is the admin's stock module (RFC 0010): stock per
// warehouse, the stock card, batches, warehouses and units.
type InventoryUsecase interface {
	Stock(ctx context.Context, f entity.StockFilter) (*entity.StockList, error)
	Ledger(ctx context.Context, f entity.LedgerFilter) (*entity.Ledger, error)
	Batches(ctx context.Context, variantID string) ([]entity.BatchRow, error)

	// Warehouses lists those of the chosen branch, or with all of every branch
	// the admin reaches: a transfer needs both ends.
	Warehouses(ctx context.Context, all bool) ([]entity.Warehouse, error)
	// SaveWarehouse creates (id "") or updates branch, code, name and address.
	// The first of a branch ships its online orders.
	SaveWarehouse(ctx context.Context, id string, in entity.Warehouse) (*entity.Warehouse, error)
	SetWarehouseActive(ctx context.Context, id string, active bool) (*entity.Warehouse, error)
	// SetOnlineWarehouse makes id the warehouse its branch ships online orders from.
	SetOnlineWarehouse(ctx context.Context, id string) (*entity.Warehouse, error)

	Units(ctx context.Context) ([]entity.Unit, error)
	// SaveUnit creates (id "") or updates a unit.
	SaveUnit(ctx context.Context, id string, in entity.Unit) (*entity.Unit, error)
}

// StockDocUsecase keeps the stock documents (RFC 0010 §9). actor is the
// signed-in admin.
type StockDocUsecase interface {
	ListAdjustments(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	GetAdjustment(ctx context.Context, id string) (*entity.StockAdjustment, error)
	// SaveAdjustment creates (id "") or replaces a draft.
	SaveAdjustment(ctx context.Context, actor, id string, in entity.AdjustmentInput) (*entity.StockAdjustment, error)
	PostAdjustment(ctx context.Context, actor, id string) (*entity.StockAdjustment, error)
	CancelAdjustment(ctx context.Context, id string) (*entity.StockAdjustment, error)
	DeleteAdjustment(ctx context.Context, id string) error
	// QuickAdjust makes and posts a one-line adjustment (the product's "Atur stok").
	QuickAdjust(ctx context.Context, actor, warehouseID string, line entity.StockLineInput) (*entity.StockAdjustment, error)

	// ImportAdjustment makes a draft from a CSV file, ImportOpname fills the
	// draft id or a new one (RFC 0024); without commit nothing is saved.
	AdjustmentImportTemplate() entity.ImportTemplate
	ImportAdjustment(ctx context.Context, actor string, in entity.AdjustmentInput, data []byte, commit bool) (*entity.ImportResult, error)
	OpnameImportTemplate(ctx context.Context, id string) (entity.ImportTemplate, error)
	ImportOpname(ctx context.Context, actor, id string, in entity.OpnameInput, data []byte, commit bool) (*entity.ImportResult, error)

	ListOpnames(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	GetOpname(ctx context.Context, id string) (*entity.StockOpname, error)
	CreateOpname(ctx context.Context, actor string, in entity.OpnameInput) (*entity.StockOpname, error)
	// CountOpname records counted quantities (system qty taken now) and removes lines.
	CountOpname(ctx context.Context, actor, id string, lines []entity.StockLineInput, remove []string) (*entity.StockOpname, error)
	// OpnameItems lists the items in scope, to pick what to count.
	OpnameItems(ctx context.Context, id, search string, uncountedOnly bool) ([]entity.OpnameItem, error)
	PostOpname(ctx context.Context, actor, id string) (*entity.StockOpname, error)
	CancelOpname(ctx context.Context, id string) (*entity.StockOpname, error)
	DeleteOpname(ctx context.Context, id string) error

	ListTransfers(ctx context.Context, f entity.StockDocFilter) (*entity.StockDocList, error)
	GetTransfer(ctx context.Context, id string) (*entity.StockTransfer, error)
	SaveTransfer(ctx context.Context, actor, id string, in entity.TransferInput) (*entity.StockTransfer, error)
	PostTransfer(ctx context.Context, actor, id string) (*entity.StockTransfer, error)
	CancelTransfer(ctx context.Context, id string) (*entity.StockTransfer, error)
	DeleteTransfer(ctx context.Context, id string) error
}
