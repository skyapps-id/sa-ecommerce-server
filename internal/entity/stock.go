package entity

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Stock follows the SA-POS model (RFC 0010): stock cells per variant ×
// warehouse × batch, a costed ledger written by one posting engine, average
// or FIFO cost per product, and numbered stock documents.

// ExpiryWarningDays marks batches that expire within this many days.
const ExpiryWarningDays = 90

type Unit struct {
	ID           string
	Code         string
	Name         string
	AllowDecimal bool
	IsActive     bool
	IsSystem     bool
	// InUse: a variant or a document uses the unit (read only).
	InUse     bool
	CreatedAt time.Time
}

// VariantUnit is a unit other than the base one, with how many base units it holds.
type VariantUnit struct {
	ID           string
	UnitID       string
	UnitCode     string
	UnitName     string
	AllowDecimal bool
	Factor       decimal.Decimal
}

type Warehouse struct {
	ID       string
	Code     string
	Name     string
	Address  string
	IsActive bool
	IsSystem bool
	// IsOnline: online orders ship from this warehouse; exactly one does.
	IsOnline bool
	// Read only.
	HasStock    bool
	HasMovement bool
	CreatedAt   time.Time
}

type CostMethod string

const (
	CostAverage CostMethod = "average"
	CostFIFO    CostMethod = "fifo"
)

func (m CostMethod) Valid() bool { return m == CostAverage || m == CostFIFO }

type Batch struct {
	ID           string
	VariantID    string
	BatchCode    string
	ExpiryDate   time.Time
	MfgDate      *time.Time
	ReceivedDate time.Time
}

// Expired: the batch may no longer be sold on businessDate.
func (b *Batch) Expired(businessDate time.Time) bool { return b.ExpiryDate.Before(businessDate) }

// Balance is one stock cell: variant × warehouse × batch.
type Balance struct {
	ID          string
	VariantID   string
	WarehouseID string
	BatchID     *string
	Batch       *Batch
	OnHand      decimal.Decimal
	Reserved    decimal.Decimal
	AvgCost     decimal.Decimal
}

func (b *Balance) Available() decimal.Decimal { return b.OnHand.Sub(b.Reserved) }

type MovementType string

const (
	MoveReceipt     MovementType = "receipt"
	MoveIssue       MovementType = "issue"
	MoveAdjustment  MovementType = "adjustment"
	MoveReturnIn    MovementType = "return_in"
	MoveReturnOut   MovementType = "return_out"
	MoveTransferIn  MovementType = "transfer_in"
	MoveTransferOut MovementType = "transfer_out"
	MoveReversal    MovementType = "reversal"
)

var MovementTypes = []MovementType{MoveReceipt, MoveIssue, MoveAdjustment, MoveReturnIn, MoveReturnOut,
	MoveTransferIn, MoveTransferOut, MoveReversal}

func (t MovementType) Valid() bool {
	for _, x := range MovementTypes {
		if x == t {
			return true
		}
	}
	return false
}

// Reference types of the documents that move stock.
const (
	RefOrder           = "order"
	RefStockAdjustment = "stock_adjustment"
	RefStockOpname     = "stock_opname"
	RefStockTransfer   = "stock_transfer"
)

// Movement is one ledger row. Qty and QtyBase are signed.
type Movement struct {
	ID              string
	OccurredAt      time.Time
	BusinessDate    time.Time
	MovementType    MovementType
	ReferenceType   string
	ReferenceID     string
	ReferenceNumber string
	ReferenceLineID *string
	VariantID       string
	WarehouseID     string
	BatchID         *string
	Qty             decimal.Decimal
	UnitID          string
	Factor          decimal.Decimal
	QtyBase         decimal.Decimal
	UnitCost        decimal.Decimal
	TotalCost       decimal.Decimal
	BalanceAfter    decimal.Decimal
	ReversalOfID    *string
	UserID          *string
	Notes           string
}

type CostLayer struct {
	ID                string
	VariantID         string
	WarehouseID       string
	BatchID           *string
	ReceiptMovementID string
	UnitCost          decimal.Decimal
	QtyRemaining      decimal.Decimal
	ReceivedAt        time.Time
}

// LayerConsumption records how much of a layer an outgoing movement used.
type LayerConsumption struct {
	MovementID string
	LayerID    string
	Qty        decimal.Decimal
	UnitCost   decimal.Decimal
}

// OrderAllocation is the stock one order item holds in one cell (RFC 0010 §7).
type OrderAllocation struct {
	ID          string
	OrderItemID string
	VariantID   string
	WarehouseID string
	BatchID     *string
	QtyBase     decimal.Decimal
}

// --- Stock documents --------------------------------------------------------

type DocStatus string

const (
	DocDraft     DocStatus = "draft"
	DocPosted    DocStatus = "posted"
	DocCancelled DocStatus = "cancelled"
)

func (s DocStatus) Valid() bool { return s == DocDraft || s == DocPosted || s == DocCancelled }

type AdjustmentReason string

const (
	ReasonOpening AdjustmentReason = "opening"
	ReasonFound   AdjustmentReason = "found"
	ReasonLoss    AdjustmentReason = "loss"
	ReasonDamage  AdjustmentReason = "damage"
	ReasonScrap   AdjustmentReason = "scrap"
	ReasonExpiry  AdjustmentReason = "expiry"
)

// Positive reasons add stock; the others remove it.
func (r AdjustmentReason) Positive() bool { return r == ReasonOpening || r == ReasonFound }

func (r AdjustmentReason) Valid() bool {
	switch r {
	case ReasonOpening, ReasonFound, ReasonLoss, ReasonDamage, ReasonScrap, ReasonExpiry:
		return true
	}
	return false
}

// DocLineItem is the product side of a document line, for display.
type DocLineItem struct {
	ProductID    string
	ProductName  string
	SKU          string
	VariantLabel string
	UnitCode     string
	BatchCode    string
	ExpiryDate   *time.Time
	LotTracked   bool
}

// StockLineInput is one line of a stock document as entered: qty in the
// line's unit; a lot-tracked product names a batch, or a new batch code with
// its expiry for incoming stock.
type StockLineInput struct {
	VariantID  string
	UnitID     string
	BatchID    *string
	BatchCode  string
	ExpiryDate *time.Time
	Qty        decimal.Decimal
	// UnitCost per unit of the line, for incoming stock; nil = the cell's average.
	UnitCost *decimal.Decimal
	Reason   AdjustmentReason
	Notes    string
}

type AdjustmentLine struct {
	ID         string
	LineNumber int
	VariantID  string
	BatchID    *string
	UnitID     string
	Factor     decimal.Decimal
	Reason     AdjustmentReason
	Qty        decimal.Decimal // signed, in the line's unit
	UnitCost   *decimal.Decimal
	Notes      string
	Item       DocLineItem
}

type StockAdjustment struct {
	ID           string
	Number       *string
	WarehouseID  string
	Warehouse    string
	BusinessDate time.Time
	Status       DocStatus
	Notes        string
	CreatedBy    *string
	CreatedName  string
	PostedBy     *string
	PostedName   string
	PostedAt     *time.Time
	CreatedAt    time.Time
	Lines        []AdjustmentLine
}

type AdjustmentInput struct {
	WarehouseID  string
	BusinessDate *time.Time
	Notes        string
	Lines        []StockLineInput
}

type OpnameScope string

const (
	ScopeAll      OpnameScope = "all"
	ScopeCategory OpnameScope = "category"
	ScopeItems    OpnameScope = "items"
)

type OpnameLine struct {
	ID         string
	VariantID  string
	BatchID    *string
	UnitID     string
	Factor     decimal.Decimal
	SystemQty  decimal.Decimal // base units, when counted
	CountedQty decimal.Decimal // base units
	CountedAt  time.Time
	CountedBy  *string
	UnitCost   *decimal.Decimal
	Item       DocLineItem
}

func (l *OpnameLine) Diff() decimal.Decimal { return l.CountedQty.Sub(l.SystemQty) }

type StockOpname struct {
	ID           string
	Number       *string
	WarehouseID  string
	Warehouse    string
	BusinessDate time.Time
	Scope        OpnameScope
	CategoryID   *string
	CategoryName string
	Status       DocStatus
	Notes        string
	CreatedBy    *string
	CreatedName  string
	PostedBy     *string
	PostedName   string
	PostedAt     *time.Time
	CreatedAt    time.Time
	Lines        []OpnameLine
}

type OpnameInput struct {
	WarehouseID  string
	BusinessDate *time.Time
	Scope        OpnameScope
	CategoryID   *string
	Notes        string
}

// OpnameItem is an item in an opname's scope, counted or not.
type OpnameItem struct {
	VariantID    string
	ProductName  string
	SKU          string
	VariantLabel string
	UnitID       string
	UnitCode     string
	LotTracked   bool
	OnHand       decimal.Decimal
	Counted      bool
}

type TransferLine struct {
	ID         string
	LineNumber int
	VariantID  string
	BatchID    *string
	UnitID     string
	Factor     decimal.Decimal
	Qty        decimal.Decimal
	UnitCost   *decimal.Decimal
	Item       DocLineItem
}

type StockTransfer struct {
	ID           string
	Number       *string
	SourceID     string
	Source       string
	DestID       string
	Dest         string
	BusinessDate time.Time
	Status       DocStatus
	Notes        string
	CreatedBy    *string
	CreatedName  string
	PostedBy     *string
	PostedName   string
	PostedAt     *time.Time
	CreatedAt    time.Time
	Lines        []TransferLine
}

type TransferInput struct {
	SourceID     string
	DestID       string
	BusinessDate *time.Time
	Notes        string
	Lines        []StockLineInput
}

// StockDocFilter lists one kind of stock document.
type StockDocFilter struct {
	Status      DocStatus
	WarehouseID string
	// Search matches the number or the notes.
	Search string
	Page   int
	Limit  int
}

// StockDocSummary is one row of a stock document list.
type StockDocSummary struct {
	ID           string
	Number       *string
	Warehouse    string
	Dest         string
	BusinessDate time.Time
	Status       DocStatus
	Notes        string
	Lines        int
	CreatedName  string
	CreatedAt    time.Time
	PostedAt     *time.Time
}

type StockDocList struct {
	Items   []StockDocSummary
	HasMore bool
}

// --- Numbering (SA-POS RFC-003 Bagian 3) ---------------------------------------

type DocType string

const (
	DocStockAdjustment DocType = "STOCK_ADJUSTMENT"
	DocStockOpname     DocType = "STOCK_OPNAME"
	DocStockTransfer   DocType = "STOCK_TRANSFER"
)

type NumberConfig struct {
	DocType     DocType
	Prefix      string
	Format      string
	Padding     int
	StartNumber int
	IncrementBy int
	ResetPeriod string
}

// PeriodKey is the counter a number is taken from: a new period restarts it.
func (c *NumberConfig) PeriodKey(day time.Time) string {
	switch c.ResetPeriod {
	case "daily":
		return day.Format("2006-01-02")
	case "monthly":
		return day.Format("2006-01")
	case "never":
		return "ALL"
	default:
		return day.Format("2006")
	}
}

// FormatNumber renders seq on day: "ADJ-2026-00001".
func (c *NumberConfig) FormatNumber(seq int, day time.Time) string {
	r := strings.NewReplacer(
		"{PREFIX}", c.Prefix,
		"{YYYY}", day.Format("2006"),
		"{YY}", day.Format("06"),
		"{MM}", day.Format("01"),
		"{DD}", day.Format("02"),
		"{SEQ}", fmt.Sprintf("%0*d", c.Padding, seq),
	)
	return r.Replace(c.Format)
}

// --- Stock list & ledger ------------------------------------------------------

// StockLevel filters the stock list by what can still be sold.
type StockLevel string

const (
	// StockLevelLow: available above 0 up to the product's minimum (default LowStockThreshold).
	StockLevelLow StockLevel = "low"
	// StockLevelOut: nothing available.
	StockLevelOut StockLevel = "out"
	// StockLevelIn: something on hand, reserved or not.
	StockLevelIn StockLevel = "in"
)

func (l StockLevel) Valid() bool {
	return l == StockLevelLow || l == StockLevelOut || l == StockLevelIn
}

type StockSort string

const (
	StockSortName      StockSort = "name"
	StockSortAvailable StockSort = "available"
	StockSortValue     StockSort = "value"
)

func (s StockSort) Valid() bool {
	return s == StockSortName || s == StockSortAvailable || s == StockSortValue
}

type StockFilter struct {
	// Search matches product name or SKU.
	Search string
	// WarehouseIDs sums the stock of these warehouses; empty sums all.
	WarehouseIDs []string
	CategoryID   string
	// Levels keeps variants on any of these levels; empty keeps all.
	Levels []StockLevel
	// Expiring keeps variants with a batch expiring within ExpiryWarningDays (or expired).
	Expiring bool
	Sort     StockSort
	Page     int
	Limit    int
}

// StockRow is one variant in the stock list, summed over the chosen warehouses.
type StockRow struct {
	VariantID     string
	SKU           string
	Barcode       string
	VariantLabel  string
	IsActive      bool
	ProductID     string
	ProductName   string
	ProductStatus ProductStatus
	ImageURL      *string
	UnitCode      string
	// OtherUnits are the codes of the variant's other units, smallest first.
	OtherUnits []string
	Price      decimal.Decimal
	// LastPurchaseCost is per base unit before VAT; nil before any purchase.
	LastPurchaseCost *decimal.Decimal
	LotTracked       bool
	CostMethod       CostMethod
	MinStock         decimal.Decimal
	OnHand           decimal.Decimal
	Reserved         decimal.Decimal
	Value            decimal.Decimal
	NearestExpiry    *time.Time
}

func (r StockRow) Available() decimal.Decimal { return r.OnHand.Sub(r.Reserved) }

// AvgCost is the value per base unit on hand.
func (r StockRow) AvgCost() decimal.Decimal {
	if r.OnHand.Sign() <= 0 {
		return decimal.Zero
	}
	return r.Value.Div(r.OnHand).Round(4)
}

type StockList struct {
	Items   []StockRow
	HasMore bool
	// TotalValue is all stock in the chosen warehouses, whatever else is filtered.
	TotalValue decimal.Decimal
}

type LedgerFilter struct {
	VariantID   string
	WarehouseID string
	Type        MovementType
	// Search matches product name, SKU, document number or notes.
	Search string
	From   *time.Time
	To     *time.Time
	Page   int
	Limit  int
}

// LedgerRow is a movement with what it moved, for the stock card.
type LedgerRow struct {
	Movement
	WarehouseName string
	BatchCode     string
	UnitCode      string
	UserName      string
	SKU           string
	VariantLabel  string
	ProductID     string
	ProductName   string
}

type Ledger struct {
	Items   []LedgerRow
	HasMore bool
}

// BatchRow is a batch with its stock in one warehouse.
type BatchRow struct {
	Batch
	WarehouseID   string
	WarehouseName string
	OnHand        decimal.Decimal
	Reserved      decimal.Decimal
}
