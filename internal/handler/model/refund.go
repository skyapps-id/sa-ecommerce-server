package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type BankResponse struct {
	Code string `json:"code" example:"014"`
	Name string `json:"name" example:"BCA"`
}

type BankAccountRequest struct {
	BankCode      string `json:"bank_code" validate:"max=10" example:"014"`
	AccountNumber string `json:"account_number" validate:"max=40" example:"1234567890"`
	AccountHolder string `json:"account_holder" validate:"max=100" example:"SITI AMINAH"`
}

func (r BankAccountRequest) ToInput() usecase.RefundAccountInput {
	return usecase.RefundAccountInput{BankCode: r.BankCode, AccountNumber: r.AccountNumber, AccountHolder: r.AccountHolder}
}

type SaveBankAccountRequest struct {
	BankAccountRequest
	// IsDefault makes this the default; the default cannot be unset, only replaced.
	IsDefault bool `json:"is_default"`
}

type BankAccountResponse struct {
	ID            string `json:"id"`
	BankCode      string `json:"bank_code"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
	IsDefault     bool   `json:"is_default"`
}

func ToBankAccountResponse(a *entity.BankAccount) BankAccountResponse {
	return BankAccountResponse{ID: a.ID, BankCode: a.BankCode, BankName: a.BankName, AccountNumber: a.AccountNumber,
		AccountHolder: a.AccountHolder, IsDefault: a.IsDefault}
}

// RefundAccountRequest names a saved account, or a new one.
type RefundAccountRequest struct {
	BankAccountID string `json:"bank_account_id" validate:"omitempty,uuid"`
	BankAccountRequest
	// Save keeps a new account with the signed-in customer.
	Save bool `json:"save"`
}

func (r RefundAccountRequest) ToInput() usecase.RefundAccountInput {
	in := r.BankAccountRequest.ToInput()
	in.BankAccountID, in.Save = r.BankAccountID, r.Save
	return in
}

type RejectRefundAccountRequest struct {
	Reason string `json:"reason" validate:"required,max=300" example:"Nama pemilik tidak cocok"`
}

// OrderRefundInfoResponse is how far an order's refund is.
type OrderRefundInfoResponse struct {
	// Status: waiting_account asks the shopper where to send it, ready waits for the store.
	Status string `json:"status" enums:"waiting_account,ready,done"`
	// Amount to give back, or given back once done.
	Amount string `json:"amount" example:"150000"`
	// Account is null until known, and when the money went back through the gateway.
	Account *RefundAccountResponse `json:"account"`
	// DoneOn is the day the last of it was sent (YYYY-MM-DD).
	DoneOn *string `json:"done_on"`
	// ViaGateway: it went back the way it was paid.
	ViaGateway bool `json:"via_gateway"`
}

type RefundAccountResponse struct {
	BankCode string `json:"bank_code"`
	BankName string `json:"bank_name"`
	// AccountNumber shows only the last four digits to shoppers; admins see all.
	AccountNumber string `json:"account_number" example:"•••• 7890"`
	AccountHolder string `json:"account_holder"`
	// RejectReason: why the store asks for another account.
	RejectReason string `json:"reject_reason"`
}

func toRefundInfo(o *entity.Order, full bool) *OrderRefundInfoResponse {
	state := o.RefundState()
	if state == "" {
		return nil
	}
	out := &OrderRefundInfoResponse{Status: string(state)}
	if m := o.Money; m != nil {
		out.Amount = money.String(m.Suggested)
		if n := len(m.Refunds); state == entity.RefundDone && n > 0 {
			out.Amount = money.String(m.Refunded)
			out.DoneOn = new(m.Refunds[n-1].RefundDate.Format(dateLayout))
			out.ViaGateway = m.Refunds[n-1].Via == entity.RefundGateway
		}
	}
	if a := o.RefundAccount; a != nil && !out.ViaGateway {
		number := a.AccountNumber
		if !full {
			number = entity.MaskAccount(number)
		}
		out.Account = &RefundAccountResponse{BankCode: a.BankCode, BankName: a.BankName, AccountNumber: number,
			AccountHolder: a.AccountHolder, RejectReason: a.RejectReason}
	}
	return out
}

type RefundRowResponse struct {
	OrderNo     string  `json:"order_no"`
	OrderStatus string  `json:"order_status"`
	CustomerID  *string `json:"customer_id"`
	ContactName string  `json:"contact_name"`
	Phone       string  `json:"phone"`
	Status      string  `json:"status" enums:"waiting_account,ready,done"`
	Amount      string  `json:"amount"`
	// At is when the refund came up, or when it was made.
	At            time.Time `json:"at"`
	Reason        string    `json:"reason"`
	BankName      string    `json:"bank_name"`
	AccountNumber string    `json:"account_number"`
	AccountHolder string    `json:"account_holder"`
	RejectReason  string    `json:"reject_reason"`
	// Via and the fields below are empty until it is done.
	Via         string `json:"via" enums:"account,gateway"`
	CashAccount string `json:"cash_account"`
	Note        string `json:"note"`
	Branch      string `json:"branch" example:"Jakarta"`
}

type RefundListResponse struct {
	List       []RefundRowResponse            `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToRefundListResponse(rows []entity.RefundRow, page, limit int, more bool) RefundListResponse {
	out := RefundListResponse{List: make([]RefundRowResponse, len(rows)), Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i, r := range rows {
		out.List[i] = RefundRowResponse{OrderNo: r.OrderNo, OrderStatus: string(r.OrderStatus), CustomerID: r.CustomerID,
			ContactName: r.ContactName, Phone: r.Phone, Status: string(r.Status), Amount: money.String(r.Amount), At: r.At,
			Reason: r.Reason, BankName: r.BankName, AccountNumber: r.AccountNumber, AccountHolder: r.AccountHolder,
			RejectReason: r.RejectReason, Via: r.Via, CashAccount: r.CashAccount, Note: r.Note, Branch: r.Branch}
	}
	return out
}

// OrderEventResponse is one line about an order that was placed or changed.
type OrderEventResponse struct {
	OrderNo     string     `json:"order_no"`
	Status      string     `json:"status"`
	ContactName string     `json:"contact_name"`
	Total       string     `json:"total"`
	NeedsRefund bool       `json:"needs_refund"`
	CreatedAt   time.Time  `json:"created_at"`
	PaidAt      *time.Time `json:"paid_at"`
}
