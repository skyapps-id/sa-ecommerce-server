package usecase

import (
	"context"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// TransferUsecase keeps the bank accounts shoppers may send money to (RFC 0030).
type TransferUsecase interface {
	TransferAccounts
	// Settings also lists every bank account, usable or not, to choose from.
	Settings(ctx context.Context) (*entity.TransferSettings, []entity.CashAccount, error)
	Save(ctx context.Context, in entity.TransferSettings) error
}

// TransferAccounts are the accounts offered now, in the order chosen; none
// while transfers are off.
type TransferAccounts interface {
	Accounts(ctx context.Context) ([]entity.CashAccount, error)
}

// TransferProof is the shopper saying the money was sent. Image was checked to
// be one of ContentType.
type TransferProof struct {
	SenderName  string
	ContentType string
	Image       []byte
}

// OrderTransfers follows the transfers of orders.
type OrderTransfers interface {
	// SubmitTransfer keeps the shopper's proof. The order then waits for the
	// store instead of expiring.
	SubmitTransfer(ctx context.Context, orderNo string, access OrderAccess, in TransferProof) (*entity.Order, error)
	// ReceiveTransfer: the money is in the account. amount nil means exactly
	// what was asked; less is taken off the order, more than the bill is other income.
	ReceiveTransfer(ctx context.Context, orderNo, adminID string, amount *decimal.Decimal) (*entity.Order, error)
	// RejectTransfer: the money is not there. The shopper reads the reason and
	// gets new time to pay.
	RejectTransfer(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error)
	// TransferProof is the shopper's picture, for staff.
	TransferProof(ctx context.Context, orderNo string) (contentType string, image []byte, err error)
}
