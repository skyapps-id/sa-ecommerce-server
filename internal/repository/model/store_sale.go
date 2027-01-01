package model

import (
	"time"

	"github.com/shopspring/decimal"
)

type StoreSale struct {
	// BranchID is set by a trigger, from the warehouse.
	BranchID       string `gorm:"->"`
	ID             string `gorm:"primaryKey"`
	Number         *string
	WarehouseID    string
	BusinessDate   time.Time
	SoldAt         *time.Time
	Status         string
	BuyerName      string
	BuyerPhone     string
	DiscountKind   string
	DiscountValue  decimal.Decimal
	GoodsAmount    decimal.Decimal
	DiscountAmount decimal.Decimal
	TotalAmount    decimal.Decimal
	CogsAmount     decimal.Decimal
	ReturnedAmount decimal.Decimal
	PaymentMethod  string
	CashAccountID  *string
	BuyerID        *string
	DueDate        *time.Time
	DownAmount     decimal.Decimal
	OwedAmount     decimal.Decimal
	ReceivedAmount *decimal.Decimal
	Notes          string
	CreatedBy      *string
	PostedBy       *string
	PostedAt       *time.Time
	VoidedBy       *string
	VoidedAt       *time.Time
	VoidReason     string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (StoreSale) TableName() string { return "store_sales" }

type StoreSaleLine struct {
	ID             string `gorm:"primaryKey"`
	StoreSaleID    string
	LineNumber     int
	VariantID      string
	UomID          string
	Factor         decimal.Decimal
	Qty            decimal.Decimal
	UnitPrice      decimal.Decimal
	DiscountKind   string
	DiscountValue  decimal.Decimal
	NetAmount      decimal.Decimal
	LineAmount     decimal.Decimal
	CogsAmount     decimal.Decimal
	ReturnedQty    decimal.Decimal
	ReturnedAmount decimal.Decimal
}

func (StoreSaleLine) TableName() string { return "store_sale_lines" }

type StoreSaleReturn struct {
	// BranchID is set by a trigger, from the warehouse.
	BranchID         string `gorm:"->"`
	ID               string `gorm:"primaryKey"`
	ClientID         string
	Number           string
	StoreSaleID      string
	WarehouseID      string
	BusinessDate     time.Time
	CashAccountID    *string
	TotalAmount      decimal.Decimal
	DebtAmount       decimal.Decimal
	CogsAmount       decimal.Decimal
	WrittenOffAmount decimal.Decimal
	Reason           string
	CreatedBy        *string
	CreatedAt        time.Time
}

func (StoreSaleReturn) TableName() string { return "store_sale_returns" }

type StoreSaleReturnLine struct {
	ID                string `gorm:"primaryKey"`
	StoreSaleReturnID string
	StoreSaleLineID   string
	LineNumber        int
	Qty               decimal.Decimal
	Restock           bool
	LineAmount        decimal.Decimal
	CogsAmount        decimal.Decimal
}

func (StoreSaleReturnLine) TableName() string { return "store_sale_return_lines" }

type StoreBuyer struct {
	ID          string `gorm:"primaryKey"`
	Name        string
	Phone       string
	Address     string
	Notes       string
	CreditLimit *decimal.Decimal
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (StoreBuyer) TableName() string { return "store_buyers" }

type ReceivablePayment struct {
	ID            string `gorm:"primaryKey"`
	ClientID      string
	Number        string
	BuyerID       string
	BranchID      string
	BusinessDate  time.Time
	Method        string
	CashAccountID string
	Amount        decimal.Decimal
	Reference     string
	Notes         string
	Status        string
	CreatedBy     *string
	CreatedAt     time.Time
	VoidedBy      *string
	VoidedAt      *time.Time
	VoidReason    string
}

func (ReceivablePayment) TableName() string { return "receivable_payments" }

type ReceivableAllocation struct {
	ReceivablePaymentID string `gorm:"primaryKey"`
	StoreSaleID         string `gorm:"primaryKey"`
	Amount              decimal.Decimal
}

func (ReceivableAllocation) TableName() string { return "receivable_allocations" }
