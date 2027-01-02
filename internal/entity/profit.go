package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Reports over a period (RFC 0014).

// MaxReportDays bounds a report's period: a full leap year.
const MaxReportDays = 366

// ReportSupplierLimit is how many suppliers the purchase report lists.
const ReportSupplierLimit = 100

// Period is a range of business dates (midnight UTC, RFC 0010 §3), both included.
type Period struct {
	From, To time.Time
}

func (p Period) Days() int { return int(p.To.Sub(p.From).Hours()/24) + 1 }

// Before is the period of the same length that ends the day before p.
func (p Period) Before() Period {
	return Period{From: p.From.AddDate(0, 0, -p.Days()), To: p.From.AddDate(0, 0, -1)}
}

// ProfitFigures is one period's profit and loss. Amounts are as they are
// booked: a loss in ReturnDifference, StockDifference or CashDifference is negative.
type ProfitFigures struct {
	// Orders paid in the period and not cancelled (SalesStatuses).
	Orders int
	// UncostedOrders of those have an item without a cost, so COGS is too low.
	UncostedOrders int
	// Goods is what the items cost the shoppers, before order discounts and without shipping.
	Goods    decimal.Decimal
	Discount decimal.Decimal
	// OutputTax is the VAT inside the prices, when the store is PKP; it is not income.
	OutputTax decimal.Decimal
	COGS      decimal.Decimal
	// ReturnDifference is what suppliers gave back for returned goods less their cost.
	ReturnDifference decimal.Decimal
	// Shipping is what shoppers paid for delivery.
	Shipping    decimal.Decimal
	OtherIncome decimal.Decimal
	// StockDifference is stock lost, damaged or expired, what opnames found over
	// or short, and goods that did not come back from cancelled orders.
	StockDifference decimal.Decimal
	// CashDifference is what cash counts found over or short.
	CashDifference decimal.Decimal
	// Expenses are per category, biggest first; the gateway's fees are one of them.
	Expenses []ExpenseTotal
}

type ExpenseTotal struct {
	CategoryID string
	Name       string
	// SystemKey is empty for the admin's own categories.
	SystemKey string
	Amount    decimal.Decimal
}

// System keys of the expense categories the reports know.
const (
	ExpenseGatewayFee = "gateway_fee"
	// What marketplaces keep of an order (RFC 0031): affiliates and shipping
	// the store pays apart, the rest is their fee.
	ExpenseMarketplaceFee       = "marketplace_fee"
	ExpenseMarketplaceAffiliate = "marketplace_affiliate"
	ExpenseMarketplaceShipping  = "marketplace_shipping"
	ExpenseAds                  = "ads"
	ExpenseCourier              = "courier"
)

func (f *ProfitFigures) NetSales() decimal.Decimal {
	return f.Goods.Sub(f.Discount).Sub(f.OutputTax)
}

func (f *ProfitFigures) GrossProfit() decimal.Decimal {
	return f.NetSales().Sub(f.COGS).Add(f.ReturnDifference)
}

func (f *ProfitFigures) TotalExpenses() decimal.Decimal {
	sum := decimal.Zero
	for _, e := range f.Expenses {
		sum = sum.Add(e.Amount)
	}
	return sum
}

func (f *ProfitFigures) NetProfit() decimal.Decimal {
	return f.GrossProfit().Add(f.Shipping).Add(f.OtherIncome).Add(f.StockDifference).Add(f.CashDifference).
		Sub(f.TotalExpenses())
}

type ProfitReport struct {
	Period Period
	Now    ProfitFigures
	// Previous is the period of the same length just before.
	PreviousPeriod Period
	Previous       ProfitFigures
	// TaxEnabled: the store is PKP now, so OutputTax is taken out.
	TaxEnabled bool
}

// StockValueRow is the stock of one warehouse or category at its cost.
type StockValueRow struct {
	ID   string
	Name string
	// Parent is the parent category's name, if any.
	Parent string
	// Variants with stock on hand.
	Variants int
	Value    decimal.Decimal
}

// StockValueReport is the stock on hand now.
type StockValueReport struct {
	Total    decimal.Decimal
	Variants int
	// Uncosted variants have stock but no cost, so they count as 0.
	Uncosted   int
	Warehouses []StockValueRow
	Categories []StockValueRow
}

type PurchaseTotals struct {
	Invoices int
	Subtotal decimal.Decimal
	Discount decimal.Decimal
	Shipping decimal.Decimal
	// Tax is the VAT on the invoices, inside Total.
	Tax    decimal.Decimal
	Total  decimal.Decimal
	Cash   decimal.Decimal
	Credit decimal.Decimal
	// Returns is the value of goods sent back in the period.
	Returns decimal.Decimal
}

// SupplierPurchases is one supplier's share; no ID for purchases without a supplier.
type SupplierPurchases struct {
	SupplierID string
	Supplier   string
	Invoices   int
	Total      decimal.Decimal
	Returns    decimal.Decimal
}

type PurchaseReport struct {
	Period Period
	PurchaseTotals
	// Suppliers are the biggest first, at most ReportSupplierLimit.
	Suppliers []SupplierPurchases
	// MoreSuppliers: some were left out; the totals include them.
	MoreSuppliers bool
}

// DebtAging splits unpaid invoices by how long they are overdue.
type DebtAging struct {
	NotDue decimal.Decimal
	To30   decimal.Decimal
	To60   decimal.Decimal
	To90   decimal.Decimal
	Over90 decimal.Decimal
}

func (a DebtAging) Total() decimal.Decimal {
	return a.NotDue.Add(a.To30).Add(a.To60).Add(a.To90).Add(a.Over90)
}

func (a DebtAging) Add(b DebtAging) DebtAging {
	return DebtAging{NotDue: a.NotDue.Add(b.NotDue), To30: a.To30.Add(b.To30), To60: a.To60.Add(b.To60),
		To90: a.To90.Add(b.To90), Over90: a.Over90.Add(b.Over90)}
}

type SupplierDebt struct {
	SupplierID string
	Supplier   string
	Invoices   int
	DebtAging
}

// PayableAgingReport is the supplier debt today.
type PayableAgingReport struct {
	Total     DebtAging
	Suppliers []SupplierDebt
}

// ChannelFees is what a payment method paid out and cost over a period.
type ChannelFees struct {
	ChannelID string
	// Provider is the gateway's code, such as doku.
	Provider string
	Channel  string
	// Received is the payments shoppers made in the period, paid out or not.
	Received       int
	ReceivedAmount decimal.Decimal
	// Waiting is what the gateway still holds now, less refunds.
	Waiting decimal.Decimal
	// Payments paid out; refunds taken off lower Gross but are not counted.
	Payments int
	Gross    decimal.Decimal
	// Fee is the channel's share of its payouts' fees, by amount.
	Fee decimal.Decimal
}

type GatewayFeeReport struct {
	Period   Period
	Received decimal.Decimal
	Gross    decimal.Decimal
	Fee      decimal.Decimal
	Waiting  decimal.Decimal
	// Channels are the most expensive first; their fees add up to Fee.
	Channels []ChannelFees
}
