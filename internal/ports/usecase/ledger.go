package usecase

import (
	"context"
	"time"

	"sa-ecommerce/server/internal/entity"
)

// LedgerUsecase is RFC 0017: chart of accounts, journals, general ledger and
// financial statements. actor is the signed-in admin.
type LedgerUsecase interface {
	State(ctx context.Context) (*entity.LedgerState, error)
	// SetStart chooses the day bookkeeping starts (nil: off), until it has. From
	// a day in the past, the documents since then get their journals too.
	SetStart(ctx context.Context, day *time.Time) (*entity.LedgerState, error)
	// CheckClose looks at the month that closes next.
	CheckClose(ctx context.Context) (*entity.CloseCheck, error)
	// Close closes the next open month, which must be day's.
	Close(ctx context.Context, day time.Time) (*entity.LedgerState, error)
	// Reopen opens the last closed month again.
	Reopen(ctx context.Context) (*entity.LedgerState, error)
	// SetFiscalMonth chooses the month a year starts in, while no year is closed.
	SetFiscalMonth(ctx context.Context, month int) (*entity.LedgerState, error)
	// Years are the fiscal years of the books, newest first.
	Years(ctx context.Context) ([]entity.LedgerYear, error)
	// CloseYear moves the year's profit to retained earnings.
	CloseYear(ctx context.Context, actor string, year int) ([]entity.LedgerYear, error)
	// ReopenYear undoes the last yearly closing.
	ReopenYear(ctx context.Context, actor string, year int) ([]entity.LedgerYear, error)

	Accounts(ctx context.Context) ([]entity.LedgerAccount, error)
	// SaveAccount creates (id "") or edits an account.
	SaveAccount(ctx context.Context, id string, in entity.LedgerAccountInput) (*entity.LedgerAccount, error)
	DeleteAccount(ctx context.Context, id string) error
	Links(ctx context.Context) ([]entity.LedgerLink, error)
	SaveLink(ctx context.Context, l entity.LedgerLink) ([]entity.LedgerLink, error)

	Journals(ctx context.Context, f entity.JournalFilter) (*entity.JournalList, error)
	Journal(ctx context.Context, id string) (*entity.Journal, error)
	// CreateJournal posts at once; the same client_id returns the first one.
	CreateJournal(ctx context.Context, actor string, in entity.JournalInput) (*entity.Journal, error)
	// ReverseJournal undoes a manual journal with an opposite one dated today.
	ReverseJournal(ctx context.Context, actor, id, reason string) (*entity.Journal, error)

	AccountLedger(ctx context.Context, id string, from, to *time.Time, page, limit int) (*entity.AccountLedger, error)
	TrialBalance(ctx context.Context, from, to *time.Time) (*entity.TrialBalance, error)
	IncomeStatement(ctx context.Context, from, to *time.Time, whose entity.ProfitOf) (*entity.IncomeStatement, error)
	// Months are the last twelve, or those since the books began; oldest first.
	Months(ctx context.Context) ([]entity.LedgerMonth, error)
	CashFlow(ctx context.Context, from, to *time.Time) (*entity.CashFlow, error)
	BalanceSheet(ctx context.Context, day *time.Time) (*entity.BalanceSheet, error)

	// Sync writes the journals of waiting documents; more asks to be called again.
	Sync(ctx context.Context) (posted int, more bool, err error)
}
