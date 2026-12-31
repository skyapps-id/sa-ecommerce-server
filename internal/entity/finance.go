package entity

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// Finance (RFC 0012 §3–7): cash transactions, gateway payouts, order refunds
// and bank reconciliation.

const (
	DocCashTx             DocType = "CASH_TX"
	DocClearingSettlement DocType = "CLEARING_SETTLEMENT"
	DocBankReconciliation DocType = "BANK_RECONCILIATION"
)

const (
	RefCashTransaction    = "cash_transaction"
	RefClearingSettlement = "clearing_settlement"
	// RefOrderRefund and RefOrderPayment show the order number.
	RefOrderRefund  = "order_refund"
	RefOrderPayment = "order_payment"
)

// --- Expense categories ---------------------------------------------------------

// ExpenseBankFee is the category bank charges found on a statement go to.
const ExpenseBankFee = "bank_fee"

type ExpenseCategory struct {
	ID   string
	Name string
	// SystemKey is set on the built-in categories.
	SystemKey *string
	IsActive  bool
}

// --- Cash transactions ------------------------------------------------------------

type CashTxType string

const (
	CashTxExpense     CashTxType = "expense"
	CashTxOtherIncome CashTxType = "other_income"
	CashTxTransfer    CashTxType = "transfer"
	CashTxCapitalIn   CashTxType = "capital_in"
	CashTxOwnerDraw   CashTxType = "owner_draw"
	// CashTxAccountOut and CashTxAccountIn move money to or from a balance sheet
	// account: an asset, a loan, VAT. They are no cost and no income.
	CashTxAccountOut CashTxType = "account_out"
	CashTxAccountIn  CashTxType = "account_in"
	CashTxAdjustment CashTxType = "adjustment"
)

func (t CashTxType) Valid() bool {
	switch t {
	case CashTxExpense, CashTxOtherIncome, CashTxTransfer, CashTxCapitalIn, CashTxOwnerDraw, CashTxAdjustment,
		CashTxAccountOut, CashTxAccountIn:
		return true
	}
	return false
}

type CashTxStatus string

const (
	CashTxPosted CashTxStatus = "posted"
	CashTxVoided CashTxStatus = "voided"
)

func (s CashTxStatus) Valid() bool { return s == CashTxPosted || s == CashTxVoided }

type CashTransaction struct {
	ID string
	// BranchID is nil for the company's own.
	BranchID          *string
	Branch            string
	ClientID          string
	Number            string
	Type              CashTxType
	BusinessDate      time.Time
	CashAccountID     string
	CashAccount       string
	ToCashAccountID   *string
	ToCashAccount     string
	ExpenseCategoryID *string
	ExpenseCategory   string
	// LedgerAccountID is set for account_out and account_in.
	LedgerAccountID *string
	LedgerAccount   string
	LedgerAccountEn string
	// Amount is above 0, except an adjustment's: the signed difference.
	Amount         decimal.Decimal
	CountedBalance *decimal.Decimal
	Payee          string
	Description    string
	Status         CashTxStatus
	VoidReason     string
	CreatedBy      *string
	CreatedByName  string
	VoidedAt       *time.Time
	CreatedAt      time.Time
}

// CashPosting is one signed change a document makes to an account.
type CashPosting struct {
	AccountID string
	Type      CashEntryType
	Amount    decimal.Decimal
}

// Postings is what the transaction does to the cash book.
func (t *CashTransaction) Postings() []CashPosting {
	one := func(k CashEntryType, amount decimal.Decimal) []CashPosting {
		return []CashPosting{{AccountID: t.CashAccountID, Type: k, Amount: amount}}
	}
	switch t.Type {
	case CashTxExpense:
		return one(CashExpense, t.Amount.Neg())
	case CashTxOtherIncome:
		return one(CashOtherIncome, t.Amount)
	case CashTxCapitalIn:
		return one(CashCapitalIn, t.Amount)
	case CashTxOwnerDraw:
		return one(CashOwnerDraw, t.Amount.Neg())
	case CashTxAccountOut:
		return one(CashAccountOut, t.Amount.Neg())
	case CashTxAccountIn:
		return one(CashAccountIn, t.Amount)
	case CashTxAdjustment:
		return one(CashAdjustment, t.Amount)
	case CashTxTransfer:
		return []CashPosting{
			{AccountID: t.CashAccountID, Type: CashTransferOut, Amount: t.Amount.Neg()},
			{AccountID: *t.ToCashAccountID, Type: CashTransferIn, Amount: t.Amount},
		}
	}
	return nil
}

type CashTransactionInput struct {
	// BranchID says which branch money of a shared account was for; empty is the
	// company. A branch's own account always counts for that branch.
	BranchID          string
	ClientID          string
	Type              CashTxType
	BusinessDate      *time.Time
	CashAccountID     string
	ToCashAccountID   *string
	ExpenseCategoryID *string
	LedgerAccountID   *string
	Amount            decimal.Decimal
	// CountedBalance is the real balance, for an adjustment.
	CountedBalance *decimal.Decimal
	Payee          string
	Description    string
}

type CashTransactionFilter struct {
	Type CashTxType
	// Statuses keeps transactions in any of these; empty keeps all.
	Statuses   []CashTxStatus
	AccountID  string
	CategoryID string
	Search     string
	From, To   *time.Time
	Page       int
	Limit      int
}

type CashTransactionList struct {
	Items   []CashTransaction
	HasMore bool
}

// --- Payment channels ---------------------------------------------------------------

type PaymentChannel struct {
	ID       string
	Provider string
	Method   string
	Label    string
	// RequiresClearing: the money arrives later, in a payout.
	RequiresClearing bool
	MdrPercent       decimal.Decimal
	MdrFlat          decimal.Decimal
	CashAccountID    *string
	CashAccount      string
}

var hundredPct = decimal.NewFromInt(100)

// Fee is the gateway's expected cut of one payment.
func (c *PaymentChannel) Fee(amount decimal.Decimal) decimal.Decimal {
	return amount.Mul(c.MdrPercent).Div(hundredPct).Round(0).Add(c.MdrFlat)
}

// ChannelLabel names a new channel after what the gateway calls it:
// doku, VIRTUAL_ACCOUNT_BCA -> "VIRTUAL ACCOUNT BCA (Doku)".
func ChannelLabel(provider, method string) string {
	if provider == PaymentCOD {
		return "Tunai COD"
	}
	name := strings.TrimSpace(strings.ReplaceAll(method, "_", " "))
	if len(name) > len(provider) && strings.EqualFold(name[:len(provider)], provider) && name[len(provider)] == ' ' {
		name = name[len(provider)+1:]
	}
	if name == "" {
		name = "Lainnya"
	}
	if r, n := utf8.DecodeRuneInString(provider); n > 0 {
		provider = string(unicode.ToUpper(r)) + provider[n:]
	}
	return name + " (" + provider + ")"
}

// --- Payouts ---------------------------------------------------------------------------

// ClearingAgedDays: an item waiting longer is worth asking the gateway about.
const ClearingAgedDays = 3

type ClearingKind string

const (
	ClearingPayment ClearingKind = "payment"
	ClearingRefund  ClearingKind = "refund"
)

// ClearingItem is an order payment, or a refund (negative), waiting for or
// included in a payout.
type ClearingItem struct {
	Kind      ClearingKind
	ID        string
	Provider  string
	ChannelID string
	Channel   string
	OrderNo   string
	Date      time.Time
	Amount    decimal.Decimal
	// Fee is the expected cut; 0 for refunds.
	Fee decimal.Decimal
}

// ClearingOutstanding is what one channel still has to pay out.
type ClearingOutstanding struct {
	ChannelID     string
	Channel       string
	Provider      string
	CashAccountID *string
	Count         int
	Amount        decimal.Decimal
	OldestDate    time.Time
	AgedCount     int
	AgedAmount    decimal.Decimal
}

type ClearingStatus string

const (
	ClearingPosted    ClearingStatus = "posted"
	ClearingCancelled ClearingStatus = "cancelled"
)

func (s ClearingStatus) Valid() bool { return s == ClearingPosted || s == ClearingCancelled }

type ClearingSettlement struct {
	ID              string
	ClientID        string
	Number          string
	Provider        string
	ReceivedDate    time.Time
	CashAccountID   string
	CashAccount     string
	Gross           decimal.Decimal
	Fee             decimal.Decimal
	FeeExpected     decimal.Decimal
	Net             decimal.Decimal
	ItemCount       int
	ReferenceNo     string
	Notes           string
	Status          ClearingStatus
	CancelledReason string
	CancelledAt     *time.Time
	CreatedBy       *string
	CreatedByName   string
	CreatedAt       time.Time
	// Lines are loaded with a single payout, not in the list.
	Lines []ClearingItem
}

type ClearingSettlementInput struct {
	ClientID      string
	ReceivedDate  *time.Time
	CashAccountID string
	Fee           decimal.Decimal
	ReferenceNo   string
	Notes         string
	PaymentIDs    []string
	RefundIDs     []string
}

type ClearingFilter struct {
	// Statuses keeps payouts in any of these; empty keeps all.
	Statuses []ClearingStatus
	Provider string
	Page     int
	Limit    int
}

type ClearingSettlementList struct {
	Items   []ClearingSettlement
	HasMore bool
}

// --- Order refunds --------------------------------------------------------------------------

type RefundVia string

const (
	// RefundAccount: sent by the store from one of its accounts.
	RefundAccount RefundVia = "account"
	// RefundGateway: refunded at the gateway, which takes it off a later payout.
	RefundGateway RefundVia = "gateway"
)

type OrderRefund struct {
	ID            string
	OrderID       string
	PaymentID     string
	ChannelID     *string
	Via           RefundVia
	Amount        decimal.Decimal
	CashAccountID *string
	CashAccount   string
	RefundDate    time.Time
	Note          string
	CreatedBy     *string
	CreatedAt     time.Time
}

type OrderRefundInput struct {
	Via RefundVia
	// Amount nil refunds what OrderMoney.Suggested says.
	Amount        *decimal.Decimal
	CashAccountID string
	Note          string
}

// OrderMoney is what an order received and gave back.
type OrderMoney struct {
	Paid     decimal.Decimal
	Refunded decimal.Decimal
	// Suggested is what should still go back to the shopper.
	Suggested decimal.Decimal
	// GatewayRefund: the last payment waits for payouts, so a refund at the
	// gateway comes off a later one.
	GatewayRefund bool
	Refunds       []OrderRefund
}

// SuggestedRefund: everything for an order that will not be delivered, else
// only what was paid beyond its total (paid twice).
func SuggestedRefund(status OrderStatus, total, paid, refunded decimal.Decimal) decimal.Decimal {
	left := paid.Sub(refunded)
	if status.Underway() {
		left = left.Sub(total)
	}
	return decimal.Max(left, decimal.Zero)
}

// --- Bank reconciliation ----------------------------------------------------------------------

type ReconciliationStatus string

const (
	ReconciliationDraft     ReconciliationStatus = "draft"
	ReconciliationCompleted ReconciliationStatus = "completed"
)

func (s ReconciliationStatus) Valid() bool {
	return s == ReconciliationDraft || s == ReconciliationCompleted
}

type BankReconciliation struct {
	ID            string
	Number        string
	CashAccountID string
	CashAccount   string
	StatementDate time.Time
	// OpeningDate and OpeningBalance are the last completed statement's.
	OpeningDate      *time.Time
	OpeningBalance   decimal.Decimal
	StatementBalance decimal.Decimal
	Status           ReconciliationStatus
	Notes            string
	TickedCount      int
	TickedAmount     decimal.Decimal
	CreatedByName    string
	CompletedBy      *string
	CompletedByName  string
	CompletedAt      *time.Time
	CreatedAt        time.Time
}

// Difference is what the ticked entries do not explain yet; 0 completes it.
func (r *BankReconciliation) Difference() decimal.Decimal {
	return r.StatementBalance.Sub(r.OpeningBalance.Add(r.TickedAmount))
}

type BankReconciliationInput struct {
	CashAccountID    string
	StatementDate    *time.Time
	StatementBalance decimal.Decimal
	Notes            string
}

type ReconciliationTickInput struct {
	EntryIDs []string
	// All ticks or unticks every entry up to the statement date.
	All    bool
	Ticked bool
}

// ReconciliationAdjustInput records what only the statement has.
type ReconciliationAdjustInput struct {
	ClientID string
	// Income is bank interest; otherwise a bank charge.
	Income      bool
	Date        *time.Time
	Amount      decimal.Decimal
	Description string
}

type ReconciliationFilter struct {
	// Statuses keeps reconciliations in any of these; empty keeps all.
	Statuses  []ReconciliationStatus
	AccountID string
	Page      int
	Limit     int
}

type BankReconciliationList struct {
	Items   []BankReconciliation
	HasMore bool
}
