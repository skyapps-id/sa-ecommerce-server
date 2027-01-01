package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Sales made in a store (RFC 0029): a document of its own, next to online
// orders. It is paid in full when it is posted.

const (
	RefStoreSale       = "store_sale"
	RefStoreSaleReturn = "store_sale_return"

	DocStoreSale       DocType = "STORE_SALE"
	DocStoreSaleReturn DocType = "STORE_SALE_RETURN"
)

type StoreSaleStatus string

const (
	StoreSaleDraft     StoreSaleStatus = "draft"
	StoreSalePosted    StoreSaleStatus = "posted"
	StoreSaleCancelled StoreSaleStatus = "cancelled"
	StoreSaleVoided    StoreSaleStatus = "voided"
)

func (s StoreSaleStatus) Valid() bool {
	switch s {
	case StoreSaleDraft, StoreSalePosted, StoreSaleCancelled, StoreSaleVoided:
		return true
	}
	return false
}

// StorePayment is how a store sale is paid.
type StorePayment string

const (
	StorePayCash     StorePayment = "cash"
	StorePayTransfer StorePayment = "transfer"
	StorePayQRIS     StorePayment = "qris"
)

func (p StorePayment) Valid() bool {
	return p == StorePayCash || p == StorePayTransfer || p == StorePayQRIS
}

// Accepts is true when the money may go to an account of type t: notes go to a
// till, the rest to a bank or e-wallet.
func (p StorePayment) Accepts(t CashAccountType) bool {
	return (p == StorePayCash) == (t == CashTypeCash)
}

type StoreSaleLine struct {
	ID            string
	LineNumber    int
	VariantID     string
	UnitID        string
	Factor        decimal.Decimal
	Qty           decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscountKind  DiscountKind
	DiscountValue decimal.Decimal
	// NetAmount is after the line's discount, LineAmount also after its share
	// of the sale's.
	NetAmount  decimal.Decimal
	LineAmount decimal.Decimal
	CogsAmount decimal.Decimal
	// ReturnedQty is in the line's unit.
	ReturnedQty    decimal.Decimal
	ReturnedAmount decimal.Decimal
	Item           DocLineItem
}

// Refund is what bringing back qty of the line pays: its share of the price,
// and for the last of it all that is left.
func (l *StoreSaleLine) Refund(qty decimal.Decimal) decimal.Decimal {
	left := l.LineAmount.Sub(l.ReturnedAmount)
	if l.ReturnedQty.Add(qty).GreaterThanOrEqual(l.Qty) {
		return left
	}
	return decimal.Min(left, l.LineAmount.Mul(qty).Div(l.Qty).Round(0))
}

type StoreSale struct {
	ID     string
	Number *string
	// BranchID follows the warehouse.
	BranchID      string
	Branch        string
	WarehouseID   string
	Warehouse     string
	BusinessDate  time.Time
	SoldAt        *time.Time
	Status        StoreSaleStatus
	BuyerName     string
	BuyerPhone    string
	DiscountKind  DiscountKind
	DiscountValue decimal.Decimal
	// GoodsAmount is before any discount; DiscountAmount is the lines' and the sale's.
	GoodsAmount    decimal.Decimal
	DiscountAmount decimal.Decimal
	TotalAmount    decimal.Decimal
	CogsAmount     decimal.Decimal
	ReturnedAmount decimal.Decimal
	PaymentMethod  StorePayment
	CashAccountID  string
	CashAccount    string
	// ReceivedAmount is the cash handed over, if it was entered.
	ReceivedAmount *decimal.Decimal
	Notes          string
	CreatedBy      *string
	CreatedName    string
	PostedBy       *string
	PostedName     string
	PostedAt       *time.Time
	VoidedBy       *string
	VoidedName     string
	VoidedAt       *time.Time
	VoidReason     string
	CreatedAt      time.Time
	Lines          []StoreSaleLine
	Returns        []StoreSaleReturn
}

// Change is what the buyer gets back from the cash handed over.
func (s *StoreSale) Change() decimal.Decimal {
	if s.ReceivedAmount == nil {
		return decimal.Zero
	}
	return s.ReceivedAmount.Sub(s.TotalAmount)
}

type StoreSaleLineInput struct {
	VariantID     string
	UnitID        string
	Qty           decimal.Decimal
	UnitPrice     decimal.Decimal
	DiscountKind  DiscountKind
	DiscountValue decimal.Decimal
}

type StoreSaleInput struct {
	WarehouseID    string
	BusinessDate   *time.Time
	BuyerName      string
	BuyerPhone     string
	DiscountKind   DiscountKind
	DiscountValue  decimal.Decimal
	PaymentMethod  StorePayment
	CashAccountID  string
	ReceivedAmount *decimal.Decimal
	Notes          string
	Lines          []StoreSaleLineInput
}

type StoreSaleFilter struct {
	// Statuses and Methods keep sales of any of these; empty keeps all.
	Statuses []StoreSaleStatus
	Methods  []StorePayment
	From, To *time.Time
	Search   string
	Page     int
	Limit    int
}

type StoreSaleSummary struct {
	ID             string
	Number         *string
	Branch         string
	BusinessDate   time.Time
	BuyerName      string
	Status         StoreSaleStatus
	PaymentMethod  StorePayment
	TotalAmount    decimal.Decimal
	ReturnedAmount decimal.Decimal
	Lines          int
	CreatedName    string
	CreatedAt      time.Time
}

type StoreSaleList struct {
	Items   []StoreSaleSummary
	HasMore bool
}

// StoreSaleReturn is part of a sale brought back; its money is paid out at once.
type StoreSaleReturn struct {
	ID               string
	ClientID         string
	Number           string
	StoreSaleID      string
	WarehouseID      string
	BusinessDate     time.Time
	CashAccountID    string
	CashAccount      string
	TotalAmount      decimal.Decimal
	CogsAmount       decimal.Decimal
	WrittenOffAmount decimal.Decimal
	Reason           string
	CreatedBy        *string
	CreatedName      string
	CreatedAt        time.Time
	Lines            []StoreSaleReturnLine
}

type StoreSaleReturnLine struct {
	ID         string
	LineNumber int
	SaleLineID string
	Qty        decimal.Decimal
	// Restock: fit to sell again, so it goes back to the stock.
	Restock    bool
	LineAmount decimal.Decimal
	CogsAmount decimal.Decimal
}

type StoreSaleReturnLineInput struct {
	SaleLineID string
	Qty        decimal.Decimal
	Restock    bool
}

type StoreSaleReturnInput struct {
	// ClientID makes a repeated request give one return.
	ClientID      string
	CashAccountID string
	Reason        string
	Lines         []StoreSaleReturnLineInput
}

// StoreItem is a variant as the store sale form offers it; it has no cost, as
// not everyone who sells may see that.
type StoreItem struct {
	StockRow
	// Units are what it is counted in, the base unit first.
	Units []VariantUnit
}
