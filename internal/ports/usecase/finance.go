package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// FinanceUsecase is RFC 0012 §3–7: cash transactions, gateway payouts and bank
// reconciliation. actor is the signed-in admin.
type FinanceUsecase interface {
	Categories(ctx context.Context, activeOnly bool) ([]entity.ExpenseCategory, error)
	// SaveCategory creates (id "") or edits a category; none is ever deleted.
	SaveCategory(ctx context.Context, id, name string, active bool) (*entity.ExpenseCategory, error)

	// TransactionAccounts are the accounts account_out and account_in may name.
	TransactionAccounts(ctx context.Context) ([]entity.LedgerAccount, error)
	ListTransactions(ctx context.Context, f entity.CashTransactionFilter) (*entity.CashTransactionList, error)
	GetTransaction(ctx context.Context, id string) (*entity.CashTransaction, error)
	// CreateTransaction posts at once; the same client_id returns the first one.
	CreateTransaction(ctx context.Context, actor string, in entity.CashTransactionInput) (*entity.CashTransaction, error)
	VoidTransaction(ctx context.Context, actor, id, reason string) (*entity.CashTransaction, error)

	Channels(ctx context.Context) ([]entity.PaymentChannel, error)
	SaveChannel(ctx context.Context, id string, in entity.PaymentChannel) (*entity.PaymentChannel, error)

	// Outstanding is what each channel still has to pay out.
	Outstanding(ctx context.Context) ([]entity.ClearingOutstanding, error)
	PendingItems(ctx context.Context, provider, channelID string) (items []entity.ClearingItem, hasMore bool, err error)
	ListSettlements(ctx context.Context, f entity.ClearingFilter) (*entity.ClearingSettlementList, error)
	GetSettlement(ctx context.Context, id string) (*entity.ClearingSettlement, error)
	CreateSettlement(ctx context.Context, actor string, in entity.ClearingSettlementInput) (*entity.ClearingSettlement, error)
	CancelSettlement(ctx context.Context, actor, id, reason string) (*entity.ClearingSettlement, error)

	ListReconciliations(ctx context.Context, f entity.ReconciliationFilter) (*entity.BankReconciliationList, error)
	GetReconciliation(ctx context.Context, id string) (*entity.BankReconciliation, error)
	ReconciliationEntries(ctx context.Context, id string, page, limit int) (*entity.CashEntryList, error)
	CreateReconciliation(ctx context.Context, actor string, in entity.BankReconciliationInput) (*entity.BankReconciliation, error)
	UpdateReconciliation(ctx context.Context, id string, in entity.BankReconciliationInput) (*entity.BankReconciliation, error)
	DeleteReconciliation(ctx context.Context, id string) error
	Tick(ctx context.Context, id string, in entity.ReconciliationTickInput) (*entity.BankReconciliation, error)
	// Adjust records a bank charge or interest found on the statement, and ticks it.
	Adjust(ctx context.Context, actor, id string, in entity.ReconciliationAdjustInput) (*entity.BankReconciliation, error)
	Complete(ctx context.Context, actor, id string) (*entity.BankReconciliation, error)
	Reopen(ctx context.Context, id string) (*entity.BankReconciliation, error)
}

// OrderMoney ties an order's payments and refunds to the cash book (RFC 0012
// §5–6); the order flow calls it in its own transaction.
type OrderMoney interface {
	// Received records a payment that just became paid: waiting for a payout,
	// or straight into the channel's account.
	Received(ctx context.Context, tx *gorm.DB, o *entity.Order, p *entity.Payment) error
	// Refund records money going back to the shopper.
	Refund(ctx context.Context, tx *gorm.DB, actor string, o *entity.Order, in entity.OrderRefundInput) (*entity.OrderRefund, error)
	// Of is what an order received and gave back; tx may be nil.
	Of(ctx context.Context, tx *gorm.DB, o *entity.Order) (*entity.OrderMoney, error)
}

// CashBooking writes cash transactions for another book, in its transaction.
type CashBooking interface {
	// BookCash gives the new transaction's id.
	BookCash(ctx context.Context, tx *gorm.DB, actor string, in entity.CashTransactionInput) (id string, err error)
	VoidCash(ctx context.Context, tx *gorm.DB, actor, id, reason string) error
}
