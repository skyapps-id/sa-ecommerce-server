package entity

import (
	"fmt"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
)

// General ledger (RFC 0017).

const DocJournal DocType = "JOURNAL"

// MaxBackfillDays is how far back bookkeeping may start.
const MaxBackfillDays = 366

// MaxJournalLines bounds a manual journal.
const MaxJournalLines = 100

// --- Chart of accounts -----------------------------------------------------------

type LedgerType string

const (
	LedgerCashBank          LedgerType = "cash_bank"
	LedgerReceivable        LedgerType = "receivable"
	LedgerInventory         LedgerType = "inventory"
	LedgerOtherAsset        LedgerType = "other_asset"
	LedgerFixedAsset        LedgerType = "fixed_asset"
	LedgerPayable           LedgerType = "payable"
	LedgerOtherLiability    LedgerType = "other_liability"
	LedgerLongTermLiability LedgerType = "long_term_liability"
	LedgerEquity            LedgerType = "equity"
	LedgerIncome            LedgerType = "income"
	LedgerCOGS              LedgerType = "cogs"
	LedgerExpense           LedgerType = "expense"
	LedgerOtherIncome       LedgerType = "other_income"
	LedgerOtherExpense      LedgerType = "other_expense"
)

// LedgerTypes is every type, in the order statements show them.
var LedgerTypes = []LedgerType{LedgerCashBank, LedgerReceivable, LedgerInventory, LedgerOtherAsset, LedgerFixedAsset,
	LedgerPayable, LedgerOtherLiability, LedgerLongTermLiability, LedgerEquity,
	LedgerIncome, LedgerCOGS, LedgerExpense, LedgerOtherIncome, LedgerOtherExpense}

func (t LedgerType) Valid() bool {
	for _, x := range LedgerTypes {
		if x == t {
			return true
		}
	}
	return false
}

// CreditNormal: the balance is normally on the credit side, so reports show it
// as credit less debit.
func (t LedgerType) CreditNormal() bool {
	switch t {
	case LedgerPayable, LedgerOtherLiability, LedgerLongTermLiability, LedgerEquity, LedgerIncome, LedgerOtherIncome:
		return true
	}
	return false
}

// ProfitLoss: the account starts every fiscal year at 0; the rest carry on.
func (t LedgerType) ProfitLoss() bool {
	switch t {
	case LedgerIncome, LedgerCOGS, LedgerExpense, LedgerOtherIncome, LedgerOtherExpense:
		return true
	}
	return false
}

// Balance is debits less credits, seen from the type's normal side.
func (t LedgerType) Balance(debit, credit decimal.Decimal) decimal.Decimal {
	if t.CreditNormal() {
		return credit.Sub(debit)
	}
	return debit.Sub(credit)
}

// System keys the automatic journals look accounts up by.
const (
	LedgerKeyClearing           = "clearing"
	LedgerKeyInventory          = "inventory"
	LedgerKeyGoodsInProgress    = "goods_in_progress"
	LedgerKeyInputVAT           = "input_vat"
	LedgerKeyPayable            = "payable"
	LedgerKeyReceivable         = "receivable"
	LedgerKeyDeposits           = "customer_deposits"
	LedgerKeyCourierPayable     = "courier_payable"
	LedgerKeyOutputVAT          = "output_vat"
	LedgerKeyCapital            = "capital"
	LedgerKeyDraw               = "owner_draw"
	LedgerKeyOpening            = "opening_equity"
	LedgerKeyRetained           = "retained_earnings"
	LedgerKeySales              = "sales"
	LedgerKeyDiscount           = "sales_discount"
	LedgerKeyShipping           = "shipping_income"
	LedgerKeyCOGS               = "cogs"
	LedgerKeyInventoryGain      = "inventory_gain"
	LedgerKeyInventoryLoss      = "inventory_loss"
	LedgerKeyWriteOff           = "inventory_write_off"
	LedgerKeyPurchaseDifference = "purchase_difference"
	LedgerKeyOtherIncome        = "other_income"
	LedgerKeyCashDifference     = "cash_difference"
	LedgerKeyMarketplace        = "marketplace_receivable"
	LedgerKeyPrepaidTax         = "prepaid_income_tax"
)

type LedgerAccount struct {
	ID     string
	Code   string
	Name   string
	NameEn string
	Type   LedgerType
	// SystemKey is set on the accounts the automatic journals need.
	SystemKey *string
	IsActive  bool
	// CashLinked: it mirrors a cash & bank account.
	CashLinked bool
	HasEntries bool
	Debit      decimal.Decimal
	Credit     decimal.Decimal
}

// Controlled accounts equal a book kept elsewhere (cash, stock, supplier debt,
// and buyer debt, gateway money, orders), so only documents post to them.
func (a *LedgerAccount) Controlled() bool {
	if a.CashLinked {
		return true
	}
	if a.SystemKey == nil {
		return false
	}
	switch *a.SystemKey {
	case LedgerKeyClearing, LedgerKeyInventory, LedgerKeyGoodsInProgress, LedgerKeyPayable, LedgerKeyReceivable, LedgerKeyDeposits,
		LedgerKeyMarketplace:
		return true
	}
	return false
}

// ForCash: money may go to or come from it directly, as an asset, a loan or a
// tax. Costs, income, equity and couriers' bills have their own transactions.
func (a *LedgerAccount) ForCash() bool {
	if a.Controlled() || !a.IsActive || a.SystemKey != nil && *a.SystemKey == LedgerKeyCourierPayable {
		return false
	}
	switch a.Type {
	case LedgerReceivable, LedgerOtherAsset, LedgerFixedAsset, LedgerPayable, LedgerOtherLiability, LedgerLongTermLiability:
		return true
	}
	return false
}

func (a *LedgerAccount) Balance() decimal.Decimal { return a.Type.Balance(a.Debit, a.Credit) }

type LedgerAccountInput struct {
	Code     string
	Name     string
	NameEn   string
	Type     LedgerType
	IsActive bool
}

// LedgerLinkKind is what a ledger account can stand for.
type LedgerLinkKind string

const (
	LinkCashAccount     LedgerLinkKind = "cash_account"
	LinkExpenseCategory LedgerLinkKind = "expense_category"
)

type LedgerLink struct {
	Kind      LedgerLinkKind
	RefID     string
	RefName   string
	SystemKey string
	AccountID string
}

// --- Journals ----------------------------------------------------------------------

// Sources of a journal: the document it was written for.
const (
	LedgerManual                = "manual"
	LedgerOpeningBalance        = "opening_balance"
	LedgerOrderPayment          = "order_payment"
	LedgerOrderStock            = "order_stock"
	LedgerOrderDelivered        = "order_delivered"
	LedgerOrderCancelled        = "order_cancelled"
	LedgerOrderRefund           = "order_refund"
	LedgerSettlement            = "clearing_settlement"
	LedgerPurchase              = "purchase"
	LedgerPurchaseReturn        = "purchase_return"
	LedgerSupplierPayment       = "supplier_payment"
	LedgerCashTransaction       = "cash_transaction"
	LedgerCashOpening           = "cash_opening"
	LedgerStockAdjustment       = "stock_adjustment"
	LedgerStockOpname           = "stock_opname"
	LedgerStockTransfer         = "stock_transfer"
	LedgerStoreSale             = "store_sale"
	LedgerStoreReturn           = "store_sale_return"
	LedgerReceivablePayment     = "receivable_payment"
	LedgerMarketplaceSale       = "marketplace_order"
	LedgerMarketplaceSettlement = "marketplace_settlement"
	LedgerMarketplaceReturn     = "marketplace_return"
	LedgerYearClosing           = "year_closing"
)

var LedgerSources = []string{LedgerManual, LedgerOpeningBalance, LedgerOrderPayment, LedgerOrderStock,
	LedgerOrderDelivered, LedgerOrderCancelled, LedgerOrderRefund, LedgerSettlement, LedgerPurchase,
	LedgerPurchaseReturn, LedgerSupplierPayment, LedgerCashTransaction, LedgerCashOpening, LedgerStockAdjustment,
	LedgerStockOpname, LedgerStockTransfer, LedgerStoreSale, LedgerStoreReturn, LedgerReceivablePayment,
	LedgerMarketplaceSale, LedgerMarketplaceSettlement, LedgerMarketplaceReturn, LedgerYearClosing}

type Journal struct {
	ID           string
	ClientID     *string
	Number       string
	EntryDate    time.Time
	Source       string
	SourceID     *string
	SourceNumber string
	// IsVoid: it undoes the document's first journal.
	IsVoid      bool
	Description string
	Total       decimal.Decimal
	ReversesID  *string
	// ReversesNumber and ReversedBy link a manual journal and its reversal.
	ReversesNumber   string
	ReversedByID     *string
	ReversedByNumber string
	CreatedBy        *string
	CreatedByName    string
	CreatedAt        time.Time
	// Lines are loaded with a single journal, not in the list.
	Lines []JournalLine `gorm:"-"`
	// Branch names the branches of its lines, joined; empty is the company.
	Branch string
}

type JournalLine struct {
	AccountID     string
	AccountCode   string
	AccountName   string
	AccountNameEn string
	Debit         decimal.Decimal
	Credit        decimal.Decimal
	Memo          string
	// BranchID is whose income, cost or money it is; nil is the company itself.
	BranchID   *string
	BranchName string
}

type JournalInput struct {
	ClientID    string
	EntryDate   *time.Time
	Description string
	Lines       []JournalLine
}

type JournalFilter struct {
	From, To *time.Time
	// Sources keeps journals of any of these; empty keeps all.
	Sources []string
	Search  string
	Page    int
	Limit   int
}

type JournalList struct {
	Items   []Journal
	HasMore bool
}

// LedgerEntry is one line of an account's ledger.
type LedgerEntry struct {
	JournalID     string
	JournalNumber string
	EntryDate     time.Time
	Source        string
	SourceID      *string
	SourceNumber  string
	IsVoid        bool
	Description   string
	Memo          string
	Debit         decimal.Decimal
	Credit        decimal.Decimal
	// Balance is the account's balance after the line, on its normal side.
	Balance decimal.Decimal
	// Branch is empty for the company itself.
	Branch string
}

// AccountLedger is one account over a period, one page of its lines.
type AccountLedger struct {
	Account LedgerAccount
	Period  Period
	// Opening and Closing are on the account's normal side.
	Opening decimal.Decimal
	Debit   decimal.Decimal
	Credit  decimal.Decimal
	Closing decimal.Decimal
	Entries []LedgerEntry
	HasMore bool
	// Shared is true when a chosen branch leaves out lines of no branch: the
	// balance is not all of the branch's money.
	Shared bool
}

// --- Automatic journals ----------------------------------------------------------------

// LedgerEvent is one document waiting for its journal; Movements are the stock
// movements to post, for the sources that work with them.
type LedgerEvent struct {
	QueueIDs  []int64
	Source    string
	SourceID  string
	IsVoid    bool
	Movements []string
	// Date is the store's day the event happened on: a void is booked on it.
	Date time.Time
}

// LedgerFacts is what a document says, as far as its source has it.
type LedgerFacts struct {
	Number string
	Note   string
	Date   time.Time
	UserID *string
	// Kind is the cash transaction's type, the refund's way or the return's settlement.
	Kind            string
	CashAccountID   *string
	ToCashAccountID *string
	CategoryID      *string
	CategoryKey     string
	LedgerAccountID *string
	// BranchID is the document's branch, nil when it belongs to the company.
	BranchID *string
	Amount   decimal.Decimal
	// Orders are what each order takes of a payment.
	Orders []LedgerPart `gorm:"-"`
	// Shares are what a payout pays for each branch, before its fee, or what a
	// stock transfer adds to each branch's stock.
	Shares []LedgerPart `gorm:"-"`
	// Fees are each branch's part of a payout's fee.
	Fees     []LedgerPart `gorm:"-"`
	Goods    decimal.Decimal
	Discount decimal.Decimal
	Shipping decimal.Decimal
	// Returned is the part of a refund that gives back a sale, not a deposit:
	// the order had been delivered.
	Returned decimal.Decimal
	// CourierCost is what a delivered order's courier charges the store.
	CourierCost decimal.Decimal
	Tax         decimal.Decimal
	Fee         decimal.Decimal
	// Debt is the part of Amount a store buyer owes, or a return takes off it.
	Debt decimal.Decimal
	// Cost is the stock's value, signed as the stock moved.
	Cost decimal.Decimal
	// Parts of Cost: starting stock, stock found and lost, and stock written off
	// (damaged, scrapped or expired). Loss and WriteOff are below 0.
	OpeningCost, Found, Loss, WriteOff decimal.Decimal
	// A marketplace settlement: Amount = Payout + Fee + Withheld + Voucher + Returned.
	Payout, Withheld, Voucher decimal.Decimal
	// Parts of its Fee that are a cost of their own.
	AffiliateFee, ShippingFee, AdsFee                      decimal.Decimal
	AffiliateCategoryID, ShippingCategoryID, AdsCategoryID *string
}

// LedgerPart is one side of an automatic journal before its account is known:
// exactly one of Key, AccountID, CashAccountID and CategoryID. Amount above 0 is a debit.
type LedgerPart struct {
	Key           string
	AccountID     string
	CashAccountID string
	CategoryID    string
	Amount        decimal.Decimal
	BranchID      *string
	Memo          string
}

// LedgerOpening is the state of every other book when bookkeeping starts.
type LedgerOpening struct {
	Cash            []LedgerPart
	Clearing        decimal.Decimal
	Inventory       decimal.Decimal
	GoodsInProgress decimal.Decimal
	Payable         decimal.Decimal
	Receivable      decimal.Decimal
	CourierPayable  decimal.Decimal
	Deposits        decimal.Decimal
	// Marketplace is what marketplaces owe for orders sent but not settled.
	Marketplace decimal.Decimal
}

// --- State --------------------------------------------------------------------------------

type LedgerState struct {
	// StartDate is when bookkeeping starts; nil keeps it off.
	StartDate *time.Time
	StartedAt *time.Time
	// ClosedThrough: nothing may be booked up to and on this day.
	ClosedThrough *time.Time
	// FiscalMonth is the month (1-12) the books' year starts in.
	FiscalMonth int
	// Failures are documents whose journal could not be written, capped.
	Failures []LedgerFailure `gorm:"-"`
	// Missing are documents that never asked for their journal, capped.
	Missing []LedgerFailure `gorm:"-"`
}

// YearOf is the fiscal year a day falls in, named after the year it starts in.
func (s *LedgerState) YearOf(d time.Time) int {
	if int(d.Month()) < s.FiscalMonth {
		return d.Year() - 1
	}
	return d.Year()
}

func (s *LedgerState) YearStart(year int) time.Time {
	return time.Date(year, time.Month(s.FiscalMonth), 1, 0, 0, 0, 0, time.UTC)
}

func (s *LedgerState) YearEnd(year int) time.Time { return s.YearStart(year+1).AddDate(0, 0, -1) }

// YearName is "2026", or "2026/2027" when it spans two calendar years.
func (s *LedgerState) YearName(year int) string {
	if s.FiscalMonth == 1 {
		return strconv.Itoa(year)
	}
	return fmt.Sprintf("%d/%d", year, year+1)
}

type LedgerFailure struct {
	Source   string
	SourceID string
	Error    string
	Since    time.Time
}

// --- Statements -----------------------------------------------------------------------------

// LedgerSum is one account's debits and credits before a period and in it.
type LedgerSum struct {
	AccountID     string
	Code          string
	Name          string
	NameEn        string
	Type          LedgerType
	OpeningDebit  decimal.Decimal
	OpeningCredit decimal.Decimal
	Debit         decimal.Decimal
	Credit        decimal.Decimal
}

type TrialBalanceRow struct {
	LedgerSum
	// Opening and Closing are debits less credits.
	Opening decimal.Decimal
	Closing decimal.Decimal
}

type TrialBalance struct {
	Period Period
	Rows   []TrialBalanceRow
	// Retained is the profit of earlier years, debits less credits; it has no
	// account of its own.
	Retained decimal.Decimal
	// Totals of each side; the two sides of each pair are equal.
	OpeningDebit, OpeningCredit decimal.Decimal
	Debit, Credit               decimal.Decimal
	ClosingDebit, ClosingCredit decimal.Decimal
}

// StatementRow is one account on its type's normal side.
type StatementRow struct {
	AccountID string
	Code      string
	Name      string
	NameEn    string
	Amount    decimal.Decimal
}

type StatementGroup struct {
	Type  LedgerType
	Rows  []StatementRow
	Total decimal.Decimal
}

// ProfitOf is whose profit an income statement shows: "" is everyone's,
// ProfitOfCompany what belongs to no branch, else a branch's id.
type ProfitOf string

const ProfitOfCompany ProfitOf = "company"

// BranchSum is what one kind of account of a branch came to, credits less debits.
type BranchSum struct {
	BranchID   *string
	BranchName string
	Type       LedgerType
	Amount     decimal.Decimal
}

// BranchProfit is one branch's line of the income statement, or without
// BranchID the company's own.
type BranchProfit struct {
	BranchID    *string
	BranchName  string
	NetSales    decimal.Decimal
	GrossProfit decimal.Decimal
	Operating   decimal.Decimal
	NetProfit   decimal.Decimal
}

type IncomeStatement struct {
	Period Period
	Of     ProfitOf
	// Branches add up to everyone's profit; empty while there is one branch.
	Branches    []BranchProfit
	Groups      []StatementGroup
	NetSales    decimal.Decimal
	GrossProfit decimal.Decimal
	Operating   decimal.Decimal
	NetProfit   decimal.Decimal
}

// LedgerMonth is what one month earned and cost, before any yearly closing.
type LedgerMonth struct {
	// Month is its first day.
	Month  time.Time
	Income decimal.Decimal
	Cost   decimal.Decimal
}

type BalanceSheet struct {
	Date        time.Time
	Assets      []StatementGroup
	Liabilities []StatementGroup
	Equity      StatementGroup
	// Retained is the profit of earlier years, CurrentEarnings this year's.
	Retained         decimal.Decimal
	CurrentEarnings  decimal.Decimal
	TotalAssets      decimal.Decimal
	TotalLiabilities decimal.Decimal
	TotalEquity      decimal.Decimal
}

// CashFlow explains the change in cash by what was on the other side of it.
type CashFlow struct {
	Period    Period
	Opening   decimal.Decimal
	Operating CashFlowGroup
	Investing CashFlowGroup
	Financing CashFlowGroup
	Net       decimal.Decimal
	Closing   decimal.Decimal
}

type CashFlowGroup struct {
	Rows  []StatementRow
	Total decimal.Decimal
}

// CloseCheck is what stands between a month and its closing.
type CloseCheck struct {
	// Month is the first day of the month that closes next, nil before the start.
	Month *time.Time
	// Ended: the month is over.
	Ended bool
	// Waiting: a document still has no journal.
	Waiting bool
	// Banks have money moved up to the month's end that no completed bank
	// reconciliation has ticked.
	Banks []string
	// ClearingCount and ClearingAmount still wait for a payout: a warning only.
	ClearingCount  int
	ClearingAmount decimal.Decimal
}

func (c *CloseCheck) Ready() bool {
	return c.Month != nil && c.Ended && !c.Waiting && len(c.Banks) == 0
}

// LedgerYear is one year of the books. A closed year's profit has been moved to
// retained earnings by its closing journal.
type LedgerYear struct {
	// Year is the one it starts in.
	Year          int
	Start         time.Time
	End           time.Time
	Profit        decimal.Decimal
	ClosedAt      *time.Time
	ClosedByName  string
	JournalID     *string
	JournalNumber string
	// Ready: every month is closed and so is every year before.
	Ready bool `gorm:"-"`
}
