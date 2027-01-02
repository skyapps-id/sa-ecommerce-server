package model

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// Ledger amounts may carry cents: stock is valued at an average cost. They
// travel as exact decimal strings, "1234.5".

func ledgerDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

// --- State ------------------------------------------------------------------------

type LedgerStartRequest struct {
	// StartDate is the day bookkeeping starts (yyyy-mm-dd), today or later; null turns it off.
	StartDate *string `json:"start_date"`
}

type LedgerCloseRequest struct {
	// Month to close, yyyy-mm; months close in order.
	Month string `json:"month" validate:"required"`
}

func (r *LedgerCloseRequest) Day(dec *DecimalFields) time.Time {
	t, err := time.Parse("2006-01", r.Month)
	if err != nil {
		dec.fail("month", "must be a month yyyy-mm")
	}
	return t
}

type LedgerFailureResponse struct {
	Source   string    `json:"source"`
	SourceID string    `json:"source_id"`
	Error    string    `json:"error"`
	Since    time.Time `json:"since"`
}

type LedgerStateResponse struct {
	StartDate *string    `json:"start_date"`
	StartedAt *time.Time `json:"started_at"`
	// ClosedThrough: nothing may be booked up to and on this day.
	ClosedThrough *string `json:"closed_through"`
	// FiscalStartMonth (1-12) is the month the books' year starts in.
	FiscalStartMonth int `json:"fiscal_start_month"`
	// Failures are documents whose journal could not be written yet; the server keeps trying.
	Failures []LedgerFailureResponse `json:"failures"`
	// Missing are documents that never asked for their journal: a bug in the server, or a change made by SQL.
	Missing []LedgerFailureResponse `json:"missing"`
}

func ToLedgerStateResponse(s *entity.LedgerState) LedgerStateResponse {
	failures := func(list []entity.LedgerFailure) []LedgerFailureResponse {
		return Each(list, func(f *entity.LedgerFailure) LedgerFailureResponse {
			return LedgerFailureResponse{Source: f.Source, SourceID: f.SourceID, Error: f.Error, Since: f.Since}
		})
	}
	return LedgerStateResponse{StartDate: ledgerDate(s.StartDate), StartedAt: s.StartedAt,
		ClosedThrough: ledgerDate(s.ClosedThrough), FiscalStartMonth: s.FiscalMonth,
		Failures: failures(s.Failures), Missing: failures(s.Missing)}
}

type LedgerCloseCheckResponse struct {
	// Month that closes next (yyyy-mm), null before bookkeeping starts.
	Month *string `json:"month"`
	Ended bool    `json:"ended"`
	// Waiting: a document still has no journal.
	Waiting bool `json:"waiting"`
	// Banks have money moved that no completed bank reconciliation has ticked.
	Banks []string `json:"banks"`
	// Payments still waiting for a payout: a warning, not a blocker.
	ClearingCount  int    `json:"clearing_count"`
	ClearingAmount string `json:"clearing_amount"`
	Ready          bool   `json:"ready"`
}

func ToLedgerCloseCheckResponse(c *entity.CloseCheck) LedgerCloseCheckResponse {
	out := LedgerCloseCheckResponse{Ended: c.Ended, Waiting: c.Waiting, Banks: c.Banks, ClearingCount: c.ClearingCount,
		ClearingAmount: c.ClearingAmount.String(), Ready: c.Ready()}
	if c.Month != nil {
		m := c.Month.Format("2006-01")
		out.Month = &m
	}
	return out
}

// --- Accounts ----------------------------------------------------------------------

type LedgerAccountRequest struct {
	Code     string `json:"code" validate:"required,max=20"`
	Name     string `json:"name" validate:"required,max=100"`
	NameEn   string `json:"name_en" validate:"max=100"`
	Type     string `json:"type" validate:"required" enums:"receivable,inventory,other_asset,fixed_asset,payable,other_liability,long_term_liability,equity,income,cogs,expense,other_income,other_expense"`
	IsActive bool   `json:"is_active"`
}

func (r *LedgerAccountRequest) ToInput() entity.LedgerAccountInput {
	return entity.LedgerAccountInput{Code: r.Code, Name: r.Name, NameEn: r.NameEn, Type: entity.LedgerType(r.Type), IsActive: r.IsActive}
}

type LedgerAccountResponse struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Type     string `json:"type" enums:"cash_bank,receivable,inventory,other_asset,fixed_asset,payable,other_liability,long_term_liability,equity,income,cogs,expense,other_income,other_expense"`
	IsActive bool   `json:"is_active"`
	// IsSystem: the automatic journals need it, so it stays on and keeps its type.
	IsSystem bool `json:"is_system"`
	// IsControlled: only documents post to it.
	IsControlled bool `json:"is_controlled"`
	HasEntries   bool `json:"has_entries"`
	// NormalBalance is the side Balance is on when it is above 0.
	NormalBalance string `json:"normal_balance" enums:"debit,credit"`
	Balance       string `json:"balance"`
}

func ToLedgerAccountResponse(a *entity.LedgerAccount) LedgerAccountResponse {
	side := "debit"
	if a.Type.CreditNormal() {
		side = "credit"
	}
	return LedgerAccountResponse{ID: a.ID, Code: a.Code, Name: a.Name, NameEn: a.NameEn, Type: string(a.Type),
		IsActive: a.IsActive, IsSystem: a.SystemKey != nil || a.CashLinked, IsControlled: a.Controlled(),
		HasEntries: a.HasEntries, NormalBalance: side, Balance: a.Balance().String()}
}

type LedgerLinkRequest struct {
	Kind      string `json:"kind" validate:"required" enums:"expense_category"`
	RefID     string `json:"ref_id" validate:"required,uuid"`
	AccountID string `json:"account_id" validate:"required,uuid"`
}

type LedgerLinkResponse struct {
	Kind    string `json:"kind" enums:"cash_account,expense_category"`
	RefID   string `json:"ref_id"`
	RefName string `json:"ref_name"`
	// SystemKey is set on built-in expense categories.
	SystemKey string `json:"system_key"`
	AccountID string `json:"account_id"`
}

func ToLedgerLinkResponse(l *entity.LedgerLink) LedgerLinkResponse {
	return LedgerLinkResponse{Kind: string(l.Kind), RefID: l.RefID, RefName: l.RefName, SystemKey: l.SystemKey, AccountID: l.AccountID}
}

// --- Journals ------------------------------------------------------------------------

type JournalLineRequest struct {
	AccountID string `json:"account_id" validate:"required"`
	// Exactly one of Debit and Credit is above 0; "" counts as 0.
	Debit  string `json:"debit" example:"150000"`
	Credit string `json:"credit" example:""`
	Memo   string `json:"memo" validate:"max=200"`
	// BranchID is whose income or cost it is; empty is the company itself.
	BranchID string `json:"branch_id"`
}

type JournalRequest struct {
	ClientID    string               `json:"client_id" validate:"required,max=64"`
	EntryDate   string               `json:"entry_date" example:"2027-01-31"`
	Description string               `json:"description" validate:"required,max=300"`
	Lines       []JournalLineRequest `json:"lines" validate:"required,dive"`
}

func (r *JournalRequest) ToInput(dec *DecimalFields) entity.JournalInput {
	in := entity.JournalInput{ClientID: r.ClientID, EntryDate: dec.Date("entry_date", &r.EntryDate), Description: r.Description}
	amount := func(i int, side, s string) decimal.Decimal {
		if d := dec.Optional(fmt.Sprintf("lines[%d].%s", i, side), &s); d != nil {
			return *d
		}
		return decimal.Zero
	}
	for i, l := range r.Lines {
		line := entity.JournalLine{AccountID: l.AccountID, Debit: amount(i, "debit", l.Debit),
			Credit: amount(i, "credit", l.Credit), Memo: l.Memo}
		if l.BranchID != "" {
			line.BranchID = &l.BranchID
		}
		in.Lines = append(in.Lines, line)
	}
	return in
}

type JournalReverseRequest struct {
	Reason string `json:"reason" validate:"required,max=300"`
}

type JournalLineResponse struct {
	AccountID     string `json:"account_id"`
	AccountCode   string `json:"account_code"`
	AccountName   string `json:"account_name"`
	AccountNameEn string `json:"account_name_en"`
	Debit         string `json:"debit"`
	Credit        string `json:"credit"`
	Memo          string `json:"memo"`
	// BranchID is null for the company itself.
	BranchID   *string `json:"branch_id"`
	BranchName string  `json:"branch_name"`
}

type JournalResponse struct {
	ID        string `json:"id"`
	Number    string `json:"number"`
	EntryDate string `json:"entry_date"`
	Source    string `json:"source" enums:"manual,opening_balance,order_payment,order_stock,order_delivered,order_cancelled,order_refund,clearing_settlement,purchase,purchase_return,supplier_payment,cash_transaction,cash_opening,stock_adjustment,stock_opname,stock_transfer,store_sale,store_sale_return,receivable_payment,marketplace_order,marketplace_settlement,marketplace_return,year_closing"`
	// SourceID and SourceNumber are the document's.
	SourceID     *string `json:"source_id"`
	SourceNumber string  `json:"source_number"`
	// IsVoid: it undoes an earlier journal of the same document.
	IsVoid           bool      `json:"is_void"`
	Description      string    `json:"description"`
	Total            string    `json:"total"`
	ReversesID       *string   `json:"reverses_id"`
	ReversesNumber   string    `json:"reverses_number"`
	ReversedByID     *string   `json:"reversed_by_id"`
	ReversedByNumber string    `json:"reversed_by_number"`
	CreatedByName    string    `json:"created_by_name"`
	CreatedAt        time.Time `json:"created_at"`
	// Lines are empty in the list.
	Lines []JournalLineResponse `json:"lines"`
	// Branch names the branches of its lines, joined; empty is the company itself.
	Branch string `json:"branch" example:"Jakarta"`
}

func ToJournalResponse(j *entity.Journal) JournalResponse {
	return JournalResponse{ID: j.ID, Number: j.Number, EntryDate: j.EntryDate.Format(dateLayout), Source: j.Source,
		SourceID: j.SourceID, SourceNumber: j.SourceNumber, IsVoid: j.IsVoid, Description: j.Description,
		Total: j.Total.String(), ReversesID: j.ReversesID, ReversesNumber: j.ReversesNumber, ReversedByID: j.ReversedByID,
		ReversedByNumber: j.ReversedByNumber, CreatedByName: j.CreatedByName, CreatedAt: j.CreatedAt, Branch: j.Branch,
		Lines: Each(j.Lines, func(l *entity.JournalLine) JournalLineResponse {
			return JournalLineResponse{AccountID: l.AccountID, AccountCode: l.AccountCode, AccountName: l.AccountName,
				AccountNameEn: l.AccountNameEn, Debit: l.Debit.String(), Credit: l.Credit.String(), Memo: l.Memo,
				BranchID: l.BranchID, BranchName: l.BranchName}
		})}
}

type JournalListResponse struct {
	List    []JournalResponse `json:"list"`
	Page    int               `json:"page"`
	Limit   int               `json:"limit"`
	HasMore bool              `json:"has_more"`
}

// --- General ledger and statements --------------------------------------------------------

type LedgerEntryResponse struct {
	JournalID     string  `json:"journal_id"`
	JournalNumber string  `json:"journal_number"`
	EntryDate     string  `json:"entry_date"`
	Source        string  `json:"source"`
	SourceID      *string `json:"source_id"`
	SourceNumber  string  `json:"source_number"`
	IsVoid        bool    `json:"is_void"`
	Description   string  `json:"description"`
	Memo          string  `json:"memo"`
	Debit         string  `json:"debit"`
	Credit        string  `json:"credit"`
	// Balance after the line, on the account's normal side.
	Balance string `json:"balance"`
	// Branch is empty for the company itself.
	Branch string `json:"branch" example:"Jakarta"`
}

type AccountLedgerResponse struct {
	Account LedgerAccountResponse `json:"account"`
	Period  PeriodResponse        `json:"period"`
	Opening string                `json:"opening"`
	Debit   string                `json:"debit"`
	Credit  string                `json:"credit"`
	Closing string                `json:"closing"`
	Entries []LedgerEntryResponse `json:"entries"`
	Page    int                   `json:"page"`
	HasMore bool                  `json:"has_more"`
	// Shared is true when the chosen branch leaves out lines of no branch.
	Shared bool `json:"shared"`
}

func ToAccountLedgerResponse(a *entity.AccountLedger, page int) AccountLedgerResponse {
	return AccountLedgerResponse{Account: ToLedgerAccountResponse(&a.Account), Period: toPeriod(a.Period),
		Opening: a.Opening.String(), Debit: a.Debit.String(), Credit: a.Credit.String(), Closing: a.Closing.String(),
		Page: page, HasMore: a.HasMore, Shared: a.Shared, Entries: Each(a.Entries, func(e *entity.LedgerEntry) LedgerEntryResponse {
			return LedgerEntryResponse{JournalID: e.JournalID, JournalNumber: e.JournalNumber,
				EntryDate: e.EntryDate.Format(dateLayout), Source: e.Source, SourceID: e.SourceID, SourceNumber: e.SourceNumber,
				IsVoid: e.IsVoid, Description: e.Description, Memo: e.Memo, Debit: e.Debit.String(), Credit: e.Credit.String(),
				Balance: e.Balance.String(), Branch: e.Branch}
		})}
}

type TrialBalanceRowResponse struct {
	AccountID string `json:"account_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Type      string `json:"type"`
	// Opening and Closing are debits less credits: below 0 is a credit balance.
	Opening string `json:"opening"`
	Debit   string `json:"debit"`
	Credit  string `json:"credit"`
	Closing string `json:"closing"`
}

type TrialBalanceResponse struct {
	Period PeriodResponse            `json:"period"`
	Rows   []TrialBalanceRowResponse `json:"rows"`
	// Retained is the profit of earlier years, debits less credits.
	Retained      string `json:"retained"`
	OpeningDebit  string `json:"opening_debit"`
	OpeningCredit string `json:"opening_credit"`
	Debit         string `json:"debit"`
	Credit        string `json:"credit"`
	ClosingDebit  string `json:"closing_debit"`
	ClosingCredit string `json:"closing_credit"`
}

func ToTrialBalanceResponse(t *entity.TrialBalance) TrialBalanceResponse {
	return TrialBalanceResponse{Period: toPeriod(t.Period), Retained: t.Retained.String(),
		OpeningDebit: t.OpeningDebit.String(), OpeningCredit: t.OpeningCredit.String(), Debit: t.Debit.String(),
		Credit: t.Credit.String(), ClosingDebit: t.ClosingDebit.String(), ClosingCredit: t.ClosingCredit.String(),
		Rows: Each(t.Rows, func(r *entity.TrialBalanceRow) TrialBalanceRowResponse {
			return TrialBalanceRowResponse{AccountID: r.AccountID, Code: r.Code, Name: r.Name, NameEn: r.NameEn, Type: string(r.Type),
				Opening: r.Opening.String(), Debit: r.Debit.String(), Credit: r.Credit.String(), Closing: r.Closing.String()}
		})}
}

type StatementRowResponse struct {
	AccountID string `json:"account_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Amount    string `json:"amount"`
}

type StatementGroupResponse struct {
	Type  string                 `json:"type"`
	Rows  []StatementRowResponse `json:"rows"`
	Total string                 `json:"total"`
}

func toStatementRow(r *entity.StatementRow) StatementRowResponse {
	return StatementRowResponse{AccountID: r.AccountID, Code: r.Code, Name: r.Name, NameEn: r.NameEn, Amount: r.Amount.String()}
}

func toStatementGroup(g *entity.StatementGroup) StatementGroupResponse {
	return StatementGroupResponse{Type: string(g.Type), Rows: Each(g.Rows, toStatementRow), Total: g.Total.String()}
}

// BranchProfitResponse is one branch's profit, or without branch_id what
// belongs to the company itself.
type BranchProfitResponse struct {
	BranchID        *string `json:"branch_id"`
	BranchName      string  `json:"branch_name"`
	NetSales        string  `json:"net_sales"`
	GrossProfit     string  `json:"gross_profit"`
	OperatingProfit string  `json:"operating_profit"`
	NetProfit       string  `json:"net_profit"`
}

type IncomeStatementResponse struct {
	Period PeriodResponse `json:"period"`
	// Of is the branch shown, company for what belongs to none, empty for all.
	Of string `json:"of"`
	// Branches add up to the whole; empty while the store has one branch.
	Branches []BranchProfitResponse `json:"branches"`
	// Groups are income, cogs, expense, other_income and other_expense, in that order.
	Groups      []StatementGroupResponse `json:"groups"`
	NetSales    string                   `json:"net_sales"`
	GrossProfit string                   `json:"gross_profit"`
	// OperatingProfit is before other income and expenses.
	OperatingProfit string `json:"operating_profit"`
	NetProfit       string `json:"net_profit"`
}

func ToIncomeStatementResponse(s *entity.IncomeStatement) IncomeStatementResponse {
	return IncomeStatementResponse{Period: toPeriod(s.Period), Of: string(s.Of),
		Branches: Each(s.Branches, func(b *entity.BranchProfit) BranchProfitResponse {
			return BranchProfitResponse{BranchID: b.BranchID, BranchName: b.BranchName, NetSales: b.NetSales.String(),
				GrossProfit: b.GrossProfit.String(), OperatingProfit: b.Operating.String(), NetProfit: b.NetProfit.String()}
		}), Groups: Each(s.Groups, toStatementGroup),
		NetSales: s.NetSales.String(), GrossProfit: s.GrossProfit.String(), OperatingProfit: s.Operating.String(),
		NetProfit: s.NetProfit.String()}
}

type LedgerMonthResponse struct {
	// Month is yyyy-mm.
	Month  string `json:"month"`
	Income string `json:"income"`
	// Cost is everything subtracted from income.
	Cost   string `json:"cost"`
	Profit string `json:"profit"`
}

func ToLedgerMonths(ms []entity.LedgerMonth) []LedgerMonthResponse {
	return Each(ms, func(m *entity.LedgerMonth) LedgerMonthResponse {
		return LedgerMonthResponse{Month: m.Month.Format("2006-01"), Income: m.Income.String(), Cost: m.Cost.String(),
			Profit: m.Income.Sub(m.Cost).String()}
	})
}

type BalanceSheetResponse struct {
	Date        string                   `json:"date"`
	Assets      []StatementGroupResponse `json:"assets"`
	Liabilities []StatementGroupResponse `json:"liabilities"`
	Equity      StatementGroupResponse   `json:"equity"`
	// Retained is the profit of earlier years, CurrentEarnings this year's.
	Retained         string `json:"retained"`
	CurrentEarnings  string `json:"current_earnings"`
	TotalAssets      string `json:"total_assets"`
	TotalLiabilities string `json:"total_liabilities"`
	TotalEquity      string `json:"total_equity"`
	Balanced         bool   `json:"balanced"`
}

func ToBalanceSheetResponse(b *entity.BalanceSheet) BalanceSheetResponse {
	return BalanceSheetResponse{Date: b.Date.Format(dateLayout), Assets: Each(b.Assets, toStatementGroup),
		Liabilities: Each(b.Liabilities, toStatementGroup), Equity: toStatementGroup(&b.Equity), Retained: b.Retained.String(),
		CurrentEarnings: b.CurrentEarnings.String(), TotalAssets: b.TotalAssets.String(),
		TotalLiabilities: b.TotalLiabilities.String(), TotalEquity: b.TotalEquity.String(),
		Balanced: b.TotalAssets.Equal(b.TotalLiabilities.Add(b.TotalEquity))}
}

type CashFlowGroupResponse struct {
	Rows  []StatementRowResponse `json:"rows"`
	Total string                 `json:"total"`
}

type LedgerCashFlowResponse struct {
	Period    PeriodResponse        `json:"period"`
	Opening   string                `json:"opening"`
	Operating CashFlowGroupResponse `json:"operating"`
	Investing CashFlowGroupResponse `json:"investing"`
	Financing CashFlowGroupResponse `json:"financing"`
	Net       string                `json:"net"`
	Closing   string                `json:"closing"`
}

func ToLedgerCashFlowResponse(c *entity.CashFlow) LedgerCashFlowResponse {
	group := func(g *entity.CashFlowGroup) CashFlowGroupResponse {
		return CashFlowGroupResponse{Rows: Each(g.Rows, toStatementRow), Total: g.Total.String()}
	}
	return LedgerCashFlowResponse{Period: toPeriod(c.Period), Opening: c.Opening.String(), Operating: group(&c.Operating),
		Investing: group(&c.Investing), Financing: group(&c.Financing), Net: c.Net.String(), Closing: c.Closing.String()}
}

type LedgerFiscalYearRequest struct {
	StartMonth int `json:"start_month" validate:"required"`
}

type LedgerYearResponse struct {
	// Year is the one it starts in.
	Year  int    `json:"year"`
	Start string `json:"start"`
	End   string `json:"end"`
	// Profit is before closing: it stays after the closing has moved it.
	Profit       string     `json:"profit"`
	ClosedAt     *time.Time `json:"closed_at"`
	ClosedByName string     `json:"closed_by_name"`
	// JournalID is null when a closed year had nothing to move.
	JournalID     *string `json:"journal_id"`
	JournalNumber string  `json:"journal_number"`
	// Ready to close: its months and the years before are closed.
	Ready bool `json:"ready"`
}

func ToLedgerYearResponse(y *entity.LedgerYear) LedgerYearResponse {
	return LedgerYearResponse{Year: y.Year, Start: y.Start.Format(dateLayout), End: y.End.Format(dateLayout), Profit: y.Profit.String(), ClosedAt: y.ClosedAt, ClosedByName: y.ClosedByName,
		JournalID: y.JournalID, JournalNumber: y.JournalNumber, Ready: y.Ready}
}
