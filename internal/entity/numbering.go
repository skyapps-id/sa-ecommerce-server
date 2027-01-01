package entity

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// DocType is a document kind with its own number series (SA-POS RFC-003 Bagian 3).
type DocType string

const (
	DocStockAdjustment DocType = "STOCK_ADJUSTMENT"
	DocStockOpname     DocType = "STOCK_OPNAME"
	DocStockTransfer   DocType = "STOCK_TRANSFER"
	DocSalesInvoice    DocType = "SALES_INVOICE"
)

// DocTypes is every document type, in the order the settings page shows them.
var DocTypes = []DocType{
	DocSalesInvoice, DocDeliveryTrip, DocStoreSale, DocStoreSaleReturn, DocReceivablePayment,
	DocStockAdjustment, DocStockOpname, DocStockTransfer,
	DocPurchase, DocPurchaseReturn, DocSupplierPayment, DocSupplier,
	DocCashTx, DocClearingSettlement, DocBankReconciliation,
	DocJournal,
}

// Reset periods: when a counter starts over.
const (
	ResetDaily   = "daily"
	ResetMonthly = "monthly"
	ResetYearly  = "yearly"
	ResetNever   = "never"
)

const (
	maxPrefixLen   = 15
	maxFormatLen   = 60
	maxPadding     = 9
	maxStartNumber = 999_999_999
	maxIncrement   = 1000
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

// NumberConfigView is a config with where its counter stands today.
type NumberConfigView struct {
	NumberConfig
	// LastNumber is nil while the current period has no number yet.
	LastNumber *int
	NextNumber int
	// NextPreview is the number the next document would get today.
	NextPreview string
}

var (
	numberToken = regexp.MustCompile(`\{[^{}]*\}`)
	// numberText is what may stand between tokens: safe in file names and exports.
	numberText   = regexp.MustCompile(`^[A-Za-z0-9 ./_#-]*$`)
	numberTokens = map[string]bool{"{PREFIX}": true, "{YYYY}": true, "{YY}": true, "{MM}": true, "{DD}": true, "{SEQ}": true}
)

// Validate returns the offending field and a reason code, or "". The format
// must show the reset period, so numbers of two periods never look the same.
func (c *NumberConfig) Validate() (field, reason string) {
	switch {
	case len(c.Prefix) > maxPrefixLen:
		return "prefix", "too_long"
	case !numberText.MatchString(c.Prefix):
		return "prefix", "characters"
	case len(c.Format) > maxFormatLen:
		return "format", "too_long"
	case c.Padding < 1 || c.Padding > maxPadding:
		return "padding", "range"
	case c.StartNumber < 1 || c.StartNumber > maxStartNumber:
		return "start_number", "range"
	case c.IncrementBy < 1 || c.IncrementBy > maxIncrement:
		return "increment_by", "range"
	}
	for _, tok := range numberToken.FindAllString(c.Format, -1) {
		if !numberTokens[tok] {
			return "format", "unknown_token"
		}
	}
	if !numberText.MatchString(numberToken.ReplaceAllString(c.Format, "")) {
		return "format", "characters"
	}
	if strings.Count(c.Format, "{SEQ}") != 1 {
		return "format", "seq_once"
	}
	year := strings.Contains(c.Format, "{YYYY}") || strings.Contains(c.Format, "{YY}")
	month := year && strings.Contains(c.Format, "{MM}")
	day := month && strings.Contains(c.Format, "{DD}")
	switch c.ResetPeriod {
	case ResetDaily:
		if !day {
			return "format", "needs_day"
		}
	case ResetMonthly:
		if !month {
			return "format", "needs_month"
		}
	case ResetYearly:
		if !year {
			return "format", "needs_year"
		}
	case ResetNever:
	default:
		return "reset_period", "range"
	}
	return "", ""
}

// PeriodKey is the counter a number is taken from: a new period restarts it.
func (c *NumberConfig) PeriodKey(day time.Time) string {
	switch c.ResetPeriod {
	case ResetDaily:
		return day.Format("2006-01-02")
	case ResetMonthly:
		return day.Format("2006-01")
	case ResetNever:
		return "ALL"
	default:
		return day.Format("2006")
	}
}

// FormatNumber renders seq on day: "ADJ-2026-00001".
func (c *NumberConfig) FormatNumber(seq int, day time.Time) string {
	return c.render(day, fmt.Sprintf("%0*d", c.Padding, seq))
}

// Pattern matches the numbers this format gives on day and captures their
// sequence. It is valid in both Go and PostgreSQL.
func (c *NumberConfig) Pattern(day time.Time) string {
	before, after, _ := strings.Cut(c.Format, "{SEQ}")
	b, a := *c, *c
	b.Format, a.Format = before, after
	return "^" + regexp.QuoteMeta(b.render(day, "")) + "([0-9]{1,9})" + regexp.QuoteMeta(a.render(day, "")) + "$"
}

func (c *NumberConfig) render(day time.Time, seq string) string {
	return renderNumber(c.Format, c.Prefix, day, "{SEQ}", seq)
}

// renderNumber fills a format; token is the part that sets numbers apart.
func renderNumber(format, prefix string, day time.Time, token, value string) string {
	return strings.NewReplacer(
		"{PREFIX}", prefix,
		"{YYYY}", day.Format("2006"),
		"{YY}", day.Format("06"),
		"{MM}", day.Format("01"),
		"{DD}", day.Format("02"),
		token, value,
	).Replace(format)
}
