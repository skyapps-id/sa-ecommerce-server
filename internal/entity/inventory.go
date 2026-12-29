package entity

// StockLevel filters the stock list by what can still be sold.
type StockLevel string

const (
	StockLevelAll StockLevel = ""
	// StockLevelLow: available from 1 up to LowStockThreshold.
	StockLevelLow StockLevel = "low"
	// StockLevelOut: nothing available.
	StockLevelOut StockLevel = "out"
)

func (l StockLevel) Valid() bool {
	return l == StockLevelAll || l == StockLevelLow || l == StockLevelOut
}

// StockSort orders the stock list.
type StockSort string

const (
	// StockSortName groups variants by product name, in the product's order.
	StockSortName StockSort = "name"
	// StockSortAvailable puts the least available first.
	StockSortAvailable StockSort = "available"
)

// StockReasons are every ledger reason, for filtering.
var StockReasons = []string{
	StockReasonInitial, StockReasonAdjustment,
	StockReasonOrderReserve, StockReasonOrderCommit, StockReasonOrderRelease, StockReasonOrderRestock,
}

type StockFilter struct {
	// Search matches product name or SKU.
	Search string
	Level  StockLevel
	Sort   StockSort
	Page   int
	Limit  int
}

// StockItem is one variant in the stock list.
type StockItem struct {
	VariantID string
	SKU       string
	// VariantLabel joins option values in the product's option order, e.g. "M / Merah".
	VariantLabel  string
	IsActive      bool
	StockOnHand   int
	StockReserved int
	ProductID     string
	ProductName   string
	ProductStatus ProductStatus
	ImageURL      *string
}

func (s StockItem) Available() int { return s.StockOnHand - s.StockReserved }

// StockCounts counts variants per level, whatever the level filter.
type StockCounts struct {
	All int
	Low int
	Out int
}

type StockList struct {
	Items   []StockItem
	HasMore bool
	Counts  StockCounts
}

type StockMovementFilter struct {
	Search string
	// Reason is one of StockReasons, or empty for all.
	Reason string
	Page   int
	Limit  int
}

// StockLedgerRow is a ledger row with the variant it moved.
type StockLedgerRow struct {
	StockMovement
	SKU          string
	VariantLabel string
	ProductID    string
	ProductName  string
}

type StockLedger struct {
	Items   []StockLedgerRow
	HasMore bool
}
