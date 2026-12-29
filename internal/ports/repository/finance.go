package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// FinanceRepository stores cash transactions, payouts, order refunds and bank
// reconciliations (RFC 0012 §3–7). Single reads return ErrRecordNotFound.
type FinanceRepository interface {
	ListCategories(ctx context.Context, activeOnly bool) ([]entity.ExpenseCategory, error)
	GetCategory(ctx context.Context, tx *gorm.DB, id string) (*entity.ExpenseCategory, error)
	CategoryByKey(ctx context.Context, tx *gorm.DB, key string) (*entity.ExpenseCategory, error)
	SaveCategory(ctx context.Context, tx *gorm.DB, c *entity.ExpenseCategory, create bool) error

	ListTransactions(ctx context.Context, f entity.CashTransactionFilter) (*entity.CashTransactionList, error)
	// GetTransaction locks the row when tx is given.
	GetTransaction(ctx context.Context, tx *gorm.DB, id string) (*entity.CashTransaction, error)
	TransactionByClientID(ctx context.Context, clientID string) (*entity.CashTransaction, error)
	CreateTransaction(ctx context.Context, tx *gorm.DB, t *entity.CashTransaction) error
	VoidTransaction(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error

	ListChannels(ctx context.Context) ([]entity.PaymentChannel, error)
	GetChannel(ctx context.Context, tx *gorm.DB, id string) (*entity.PaymentChannel, error)
	// EnsureChannel returns the channel of a gateway method, adding it the first time.
	EnsureChannel(ctx context.Context, tx *gorm.DB, provider, method, label string) (*entity.PaymentChannel, error)
	UpdateChannel(ctx context.Context, tx *gorm.DB, c *entity.PaymentChannel) error
	// SetPaymentChannel stamps a paid payment with how its money arrives.
	SetPaymentChannel(ctx context.Context, tx *gorm.DB, paymentID, channelID string, requiresClearing bool, paid time.Time) error

	// Outstanding sums what waits for a payout per channel; items dated before aged are counted apart.
	Outstanding(ctx context.Context, aged time.Time) ([]entity.ClearingOutstanding, error)
	// PendingItems lists waiting items oldest first; hasMore when limit cut them.
	PendingItems(ctx context.Context, provider, channelID string, limit int) (items []entity.ClearingItem, hasMore bool, err error)
	// LockItems locks the given items that still wait for a payout.
	LockItems(ctx context.Context, tx *gorm.DB, paymentIDs, refundIDs []string) ([]entity.ClearingItem, error)
	ListSettlements(ctx context.Context, f entity.ClearingFilter) (*entity.ClearingSettlementList, error)
	// GetSettlement loads the lines, and locks the row when tx is given.
	GetSettlement(ctx context.Context, tx *gorm.DB, id string) (*entity.ClearingSettlement, error)
	SettlementByClientID(ctx context.Context, clientID string) (*entity.ClearingSettlement, error)
	// CreateSettlement saves the payout with its lines and marks the items paid out.
	CreateSettlement(ctx context.Context, tx *gorm.DB, s *entity.ClearingSettlement) error
	// CancelSettlement puts the items back to waiting.
	CancelSettlement(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error

	// OrderPaid sums an order's paid payments.
	OrderPaid(ctx context.Context, tx *gorm.DB, orderID string) (decimal.Decimal, error)
	// LastPaid is the order's latest paid payment.
	LastPaid(ctx context.Context, tx *gorm.DB, orderID string) (paymentID string, channelID *string, requiresClearing bool, err error)
	OrderRefunds(ctx context.Context, tx *gorm.DB, orderID string) ([]entity.OrderRefund, error)
	CreateRefund(ctx context.Context, tx *gorm.DB, r *entity.OrderRefund) error

	ListReconciliations(ctx context.Context, f entity.ReconciliationFilter) (*entity.BankReconciliationList, error)
	// GetReconciliation locks the row when tx is given.
	GetReconciliation(ctx context.Context, tx *gorm.DB, id string) (*entity.BankReconciliation, error)
	LatestCompleted(ctx context.Context, tx *gorm.DB, accountID string) (*entity.BankReconciliation, error)
	CreateReconciliation(ctx context.Context, tx *gorm.DB, r *entity.BankReconciliation, actor string) error
	SaveReconciliation(ctx context.Context, tx *gorm.DB, r *entity.BankReconciliation) error
	DeleteReconciliation(ctx context.Context, tx *gorm.DB, id string) error
	// ReconciliationEntries lists what can be ticked in a draft (its own ticks
	// included), or what a completed one ticked; oldest first.
	ReconciliationEntries(ctx context.Context, r *entity.BankReconciliation, page, limit int) (*entity.CashEntryList, error)
	// Tick adds entries of the account up to the statement date that no
	// reconciliation holds; ids nil means all of them.
	Tick(ctx context.Context, tx *gorm.DB, r *entity.BankReconciliation, ids []string) error
	Untick(ctx context.Context, tx *gorm.DB, r *entity.BankReconciliation, ids []string) error
	// UntickAfter drops ticks dated after the statement.
	UntickAfter(ctx context.Context, tx *gorm.DB, id string, day time.Time) error
}
