package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// MailStatusResponse is how the store sends email (RFC 0020).
type MailStatusResponse struct {
	// Provider is "sandbox" while emails are only kept to read, not sent.
	Provider  string `json:"provider" enums:"sandbox,mailjet,smtp"`
	FromEmail string `json:"from_email"`
	FromName  string `json:"from_name"`
	// ReplyTo is the store's own address; empty when it has none.
	ReplyTo string `json:"reply_to"`
	// MailboxURL is where the sandbox shows its emails.
	MailboxURL string `json:"mailbox_url,omitempty"`
}

func ToMailStatusResponse(s *usecase.MailStatus, mailboxURL string) MailStatusResponse {
	return MailStatusResponse{Provider: s.Provider, FromEmail: s.FromEmail, FromName: s.FromName, ReplyTo: s.ReplyTo,
		MailboxURL: mailboxURL}
}

type TestEmailRequest struct {
	To string `json:"to" validate:"required,email,max=254"`
}

type EmailResponse struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind" enums:"verify_email,reset_password,order_placed,order_paid,order_shipped,order_cancelled,cancel_refused,transfer_rejected,refund_due,refund_sent"`
	To       string     `json:"to"`
	OrderNo  *string    `json:"order_no"`
	Status   string     `json:"status" enums:"pending,sent,failed,skipped"`
	Attempts int        `json:"attempts"`
	SentAt   *time.Time `json:"sent_at"`
	// Error is why the last attempt failed, or why it was skipped.
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"created_at"`
}

type EmailListResponse struct {
	List       []EmailResponse                `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToEmailListResponse(rows []entity.Email, page, limit int, more bool) EmailListResponse {
	out := EmailListResponse{List: make([]EmailResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i, e := range rows {
		out.List[i] = EmailResponse{ID: e.ID, Kind: string(e.Kind), To: e.ToEmail, OrderNo: e.OrderNo, Status: string(e.Status),
			Attempts: e.Attempts, SentAt: e.SentAt, Error: e.Error, CreatedAt: e.CreatedAt}
	}
	return out
}
