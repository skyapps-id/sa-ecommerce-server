package entity

import (
	"slices"
	"time"
)

// ReportPageSize is how many rows of a table report one page shows.
const ReportPageSize = 50

// ReportExportLimit is how many rows a report gives at once for a file.
const ReportExportLimit = 50_000

// ReportColumnType tells a client how to show a column's values.
type ReportColumnType string

const (
	ColText     ReportColumnType = "text"
	ColDate     ReportColumnType = "date"     // yyyy-mm-dd
	ColDateTime ReportColumnType = "datetime" // RFC 3339
	ColPeriod   ReportColumnType = "period"   // first date of a day, week or month
	ColInt      ReportColumnType = "int"
	ColQty      ReportColumnType = "qty"
	ColMoney    ReportColumnType = "money"
	ColPercent  ReportColumnType = "percent"  // 12.5 is 12.5%
	ColRating   ReportColumnType = "rating"   // average stars, 1 to 5
	ColDuration ReportColumnType = "duration" // whole minutes
	ColOrder    ReportColumnType = "order"    // an order number
	ColStatus   ReportColumnType = "status"   // an order status
	ColProvider ReportColumnType = "provider" // a payment provider's code
	ColPayout   ReportColumnType = "payout"   // direct, waiting or paid_out
	// ColMethod is a payment method: a label, or cash, transfer, qris, credit or return.
	ColMethod   ReportColumnType = "method"
	ColChannel  ReportColumnType = "channel"   // online, store or store_return
	ColCashKind ReportColumnType = "cash_kind" // a cash book entry type
	ColReason   ReportColumnType = "reason"    // why stock was adjusted
	// ColSettlement is how a purchase return was settled.
	ColSettlement ReportColumnType = "settlement"
)

type ReportColumn struct {
	Key  string
	Type ReportColumnType
	// Total: the column adds up over all rows, see TableReport.Totals.
	Total bool
}

// ReportGroups are how a report by period can group its rows.
var ReportGroups = []string{"day", "week", "month"}

func ValidReportGroup(g string) bool { return slices.Contains(ReportGroups, g) }

// TableQuery is what a table report covers.
type TableQuery struct {
	Period Period
	Group  string
	// Channel only matters to reports that are Channeled.
	Channel SalesChannel
	Page    int
	// All ignores Page and gives every row, up to ReportExportLimit.
	All   bool
	Today time.Time
	// TaxRate is the VAT inside the prices, in percent; "0" unless the store is PKP.
	TaxRate string
	// Tiers are the loyalty tiers as JSON, see LoyaltyTier.
	Tiers string
}

// TableReport is a report that is one table. Values are text: numbers as
// decimals, empty when there is none.
type TableReport struct {
	Code   string
	Period Period
	// Snapshot: as of now, so Period does not matter.
	Snapshot bool
	// AsOf: as of the period's last day; its first does not matter.
	AsOf bool
	// Branched: it follows the chosen branch; else it is the whole company's.
	Branched bool
	Grouped  bool
	// Channeled: TableQuery.Channel applies.
	Channeled bool
	Group     string
	Columns   []ReportColumn
	Rows      []map[string]string
	// Totals are over every page, for the columns with Total.
	Totals  map[string]string
	Page    int
	Limit   int
	HasMore bool
}
