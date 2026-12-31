package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type Unit struct {
	ID           string `gorm:"primaryKey"`
	Code         string
	Name         string
	AllowDecimal bool
	IsActive     bool
	IsSystem     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	InUse        bool `gorm:"->;-:migration"`
}

func (Unit) TableName() string { return "units_of_measure" }

func (m *Unit) ToEntity() entity.Unit {
	return entity.Unit{ID: m.ID, Code: m.Code, Name: m.Name, AllowDecimal: m.AllowDecimal, IsActive: m.IsActive,
		IsSystem: m.IsSystem, InUse: m.InUse, CreatedAt: m.CreatedAt}
}

type VariantUnit struct {
	ID        string `gorm:"primaryKey"`
	VariantID string
	UomID     string
	Factor    decimal.Decimal
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (VariantUnit) TableName() string { return "product_variant_units" }

type Warehouse struct {
	ID          string `gorm:"primaryKey"`
	BranchID    string
	Code        string
	Name        string
	Address     string
	IsActive    bool
	IsSystem    bool
	IsOnline    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Branch      string `gorm:"->;-:migration"`
	HasStock    bool   `gorm:"->;-:migration"`
	HasMovement bool   `gorm:"->;-:migration"`
}

func (Warehouse) TableName() string { return "warehouses" }

func (m *Warehouse) ToEntity() entity.Warehouse {
	return entity.Warehouse{ID: m.ID, BranchID: m.BranchID, Branch: m.Branch, Code: m.Code, Name: m.Name, Address: m.Address, IsActive: m.IsActive,
		IsSystem: m.IsSystem, IsOnline: m.IsOnline, HasStock: m.HasStock, HasMovement: m.HasMovement, CreatedAt: m.CreatedAt}
}

type StockBatch struct {
	ID           string `gorm:"primaryKey"`
	VariantID    string
	BatchCode    string
	ExpiryDate   time.Time
	MfgDate      *time.Time
	ReceivedDate time.Time
	CreatedAt    time.Time
}

func (StockBatch) TableName() string { return "stock_batches" }

func (m *StockBatch) ToEntity() *entity.Batch {
	return &entity.Batch{ID: m.ID, VariantID: m.VariantID, BatchCode: m.BatchCode, ExpiryDate: m.ExpiryDate,
		MfgDate: m.MfgDate, ReceivedDate: m.ReceivedDate}
}

type StockBalance struct {
	ID             string `gorm:"primaryKey"`
	VariantID      string
	WarehouseID    string
	BatchID        *string
	QtyOnHand      decimal.Decimal
	QtyReserved    decimal.Decimal
	AvgCost        decimal.Decimal
	LastMovementAt *time.Time
	UpdatedAt      time.Time
	// Joined from stock_batches for FEFO.
	BatchCode  *string    `gorm:"->;-:migration"`
	ExpiryDate *time.Time `gorm:"->;-:migration"`
}

func (StockBalance) TableName() string { return "stock_balances" }

func (m *StockBalance) ToEntity() entity.Balance {
	b := entity.Balance{ID: m.ID, VariantID: m.VariantID, WarehouseID: m.WarehouseID, BatchID: m.BatchID,
		OnHand: m.QtyOnHand, Reserved: m.QtyReserved, AvgCost: m.AvgCost}
	if m.BatchID != nil && m.BatchCode != nil && m.ExpiryDate != nil {
		b.Batch = &entity.Batch{ID: *m.BatchID, VariantID: m.VariantID, BatchCode: *m.BatchCode, ExpiryDate: *m.ExpiryDate}
	}
	return b
}

type StockMovement struct {
	ID              string `gorm:"primaryKey"`
	OccurredAt      time.Time
	BusinessDate    time.Time
	MovementType    string
	ReferenceType   string
	ReferenceID     string
	ReferenceNumber string
	ReferenceLineID *string
	VariantID       string
	WarehouseID     string
	BatchID         *string
	Qty             decimal.Decimal
	UomID           string
	Factor          decimal.Decimal
	QtyBase         decimal.Decimal
	UnitCost        decimal.Decimal
	TotalCost       decimal.Decimal
	BalanceAfter    decimal.Decimal
	ReversalOfID    *string
	UserID          *string
	Notes           string
}

func (StockMovement) TableName() string { return "stock_movements" }

func (m *StockMovement) ToEntity() entity.Movement {
	return entity.Movement{ID: m.ID, OccurredAt: m.OccurredAt, BusinessDate: m.BusinessDate,
		MovementType: entity.MovementType(m.MovementType), ReferenceType: m.ReferenceType, ReferenceID: m.ReferenceID,
		ReferenceNumber: m.ReferenceNumber, ReferenceLineID: m.ReferenceLineID, VariantID: m.VariantID,
		WarehouseID: m.WarehouseID, BatchID: m.BatchID, Qty: m.Qty, UnitID: m.UomID, Factor: m.Factor,
		QtyBase: m.QtyBase, UnitCost: m.UnitCost, TotalCost: m.TotalCost, BalanceAfter: m.BalanceAfter,
		ReversalOfID: m.ReversalOfID, UserID: m.UserID, Notes: m.Notes}
}

func ToStockMovementModel(m *entity.Movement) *StockMovement {
	return &StockMovement{ID: m.ID, OccurredAt: m.OccurredAt, BusinessDate: m.BusinessDate,
		MovementType: string(m.MovementType), ReferenceType: m.ReferenceType, ReferenceID: m.ReferenceID,
		ReferenceNumber: m.ReferenceNumber, ReferenceLineID: m.ReferenceLineID, VariantID: m.VariantID,
		WarehouseID: m.WarehouseID, BatchID: m.BatchID, Qty: m.Qty, UomID: m.UnitID, Factor: m.Factor,
		QtyBase: m.QtyBase, UnitCost: m.UnitCost, TotalCost: m.TotalCost, BalanceAfter: m.BalanceAfter,
		ReversalOfID: m.ReversalOfID, UserID: m.UserID, Notes: m.Notes}
}

// LedgerRow is a movement joined with what it moved.
type LedgerRow struct {
	StockMovement
	WarehouseName string
	Branch        string
	BatchCode     string
	UnitCode      string
	UserName      string
	SKU           string `gorm:"column:sku"`
	VariantLabel  string
	ProductID     string
	ProductName   string
}

func (r *LedgerRow) ToEntity() entity.LedgerRow {
	return entity.LedgerRow{Movement: r.StockMovement.ToEntity(), WarehouseName: r.WarehouseName, Branch: r.Branch,
		BatchCode: r.BatchCode, UnitCode: r.UnitCode, UserName: r.UserName, SKU: r.SKU,
		VariantLabel: r.VariantLabel, ProductID: r.ProductID, ProductName: r.ProductName}
}

type StockCostLayer struct {
	ID                string `gorm:"primaryKey"`
	VariantID         string
	WarehouseID       string
	BatchID           *string
	ReceiptMovementID string
	UnitCost          decimal.Decimal
	QtyRemaining      decimal.Decimal
	ReceivedAt        time.Time
}

func (StockCostLayer) TableName() string { return "stock_cost_layers" }

func (m *StockCostLayer) ToEntity() entity.CostLayer {
	return entity.CostLayer{ID: m.ID, VariantID: m.VariantID, WarehouseID: m.WarehouseID, BatchID: m.BatchID,
		ReceiptMovementID: m.ReceiptMovementID, UnitCost: m.UnitCost, QtyRemaining: m.QtyRemaining, ReceivedAt: m.ReceivedAt}
}

type StockLayerConsumption struct {
	MovementID string `gorm:"primaryKey"`
	LayerID    string `gorm:"primaryKey"`
	Qty        decimal.Decimal
	UnitCost   decimal.Decimal
}

func (StockLayerConsumption) TableName() string { return "stock_layer_consumptions" }

type OrderItemAllocation struct {
	ID          string `gorm:"primaryKey"`
	OrderItemID string
	VariantID   string
	WarehouseID string
	BatchID     *string
	QtyBase     decimal.Decimal
}

func (OrderItemAllocation) TableName() string { return "order_item_allocations" }

type NumberConfig struct {
	DocType     string `gorm:"primaryKey"`
	Prefix      string
	Format      string
	Padding     int
	StartNumber int
	IncrementBy int
	ResetPeriod string
	UpdatedAt   time.Time
}

func (NumberConfig) TableName() string { return "document_number_configs" }

func (m *NumberConfig) ToEntity() *entity.NumberConfig {
	return &entity.NumberConfig{DocType: entity.DocType(m.DocType), Prefix: m.Prefix, Format: m.Format,
		Padding: m.Padding, StartNumber: m.StartNumber, IncrementBy: m.IncrementBy, ResetPeriod: m.ResetPeriod}
}

// --- Stock documents ---

type StockAdjustment struct {
	ID           string `gorm:"primaryKey"`
	Number       *string
	WarehouseID  string
	BusinessDate time.Time
	Status       string
	Notes        string
	CreatedBy    *string
	PostedBy     *string
	PostedAt     *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (StockAdjustment) TableName() string { return "stock_adjustments" }

type StockAdjustmentLine struct {
	ID                string `gorm:"primaryKey"`
	StockAdjustmentID string
	LineNumber        int
	VariantID         string
	BatchID           *string
	UomID             string
	Factor            decimal.Decimal
	Reason            string
	Qty               decimal.Decimal
	UnitCost          *decimal.Decimal
	Notes             string
}

func (StockAdjustmentLine) TableName() string { return "stock_adjustment_lines" }

type StockOpname struct {
	ID           string `gorm:"primaryKey"`
	Number       *string
	WarehouseID  string
	BusinessDate time.Time
	Scope        string
	CategoryID   *string
	Status       string
	Notes        string
	CreatedBy    *string
	PostedBy     *string
	PostedAt     *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (StockOpname) TableName() string { return "stock_opnames" }

type StockOpnameLine struct {
	ID            string `gorm:"primaryKey"`
	StockOpnameID string
	VariantID     string
	BatchID       *string
	UomID         string
	Factor        decimal.Decimal
	SystemQty     decimal.Decimal
	CountedQty    decimal.Decimal
	CountedAt     time.Time
	CountedBy     *string
	UnitCost      *decimal.Decimal
}

func (StockOpnameLine) TableName() string { return "stock_opname_lines" }

type StockTransfer struct {
	ID                string `gorm:"primaryKey"`
	Number            *string
	SourceWarehouseID string
	DestWarehouseID   string
	BusinessDate      time.Time
	Status            string
	Notes             string
	CreatedBy         *string
	PostedBy          *string
	PostedAt          *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (StockTransfer) TableName() string { return "stock_transfers" }

type StockTransferLine struct {
	ID              string `gorm:"primaryKey"`
	StockTransferID string
	LineNumber      int
	VariantID       string
	BatchID         *string
	UomID           string
	Factor          decimal.Decimal
	Qty             decimal.Decimal
	UnitCost        *decimal.Decimal
}

func (StockTransferLine) TableName() string { return "stock_transfer_lines" }

// DocLineRow is the item side of a document line, joined for display.
type DocLineRow struct {
	LineID       string
	ProductID    string
	ProductName  string
	SKU          string `gorm:"column:sku"`
	VariantLabel string
	UnitCode     string
	BatchCode    *string
	ExpiryDate   *time.Time
	LotTracked   bool
}

func (r *DocLineRow) ToEntity() entity.DocLineItem {
	it := entity.DocLineItem{ProductID: r.ProductID, ProductName: r.ProductName, SKU: r.SKU,
		VariantLabel: r.VariantLabel, UnitCode: r.UnitCode, ExpiryDate: r.ExpiryDate, LotTracked: r.LotTracked}
	if r.BatchCode != nil {
		it.BatchCode = *r.BatchCode
	}
	return it
}

// VariantLabelSQL joins a variant's option values in its product's option
// order ("M / Merah"); v is product_variants and p is products.
const VariantLabelSQL = `COALESCE((SELECT string_agg(v.options->>o.name, ' / ' ORDER BY o.ord)
    FROM jsonb_array_elements_text(p.option_names) WITH ORDINALITY AS o(name, ord)), '')`
