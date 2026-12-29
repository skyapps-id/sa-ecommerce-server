package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// SalesStatuses are the statuses of an order that counts as a sale: paid and
// not cancelled. A paid order the admin cancels is refunded, so it drops out;
// so does a late payment on an expired order that could not be filled.
var SalesStatuses = []OrderStatus{OrderPaid, OrderProcessing, OrderShipped, OrderDelivered, OrderCompleted}

// SalesReportDays are the periods the dashboard offers.
var SalesReportDays = []int{7, 30, 90}

// TopProductsLimit is how many best sellers a sales report lists.
const TopProductsLimit = 5

// SalesTotals adds up sales: an order counts on the day it was paid (WIB).
type SalesTotals struct {
	// Revenue is what shoppers paid: items, shipping and discounts.
	Revenue decimal.Decimal
	Orders  int
	// Items is the number of units sold.
	Items int
}

// Add returns the sum of t and o.
func (t SalesTotals) Add(o SalesTotals) SalesTotals {
	return SalesTotals{Revenue: t.Revenue.Add(o.Revenue), Orders: t.Orders + o.Orders, Items: t.Items + o.Items}
}

// AverageOrder is the revenue per order, rounded to whole rupiah; 0 with no orders.
func (t SalesTotals) AverageOrder() decimal.Decimal {
	if t.Orders == 0 {
		return decimal.Zero
	}
	return t.Revenue.Div(decimal.NewFromInt(int64(t.Orders))).Round(0)
}

// SalesDay is one day's sales; Date is YYYY-MM-DD in WIB.
type SalesDay struct {
	Date string
	SalesTotals
}

// TopProduct is a best seller over a period, named as on its latest order.
type TopProduct struct {
	ProductID string
	Name      string
	Slug      string
	ImageURL  string
	Quantity  int
	Revenue   decimal.Decimal
}

// SalesReport is the dashboard's view of sales over the last Days days, today included.
type SalesReport struct {
	Days int
	// From and To bound the period: [From, To), midnight WIB.
	From, To  time.Time
	Today     SalesTotals
	Yesterday SalesTotals
	Period    SalesTotals
	// Previous is the same number of days just before the period.
	Previous SalesTotals
	// Daily has one row per day of the period, oldest first, days without sales included.
	Daily       []SalesDay
	TopProducts []TopProduct
}
