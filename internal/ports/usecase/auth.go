package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// AuthUsecase signs admins and customers in and out (RFC 0006).
type AuthUsecase interface {
	AdminLogin(ctx context.Context, email, password string, client entity.Client) (*entity.Admin, *entity.SessionToken, error)
	// AdminAuthenticate answers UNAUTHORIZED for a missing, expired or
	// deactivated session.
	AdminAuthenticate(ctx context.Context, token string) (*entity.Authenticated[entity.Admin], error)
	CreateAdmin(ctx context.Context, email, name, password string) (*entity.Admin, error)

	CustomerRegister(ctx context.Context, in entity.Customer, password string, client entity.Client) (*entity.Customer, *entity.SessionToken, error)
	CustomerLogin(ctx context.Context, email, password string, client entity.Client) (*entity.Customer, *entity.SessionToken, error)
	CustomerAuthenticate(ctx context.Context, token string) (*entity.Authenticated[entity.Customer], error)

	// ForgotPassword emails a link to set a new password. It answers the same
	// for an address without an account.
	ForgotPassword(ctx context.Context, email string, client entity.Client) error
	// ResetPassword spends such a link and signs the customer out everywhere;
	// LINK_INVALID when it cannot be used any more.
	ResetPassword(ctx context.Context, link, password string) error
	// SendVerification emails the customer a new link; nothing when already verified.
	SendVerification(ctx context.Context, customerID string, client entity.Client) error
	// VerifyEmail spends such a link. Opening it twice is fine.
	VerifyEmail(ctx context.Context, link string) error

	// Logout ends one session of either kind; unknown tokens are not an error.
	Logout(ctx context.Context, token string) error
}

// AccountUsecase is the signed-in customer's own data.
type AccountUsecase interface {
	Get(ctx context.Context, customerID string) (*entity.Customer, error)
	UpdateProfile(ctx context.Context, customerID, name string, phone *string) (*entity.Customer, error)
	// ChangePassword signs out every other session (keepSessionID stays).
	ChangePassword(ctx context.Context, customerID, keepSessionID, current, next string) error

	ListAddresses(ctx context.Context, customerID string) ([]entity.Address, error)
	CreateAddress(ctx context.Context, customerID string, in entity.Address) (*entity.Address, error)
	UpdateAddress(ctx context.Context, customerID string, in entity.Address) (*entity.Address, error)
	DeleteAddress(ctx context.Context, customerID, id string) error
	// CheckAddress cleans an address without saving it (guest checkout); the
	// label is not required.
	// CheckAddress validates an address typed at checkout; needPin makes the map pin required.
	CheckAddress(ctx context.Context, in entity.Address, needPin bool) (entity.Address, error)
	// FindAddress returns one of the customer's saved addresses.
	FindAddress(ctx context.Context, customerID, id string) (*entity.Address, error)

	// Bank accounts refunds go to (RFC 0019).
	ListBankAccounts(ctx context.Context, customerID string) ([]entity.BankAccount, error)
	FindBankAccount(ctx context.Context, customerID, id string) (*entity.BankAccount, error)
	// DefaultBankAccount is nil when the customer saved none.
	DefaultBankAccount(ctx context.Context, tx *gorm.DB, customerID string) (*entity.BankAccount, error)
	SaveBankAccount(ctx context.Context, customerID string, in entity.BankAccount) (*entity.BankAccount, error)
	DeleteBankAccount(ctx context.Context, customerID, id string) error
	// CheckBankAccount cleans one without saving it.
	CheckBankAccount(in entity.BankAccount) (entity.BankAccount, error)
}
