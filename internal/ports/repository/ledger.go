package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// LedgerRepository is RFC 0017. Reads take a nil tx outside a transaction.
type LedgerRepository interface {
	State(ctx context.Context, tx *gorm.DB) (*entity.LedgerState, error)
	// LockState puts writers in line; ok is false when skip is set and another
	// writer holds it.
	LockState(ctx context.Context, tx *gorm.DB, skip bool) (s *entity.LedgerState, ok bool, err error)
	// Freeze makes every later read of tx see one moment; it must come first.
	Freeze(ctx context.Context, tx *gorm.DB) error
	SetStartDate(ctx context.Context, tx *gorm.DB, day *time.Time) error
	SetStarted(ctx context.Context, tx *gorm.DB, at time.Time) error
	SetClosedThrough(ctx context.Context, tx *gorm.DB, day *time.Time) error
	SetFiscalMonth(ctx context.Context, tx *gorm.DB, month int) error
	Failures(ctx context.Context, limit int) ([]entity.LedgerFailure, error)

	Accounts(ctx context.Context, tx *gorm.DB) ([]entity.LedgerAccount, error)
	Account(ctx context.Context, tx *gorm.DB, id string) (*entity.LedgerAccount, error)
	SaveAccount(ctx context.Context, tx *gorm.DB, a *entity.LedgerAccount, create bool) error
	DeleteAccount(ctx context.Context, tx *gorm.DB, id string) error
	Links(ctx context.Context, tx *gorm.DB) ([]entity.LedgerLink, error)
	// Unlinked are the cash accounts and expense categories without an account yet.
	Unlinked(ctx context.Context, tx *gorm.DB) ([]entity.LedgerLink, error)
	SaveLink(ctx context.Context, tx *gorm.DB, l entity.LedgerLink) error

	// Enqueue puts a document in line for its journal; only JournalPosting calls it.
	Enqueue(ctx context.Context, tx *gorm.DB, source, id string, void bool, movementID *string) error
	// Missing are documents without a journal that nobody put in line, oldest first.
	Missing(ctx context.Context, limit int) ([]entity.LedgerFailure, error)
	// Booked reports whether a document has this journal already.
	Booked(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (bool, error)
	// Due takes waiting documents, oldest first; more is set when some were left.
	Due(ctx context.Context, tx *gorm.DB, now time.Time, limit int) (events []entity.LedgerEvent, more bool, err error)
	// Waiting reports whether a document still has no journal.
	Waiting(ctx context.Context, tx *gorm.DB) (bool, error)
	Done(ctx context.Context, tx *gorm.DB, ids []int64) error
	Fail(ctx context.Context, tx *gorm.DB, ids []int64, reason string, now time.Time) error
	ClearQueue(ctx context.Context, tx *gorm.DB) error
	// Requeue queues every document dated on or after day again.
	Requeue(ctx context.Context, tx *gorm.DB, day time.Time) error

	Facts(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (*entity.LedgerFacts, error)
	Opening(ctx context.Context, tx *gorm.DB) (*entity.LedgerOpening, error)

	CreateJournal(ctx context.Context, tx *gorm.DB, j *entity.Journal) error
	Journal(ctx context.Context, tx *gorm.DB, id string) (*entity.Journal, error)
	JournalByClientID(ctx context.Context, clientID string) (*entity.Journal, error)
	// JournalOf is a document's own journal, not its void.
	JournalOf(ctx context.Context, tx *gorm.DB, source, sourceID string) (*entity.Journal, error)
	Journals(ctx context.Context, f entity.JournalFilter) (*entity.JournalList, error)

	// Sums is every account's movement before from (P&L accounts since the
	// year of from began) and from there to to.
	Sums(ctx context.Context, p entity.Period) ([]entity.LedgerSum, error)
	// ProfitSums is what the P&L accounts of whose moved in the period, without
	// what yearly closings booked.
	ProfitSums(ctx context.Context, p entity.Period, whose entity.ProfitOf) ([]entity.LedgerSum, error)
	// BranchSums is the same by branch and type of account; every branch has a row.
	BranchSums(ctx context.Context, p entity.Period) ([]entity.BranchSum, error)
	// ProfitLines undo the P&L accounts' movement in the period, by account and branch.
	ProfitLines(ctx context.Context, tx *gorm.DB, p entity.Period) ([]entity.JournalLine, error)
	// Years are the fiscal years from..to with their profit before closing.
	Years(ctx context.Context, tx *gorm.DB, from, to int) ([]entity.LedgerYear, error)
	AddYear(ctx context.Context, tx *gorm.DB, y entity.LedgerYear, by *string) error
	DeleteYear(ctx context.Context, tx *gorm.DB, year int) error
	// Months is income and cost of each month from..to, first days, also the empty ones.
	Months(ctx context.Context, p entity.Period) ([]entity.LedgerMonth, error)
	// ProfitBefore is all profit up to day (excluded), credits less debits.
	ProfitBefore(ctx context.Context, day time.Time) (entity.LedgerSum, error)
	// CashCounterparts is what was on the other side of cash & bank lines, by
	// account; Debit and Credit are the other side's.
	CashCounterparts(ctx context.Context, p entity.Period) ([]entity.LedgerSum, error)
	// UnreconciledBanks are bank accounts with money moved in the period that no
	// completed reconciliation has ticked.
	UnreconciledBanks(ctx context.Context, p entity.Period) ([]string, error)
	// ClearingUpTo is what gateways still owed for payments up to day.
	ClearingUpTo(ctx context.Context, day time.Time) (count int, amount decimal.Decimal, err error)
	// AccountSum is one account over the period, of the chosen branch if any;
	// shared is true when that leaves out lines of no branch.
	AccountSum(ctx context.Context, accountID string, p entity.Period) (sum entity.LedgerSum, shared bool, err error)
	// Entries is one page of an account's lines, of the chosen branch if any, with skipped the sum of the
	// lines on the pages before.
	Entries(ctx context.Context, accountID string, p entity.Period, page, limit int) (rows []entity.LedgerEntry, skipped entity.LedgerSum, more bool, err error)
}
