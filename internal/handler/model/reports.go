package model

import (
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// PeriodResponse is a range of business dates, both included.
type PeriodResponse struct {
	From string `json:"from" example:"2026-12-01"`
	To   string `json:"to" example:"2026-12-29"`
}

func toPeriod(p entity.Period) PeriodResponse {
	return PeriodResponse{From: p.From.Format(dateLayout), To: p.To.Format(dateLayout)}
}

type ExpenseTotalResponse struct {
	CategoryID string `json:"category_id"`
	Name       string `json:"name" example:"Iklan & Promosi"`
	// SystemKey is empty for the admin's own categories.
	SystemKey string `json:"system_key" example:"ads"`
	Amount    string `json:"amount" example:"250000"`
}

// ProfitFiguresResponse adds up: net_sales = goods - discount - output_tax;
// gross_profit = net_sales - cogs + return_difference; net_profit =
// gross_profit + shipping + other_income + stock_difference + cash_difference - expenses.
type ProfitFiguresResponse struct {
	Orders int `json:"orders" example:"12"`
	// UncostedOrders have an item without a cost: cogs is too low.
	UncostedOrders int `json:"uncosted_orders" example:"0"`
	// Goods is before order discounts and without shipping.
	Goods    string `json:"goods" example:"1500000"`
	Discount string `json:"discount" example:"0"`
	// OutputTax is the VAT inside the prices; 0 unless the store is PKP.
	OutputTax string `json:"output_tax" example:"0"`
	NetSales  string `json:"net_sales" example:"1500000"`
	COGS      string `json:"cogs" example:"900000"`
	// ReturnDifference is what suppliers gave back for returned goods less their cost.
	ReturnDifference string `json:"return_difference" example:"0"`
	GrossProfit      string `json:"gross_profit" example:"600000"`
	// Shipping is what shoppers paid for delivery.
	Shipping    string `json:"shipping" example:"90000"`
	OtherIncome string `json:"other_income" example:"0"`
	// StockDifference is negative for stock lost, damaged or expired.
	StockDifference string `json:"stock_difference" example:"-15000"`
	// CashDifference is negative when cash counts came up short.
	CashDifference string `json:"cash_difference" example:"0"`
	Expenses       string `json:"expenses" example:"250000"`
	NetProfit      string `json:"net_profit" example:"425000"`
	// ExpenseCategories are the biggest first.
	ExpenseCategories []ExpenseTotalResponse `json:"expense_categories"`
}

type ProfitReportResponse struct {
	Period PeriodResponse        `json:"period"`
	Now    ProfitFiguresResponse `json:"now"`
	// Previous is the period of the same length just before.
	PreviousPeriod PeriodResponse        `json:"previous_period"`
	Previous       ProfitFiguresResponse `json:"previous"`
	// TaxEnabled: the store is PKP, so output_tax is taken out.
	TaxEnabled bool `json:"tax_enabled"`
}

func toProfitFigures(f *entity.ProfitFigures) ProfitFiguresResponse {
	return ProfitFiguresResponse{
		Orders: f.Orders, UncostedOrders: f.UncostedOrders,
		Goods: money.String(f.Goods), Discount: money.String(f.Discount), OutputTax: money.String(f.OutputTax),
		NetSales: money.String(f.NetSales()), COGS: money.String(f.COGS),
		ReturnDifference: money.String(f.ReturnDifference), GrossProfit: money.String(f.GrossProfit()),
		Shipping: money.String(f.Shipping), OtherIncome: money.String(f.OtherIncome),
		StockDifference: money.String(f.StockDifference), CashDifference: money.String(f.CashDifference),
		Expenses: money.String(f.TotalExpenses()), NetProfit: money.String(f.NetProfit()),
		ExpenseCategories: Each(f.Expenses, func(e *entity.ExpenseTotal) ExpenseTotalResponse {
			return ExpenseTotalResponse{CategoryID: e.CategoryID, Name: e.Name, SystemKey: e.SystemKey,
				Amount: money.String(e.Amount)}
		}),
	}
}

func ToProfitReportResponse(r *entity.ProfitReport) ProfitReportResponse {
	return ProfitReportResponse{Period: toPeriod(r.Period), Now: toProfitFigures(&r.Now),
		PreviousPeriod: toPeriod(r.PreviousPeriod), Previous: toProfitFigures(&r.Previous), TaxEnabled: r.TaxEnabled}
}

type StockValueRowResponse struct {
	ID   string `json:"id"`
	Name string `json:"name" example:"Gudang Utama"`
	// Parent is the parent category; empty for warehouses and top categories.
	Parent string `json:"parent" example:""`
	// Variants with stock on hand.
	Variants int    `json:"variants" example:"34"`
	Value    string `json:"value" example:"1250000"`
}

type StockValueReportResponse struct {
	Total    string `json:"total" example:"1250000"`
	Variants int    `json:"variants" example:"34"`
	// Uncosted variants have stock but no cost, so they count as 0.
	Uncosted   int                     `json:"uncosted" example:"3"`
	Warehouses []StockValueRowResponse `json:"warehouses"`
	Categories []StockValueRowResponse `json:"categories"`
}

func toStockValueRow(r *entity.StockValueRow) StockValueRowResponse {
	return StockValueRowResponse{ID: r.ID, Name: r.Name, Parent: r.Parent, Variants: r.Variants, Value: money.String(r.Value)}
}

func ToStockValueReportResponse(r *entity.StockValueReport) StockValueReportResponse {
	return StockValueReportResponse{Total: money.String(r.Total), Variants: r.Variants, Uncosted: r.Uncosted,
		Warehouses: Each(r.Warehouses, toStockValueRow), Categories: Each(r.Categories, toStockValueRow)}
}

type SupplierPurchasesResponse struct {
	// SupplierID and Supplier are empty for purchases without a supplier.
	SupplierID string `json:"supplier_id"`
	Supplier   string `json:"supplier" example:"PT Sumber Makmur"`
	Invoices   int    `json:"invoices" example:"4"`
	Total      string `json:"total" example:"2400000"`
	Returns    string `json:"returns" example:"100000"`
}

type PurchaseReportResponse struct {
	Period   PeriodResponse `json:"period"`
	Invoices int            `json:"invoices" example:"9"`
	Subtotal string         `json:"subtotal" example:"5000000"`
	Discount string         `json:"discount" example:"0"`
	Shipping string         `json:"shipping" example:"50000"`
	// Tax is the VAT on the invoices, inside total.
	Tax    string `json:"tax" example:"550000"`
	Total  string `json:"total" example:"5600000"`
	Cash   string `json:"cash" example:"600000"`
	Credit string `json:"credit" example:"5000000"`
	// Returns is the value of goods sent back in the period.
	Returns string `json:"returns" example:"100000"`
	// Suppliers are the biggest first, at most 100.
	Suppliers     []SupplierPurchasesResponse `json:"suppliers"`
	MoreSuppliers bool                        `json:"more_suppliers"`
}

func ToPurchaseReportResponse(r *entity.PurchaseReport) PurchaseReportResponse {
	return PurchaseReportResponse{Period: toPeriod(r.Period), Invoices: r.Invoices,
		Subtotal: money.String(r.Subtotal), Discount: money.String(r.Discount), Shipping: money.String(r.Shipping),
		Tax: money.String(r.Tax), Total: money.String(r.Total), Cash: money.String(r.Cash),
		Credit: money.String(r.Credit), Returns: money.String(r.Returns), MoreSuppliers: r.MoreSuppliers,
		Suppliers: Each(r.Suppliers, func(s *entity.SupplierPurchases) SupplierPurchasesResponse {
			return SupplierPurchasesResponse{SupplierID: s.SupplierID, Supplier: s.Supplier, Invoices: s.Invoices,
				Total: money.String(s.Total), Returns: money.String(s.Returns)}
		})}
}

// DebtAgingResponse splits debt by days overdue.
type DebtAgingResponse struct {
	Total  string `json:"total" example:"1500000"`
	NotDue string `json:"not_due" example:"1000000"`
	To30   string `json:"to_30" example:"500000"`
	To60   string `json:"to_60" example:"0"`
	To90   string `json:"to_90" example:"0"`
	Over90 string `json:"over_90" example:"0"`
}

func toDebtAging(a entity.DebtAging) DebtAgingResponse {
	return DebtAgingResponse{Total: money.String(a.Total()), NotDue: money.String(a.NotDue), To30: money.String(a.To30),
		To60: money.String(a.To60), To90: money.String(a.To90), Over90: money.String(a.Over90)}
}

type SupplierDebtResponse struct {
	SupplierID string            `json:"supplier_id"`
	Supplier   string            `json:"supplier" example:"PT Sumber Makmur"`
	Invoices   int               `json:"invoices" example:"2"`
	Debt       DebtAgingResponse `json:"debt"`
}

type PayableAgingReportResponse struct {
	Total DebtAgingResponse `json:"total"`
	// Suppliers are the biggest debt first.
	Suppliers []SupplierDebtResponse `json:"suppliers"`
}

func ToPayableAgingReportResponse(r *entity.PayableAgingReport) PayableAgingReportResponse {
	return PayableAgingReportResponse{Total: toDebtAging(r.Total),
		Suppliers: Each(r.Suppliers, func(s *entity.SupplierDebt) SupplierDebtResponse {
			return SupplierDebtResponse{SupplierID: s.SupplierID, Supplier: s.Supplier, Invoices: s.Invoices,
				Debt: toDebtAging(s.DebtAging)}
		})}
}

type ChannelFeesResponse struct {
	ChannelID string `json:"channel_id"`
	// Provider is the gateway the money comes from.
	Provider string `json:"provider" example:"doku"`
	Channel  string `json:"channel" example:"QRIS (Doku)"`
	// Received is the payments shoppers made in the period, paid out or not.
	Received       int    `json:"received" example:"15"`
	ReceivedAmount string `json:"received_amount" example:"1800000"`
	// Waiting is what the gateway still holds now.
	Waiting string `json:"waiting" example:"300000"`
	// Payments paid out in the period.
	Payments int    `json:"payments" example:"12"`
	Gross    string `json:"gross" example:"1500000"`
	Fee      string `json:"fee" example:"10500"`
	Net      string `json:"net" example:"1489500"`
}

type GatewayFeeReportResponse struct {
	Period PeriodResponse `json:"period"`
	// Received is what shoppers paid in the period, paid out or not.
	Received string `json:"received" example:"1800000"`
	// Waiting is what the gateways still hold now.
	Waiting string `json:"waiting" example:"300000"`
	Gross   string `json:"gross" example:"1500000"`
	Fee     string `json:"fee" example:"10500"`
	Net     string `json:"net" example:"1489500"`
	// Channels are the most expensive first.
	Channels []ChannelFeesResponse `json:"channels"`
}

func ToGatewayFeeReportResponse(r *entity.GatewayFeeReport) GatewayFeeReportResponse {
	return GatewayFeeReportResponse{Period: toPeriod(r.Period), Gross: money.String(r.Gross), Fee: money.String(r.Fee),
		Net: money.String(r.Gross.Sub(r.Fee)), Received: money.String(r.Received), Waiting: money.String(r.Waiting),
		Channels: Each(r.Channels, func(c *entity.ChannelFees) ChannelFeesResponse {
			return ChannelFeesResponse{ChannelID: c.ChannelID, Provider: c.Provider, Channel: c.Channel,
				Received: c.Received, ReceivedAmount: money.String(c.ReceivedAmount), Waiting: money.String(c.Waiting), Payments: c.Payments,
				Gross: money.String(c.Gross), Fee: money.String(c.Fee), Net: money.String(c.Gross.Sub(c.Fee))}
		})}
}

type ReportColumnResponse struct {
	Key string `json:"key" example:"total"`
	// Type tells how to show the values; they are always sent as text.
	Type string `json:"type" enums:"text,date,datetime,period,int,qty,money,percent,rating,duration,order,status,provider,payout,cash_kind,channel,method,reason,settlement"`
}

type TableReportResponse struct {
	Code   string         `json:"code" example:"sales-by-product"`
	Period PeriodResponse `json:"period"`
	// Snapshot: as of now, so the period does not matter.
	Snapshot bool `json:"snapshot"`
	// AsOf: as of the last day of the period.
	AsOf bool `json:"as_of"`
	// Branched: it follows the chosen branch; else it is about the whole company.
	Branched bool `json:"branched"`
	// Grouped: the group parameter applies.
	Grouped bool `json:"grouped"`
	// Channeled: the channel parameter applies.
	Channeled bool                   `json:"channeled"`
	Group     string                 `json:"group" enums:"day,week,month"`
	Columns   []ReportColumnResponse `json:"columns"`
	Rows      []map[string]string    `json:"rows"`
	// Totals are over every page; only for columns that add up.
	Totals     map[string]string              `json:"totals"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToTableReportResponse(r *entity.TableReport) TableReportResponse {
	return TableReportResponse{Code: r.Code, Period: toPeriod(r.Period), Snapshot: r.Snapshot, AsOf: r.AsOf, Branched: r.Branched, Grouped: r.Grouped, Channeled: r.Channeled, Group: r.Group,
		Columns: Each(r.Columns, func(c *entity.ReportColumn) ReportColumnResponse {
			return ReportColumnResponse{Key: c.Key, Type: string(c.Type)}
		}), Rows: r.Rows, Totals: r.Totals,
		Pagination: response.NewHasMorePaginationMeta(r.Page, r.Limit, r.HasMore)}
}
