package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// Finance (RFC 0012 §3–7). Money is a decimal string; dates are yyyy-mm-dd.

// --- Expense categories ---------------------------------------------------------

type ExpenseCategoryRequest struct {
	Name     string `json:"name" validate:"required,max=100" example:"Iklan & Promosi"`
	IsActive bool   `json:"is_active"`
}

type ExpenseCategoryResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsSystem bool   `json:"is_system"`
	// Locked: bank reconciliation books here, so it stays on.
	Locked   bool `json:"locked"`
	IsActive bool `json:"is_active"`
}

func ToExpenseCategoryResponse(c *entity.ExpenseCategory) ExpenseCategoryResponse {
	return ExpenseCategoryResponse{ID: c.ID, Name: c.Name, IsSystem: c.SystemKey != nil,
		Locked: c.SystemKey != nil && *c.SystemKey == entity.ExpenseBankFee, IsActive: c.IsActive}
}

// --- Cash transactions ------------------------------------------------------------

type CashTransactionRequest struct {
	// BranchID: which branch money of a shared account is for; empty is the
	// company. A branch's own account always counts for its branch.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
	// ClientID makes a retry safe: the same id returns the first transaction.
	ClientID          string  `json:"client_id" validate:"required,max=64"`
	Type              string  `json:"type" validate:"required,oneof=expense other_income transfer capital_in owner_draw account_out account_in adjustment" enums:"expense,other_income,transfer,capital_in,owner_draw,account_out,account_in,adjustment"`
	BusinessDate      *string `json:"business_date" example:"2026-12-29"`
	CashAccountID     string  `json:"cash_account_id" validate:"required,uuid"`
	ToCashAccountID   *string `json:"to_cash_account_id" validate:"omitempty,uuid"`
	ExpenseCategoryID *string `json:"expense_category_id" validate:"omitempty,uuid"`
	// LedgerAccountID is the asset or liability of an account_out or account_in.
	LedgerAccountID *string `json:"ledger_account_id" validate:"omitempty,uuid"`
	// Amount is required except for an adjustment.
	Amount *string `json:"amount" example:"425000"`
	// CountedBalance is the real balance, for an adjustment.
	CountedBalance *string `json:"counted_balance"`
	Payee          string  `json:"payee" validate:"max=100" example:"PLN"`
	Description    string  `json:"description" validate:"max=500"`
}

func (r CashTransactionRequest) ToEntity() (entity.CashTransactionInput, error) {
	var dec DecimalFields
	in := entity.CashTransactionInput{BranchID: r.BranchID, ClientID: r.ClientID, Type: entity.CashTxType(r.Type),
		BusinessDate: dec.Date("business_date", r.BusinessDate), CashAccountID: r.CashAccountID,
		ToCashAccountID: r.ToCashAccountID, ExpenseCategoryID: r.ExpenseCategoryID, LedgerAccountID: r.LedgerAccountID,
		Amount: optionalOrZero(&dec, "amount", r.Amount), CountedBalance: dec.Optional("counted_balance", r.CountedBalance),
		Payee: r.Payee, Description: r.Description}
	return in, dec.Err()
}

func optionalOrZero(dec *DecimalFields, field string, s *string) decimal.Decimal {
	if d := dec.Optional(field, s); d != nil {
		return *d
	}
	return decimal.Zero
}

type CashTransactionResponse struct {
	ID string `json:"id"`
	// BranchID is null for the company's own.
	BranchID          *string `json:"branch_id"`
	Branch            string  `json:"branch"`
	Number            string  `json:"number"`
	Type              string  `json:"type" enums:"expense,other_income,transfer,capital_in,owner_draw,account_out,account_in,adjustment"`
	BusinessDate      string  `json:"business_date"`
	CashAccountID     string  `json:"cash_account_id"`
	CashAccount       string  `json:"cash_account"`
	ToCashAccountID   *string `json:"to_cash_account_id"`
	ToCashAccount     string  `json:"to_cash_account"`
	ExpenseCategoryID *string `json:"expense_category_id"`
	ExpenseCategory   string  `json:"expense_category"`
	LedgerAccountID   *string `json:"ledger_account_id"`
	LedgerAccount     string  `json:"ledger_account"`
	LedgerAccountEn   string  `json:"ledger_account_en"`
	// Amount is above 0; an adjustment's is the signed difference.
	Amount         string  `json:"amount"`
	CountedBalance *string `json:"counted_balance"`
	Payee          string  `json:"payee"`
	Description    string  `json:"description"`
	Status         string  `json:"status" enums:"posted,voided"`
	VoidReason     string  `json:"void_reason"`
	CreatedByName  string  `json:"created_by_name"`
	CreatedAt      string  `json:"created_at"`
}

func ToCashTransactionResponse(t *entity.CashTransaction) CashTransactionResponse {
	return CashTransactionResponse{ID: t.ID, BranchID: t.BranchID, Branch: t.Branch, Number: t.Number, Type: string(t.Type),
		BusinessDate: t.BusinessDate.Format(dateLayout), CashAccountID: t.CashAccountID, CashAccount: t.CashAccount,
		ToCashAccountID: t.ToCashAccountID, ToCashAccount: t.ToCashAccount, ExpenseCategoryID: t.ExpenseCategoryID,
		ExpenseCategory: t.ExpenseCategory, LedgerAccountID: t.LedgerAccountID, LedgerAccount: t.LedgerAccount,
		LedgerAccountEn: t.LedgerAccountEn, Amount: money.String(t.Amount),
		CountedBalance: money.StringPtr(t.CountedBalance), Payee: t.Payee, Description: t.Description,
		Status: string(t.Status), VoidReason: t.VoidReason, CreatedByName: t.CreatedByName,
		CreatedAt: t.CreatedAt.UTC().Format(time.RFC3339)}
}

// CashTransactionAccountResponse is an account money may go to or come from.
type CashTransactionAccountResponse struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Type   string `json:"type" enums:"receivable,other_asset,fixed_asset,payable,other_liability,long_term_liability"`
}

func ToCashTransactionAccountResponse(a *entity.LedgerAccount) CashTransactionAccountResponse {
	return CashTransactionAccountResponse{ID: a.ID, Code: a.Code, Name: a.Name, NameEn: a.NameEn, Type: string(a.Type)}
}

type CashTransactionListResponse struct {
	List       []CashTransactionResponse      `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToCashTransactionListResponse(r *entity.CashTransactionList, page, limit int) CashTransactionListResponse {
	return CashTransactionListResponse{List: Each(r.Items, ToCashTransactionResponse),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
}

// Each maps a list; never null in JSON.
func Each[E, R any](items []E, f func(*E) R) []R {
	out := make([]R, len(items))
	for i := range items {
		out[i] = f(&items[i])
	}
	return out
}

// --- Payment channels ---------------------------------------------------------------

type PaymentChannelRequest struct {
	Label string `json:"label" validate:"required,max=100"`
	// RequiresClearing: the money arrives later in a payout. Changing it only
	// affects payments from now on.
	RequiresClearing bool   `json:"requires_clearing"`
	MdrPercent       string `json:"mdr_percent" example:"0.7"`
	// MdrFlat is per payment.
	MdrFlat string `json:"mdr_flat" example:"4000"`
	// CashAccountID is required unless requires_clearing.
	CashAccountID *string `json:"cash_account_id" validate:"omitempty,uuid"`
}

func (r PaymentChannelRequest) ToEntity() (entity.PaymentChannel, error) {
	var dec DecimalFields
	c := entity.PaymentChannel{Label: r.Label, RequiresClearing: r.RequiresClearing,
		MdrPercent: orZero(&dec, "mdr_percent", r.MdrPercent), MdrFlat: orZero(&dec, "mdr_flat", r.MdrFlat),
		CashAccountID: r.CashAccountID}
	return c, dec.Err()
}

type PaymentChannelResponse struct {
	ID               string  `json:"id"`
	Provider         string  `json:"provider" example:"doku"`
	Method           string  `json:"method" example:"QRIS"`
	Label            string  `json:"label"`
	RequiresClearing bool    `json:"requires_clearing"`
	MdrPercent       string  `json:"mdr_percent"`
	MdrFlat          string  `json:"mdr_flat"`
	CashAccountID    *string `json:"cash_account_id"`
	CashAccount      string  `json:"cash_account"`
}

func ToPaymentChannelResponse(c *entity.PaymentChannel) PaymentChannelResponse {
	return PaymentChannelResponse{ID: c.ID, Provider: c.Provider, Method: c.Method, Label: c.Label,
		RequiresClearing: c.RequiresClearing, MdrPercent: c.MdrPercent.String(), MdrFlat: money.String(c.MdrFlat),
		CashAccountID: c.CashAccountID, CashAccount: c.CashAccount}
}

// --- Payouts ---------------------------------------------------------------------------

type ClearingOutstandingResponse struct {
	ChannelID     string  `json:"channel_id"`
	Channel       string  `json:"channel"`
	Provider      string  `json:"provider"`
	CashAccountID *string `json:"cash_account_id"`
	Count         int     `json:"count"`
	Amount        string  `json:"amount"`
	OldestDate    string  `json:"oldest_date"`
	// AgedCount and AgedAmount: waiting longer than 3 days.
	AgedCount  int    `json:"aged_count"`
	AgedAmount string `json:"aged_amount"`
}

func ToClearingOutstandingResponse(o *entity.ClearingOutstanding) ClearingOutstandingResponse {
	return ClearingOutstandingResponse{ChannelID: o.ChannelID, Channel: o.Channel, Provider: o.Provider,
		CashAccountID: o.CashAccountID, Count: o.Count, Amount: money.String(o.Amount),
		OldestDate: o.OldestDate.Format(dateLayout), AgedCount: o.AgedCount, AgedAmount: money.String(o.AgedAmount)}
}

type ClearingItemResponse struct {
	// Kind: a refund is negative and comes off the payout.
	Kind      string `json:"kind" enums:"payment,refund"`
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	Channel   string `json:"channel"`
	OrderNo   string `json:"order_no"`
	Date      string `json:"date"`
	Amount    string `json:"amount"`
	// Fee is the gateway's expected cut.
	Fee string `json:"fee"`
}

func ToClearingItemResponse(i *entity.ClearingItem) ClearingItemResponse {
	return ClearingItemResponse{Kind: string(i.Kind), ID: i.ID, ChannelID: i.ChannelID, Channel: i.Channel,
		OrderNo: i.OrderNo, Date: i.Date.Format(dateLayout), Amount: money.String(i.Amount), Fee: money.String(i.Fee)}
}

type ClearingPendingResponse struct {
	// List is oldest first, at most 2000.
	List    []ClearingItemResponse `json:"list"`
	HasMore bool                   `json:"has_more"`
}

type ClearingSettlementRequest struct {
	ClientID      string   `json:"client_id" validate:"required,max=64"`
	ReceivedDate  *string  `json:"received_date" example:"2026-12-29"`
	CashAccountID string   `json:"cash_account_id" validate:"required,uuid"`
	Fee           string   `json:"fee" example:"2100"`
	ReferenceNo   string   `json:"reference_no" validate:"max=100"`
	Notes         string   `json:"notes" validate:"max=500"`
	PaymentIDs    []string `json:"payment_ids" validate:"max=2000"`
	RefundIDs     []string `json:"refund_ids" validate:"max=2000"`
}

func (r ClearingSettlementRequest) ToEntity() (entity.ClearingSettlementInput, error) {
	var dec DecimalFields
	in := entity.ClearingSettlementInput{ClientID: r.ClientID, ReceivedDate: dec.Date("received_date", r.ReceivedDate),
		CashAccountID: r.CashAccountID, Fee: orZero(&dec, "fee", r.Fee), ReferenceNo: r.ReferenceNo, Notes: r.Notes,
		PaymentIDs: r.PaymentIDs, RefundIDs: r.RefundIDs}
	return in, dec.Err()
}

type ClearingSettlementResponse struct {
	ID              string `json:"id"`
	Number          string `json:"number"`
	Provider        string `json:"provider"`
	ReceivedDate    string `json:"received_date"`
	CashAccountID   string `json:"cash_account_id"`
	CashAccount     string `json:"cash_account"`
	Gross           string `json:"gross"`
	Fee             string `json:"fee"`
	FeeExpected     string `json:"fee_expected"`
	Net             string `json:"net"`
	ItemCount       int    `json:"item_count"`
	ReferenceNo     string `json:"reference_no"`
	Notes           string `json:"notes"`
	Status          string `json:"status" enums:"posted,cancelled"`
	CancelledReason string `json:"cancelled_reason"`
	CreatedByName   string `json:"created_by_name"`
	CreatedAt       string `json:"created_at"`
	// Lines are empty in the list.
	Lines []ClearingItemResponse `json:"lines"`
}

func ToClearingSettlementResponse(s *entity.ClearingSettlement) ClearingSettlementResponse {
	return ClearingSettlementResponse{ID: s.ID, Number: s.Number, Provider: s.Provider,
		ReceivedDate: s.ReceivedDate.Format(dateLayout), CashAccountID: s.CashAccountID, CashAccount: s.CashAccount,
		Gross: money.String(s.Gross), Fee: money.String(s.Fee), FeeExpected: money.String(s.FeeExpected),
		Net: money.String(s.Net), ItemCount: s.ItemCount, ReferenceNo: s.ReferenceNo, Notes: s.Notes,
		Status: string(s.Status), CancelledReason: s.CancelledReason, CreatedByName: s.CreatedByName,
		CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339), Lines: Each(s.Lines, ToClearingItemResponse)}
}

type ClearingSettlementListResponse struct {
	List       []ClearingSettlementResponse   `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

// --- Bank reconciliation -------------------------------------------------------------------

type BankReconciliationRequest struct {
	// CashAccountID is only read when creating.
	CashAccountID    string `json:"cash_account_id" validate:"omitempty,uuid"`
	StatementDate    string `json:"statement_date" validate:"required" example:"2026-12-31"`
	StatementBalance string `json:"statement_balance" validate:"required" example:"12500000"`
	Notes            string `json:"notes" validate:"max=500"`
}

func (r BankReconciliationRequest) ToEntity() (entity.BankReconciliationInput, error) {
	var dec DecimalFields
	in := entity.BankReconciliationInput{CashAccountID: r.CashAccountID,
		StatementDate:    dec.Date("statement_date", &r.StatementDate),
		StatementBalance: dec.Parse("statement_balance", r.StatementBalance), Notes: r.Notes}
	return in, dec.Err()
}

type BankReconciliationResponse struct {
	ID               string  `json:"id"`
	Number           string  `json:"number"`
	CashAccountID    string  `json:"cash_account_id"`
	CashAccount      string  `json:"cash_account"`
	StatementDate    string  `json:"statement_date"`
	OpeningDate      *string `json:"opening_date"`
	OpeningBalance   string  `json:"opening_balance"`
	StatementBalance string  `json:"statement_balance"`
	TickedCount      int     `json:"ticked_count"`
	TickedAmount     string  `json:"ticked_amount"`
	// Difference must be 0 to complete.
	Difference      string  `json:"difference"`
	Status          string  `json:"status" enums:"draft,completed"`
	Notes           string  `json:"notes"`
	CreatedByName   string  `json:"created_by_name"`
	CompletedByName string  `json:"completed_by_name"`
	CompletedAt     *string `json:"completed_at"`
	CreatedAt       string  `json:"created_at"`
}

func ToBankReconciliationResponse(r *entity.BankReconciliation) BankReconciliationResponse {
	return BankReconciliationResponse{ID: r.ID, Number: r.Number, CashAccountID: r.CashAccountID,
		CashAccount: r.CashAccount, StatementDate: r.StatementDate.Format(dateLayout), OpeningDate: datePtr(r.OpeningDate),
		OpeningBalance: money.String(r.OpeningBalance), StatementBalance: money.String(r.StatementBalance),
		TickedCount: r.TickedCount, TickedAmount: money.String(r.TickedAmount), Difference: money.String(r.Difference()),
		Status: string(r.Status), Notes: r.Notes, CreatedByName: r.CreatedByName, CompletedByName: r.CompletedByName,
		CompletedAt: timePtr(r.CompletedAt), CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339)}
}

type BankReconciliationListResponse struct {
	List       []BankReconciliationResponse   `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

type ReconciliationTickRequest struct {
	EntryIDs []string `json:"entry_ids" validate:"max=1000"`
	// All applies to every entry up to the statement date.
	All    bool `json:"all"`
	Ticked bool `json:"ticked"`
}

type ReconciliationAdjustRequest struct {
	ClientID string `json:"client_id" validate:"required,max=64"`
	// Kind: charge is an expense "Biaya Bank & Admin"; income is bank interest.
	Kind        string  `json:"kind" validate:"required,oneof=charge income" enums:"charge,income"`
	Date        *string `json:"date"`
	Amount      string  `json:"amount" validate:"required"`
	Description string  `json:"description" validate:"max=500"`
}

func (r ReconciliationAdjustRequest) ToEntity() (entity.ReconciliationAdjustInput, error) {
	var dec DecimalFields
	in := entity.ReconciliationAdjustInput{ClientID: r.ClientID, Income: r.Kind == "income", Date: dec.Date("date", r.Date),
		Amount: dec.Parse("amount", r.Amount), Description: r.Description}
	return in, dec.Err()
}
