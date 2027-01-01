package entity

import "time"

// Emails to customers (RFC 0020).

type EmailKind string

const (
	EmailVerify        EmailKind = "verify_email"
	EmailResetPassword EmailKind = "reset_password"

	EmailOrderPlaced EmailKind = "order_placed"
	EmailOrderPaid   EmailKind = "order_paid"
	// EmailOrderShipped carries the tracking number.
	EmailOrderShipped EmailKind = "order_shipped"
	// EmailOrderCancelled is for an order cancelled or not paid in time.
	EmailOrderCancelled EmailKind = "order_cancelled"
	// EmailCancelRefused: the store goes on with the order; Detail is why.
	EmailCancelRefused EmailKind = "cancel_refused"
	// EmailTransferRejected: the store did not find the bank transfer; Detail is why.
	EmailTransferRejected EmailKind = "transfer_rejected"
	// EmailRefundDue: money goes back without a cancellation, or the account
	// given for it was refused.
	EmailRefundDue EmailKind = "refund_due"
	// EmailRefundSent: Detail is the amount.
	EmailRefundSent EmailKind = "refund_sent"
)

type EmailStatus string

const (
	EmailPending EmailStatus = "pending"
	EmailSent    EmailStatus = "sent"
	// EmailFailed was refused, or tried too often.
	EmailFailed EmailStatus = "failed"
	// EmailSkipped was no longer true when its turn came.
	EmailSkipped EmailStatus = "skipped"
)

func (s EmailStatus) Valid() bool {
	switch s {
	case EmailPending, EmailSent, EmailFailed, EmailSkipped:
		return true
	}
	return false
}

type Email struct {
	ID         string
	Kind       EmailKind
	OrderID    *string
	CustomerID *string
	LinkID     *string
	ToEmail    string
	// Locale empty takes the order's language.
	Locale    string
	Detail    string
	Status    EmailStatus
	Attempts  int
	NextTryAt time.Time
	SentAt    *time.Time
	Error     string
	CreatedAt time.Time
	// OrderNo is only read in lists.
	OrderNo *string
}

type EmailFilter struct {
	Statuses []EmailStatus
	// Query matches the start of the address, or the order number.
	Query string
	Page  int
	Limit int
}

type LinkPurpose string

const (
	LinkVerifyEmail   LinkPurpose = "verify_email"
	LinkResetPassword LinkPurpose = "reset_password"
)

// CustomerLink is a one-time link sent to a customer's address.
type CustomerLink struct {
	ID         string
	CustomerID string
	Purpose    LinkPurpose
	// Email is where it was sent; it proves nothing about another address.
	Email     string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}
