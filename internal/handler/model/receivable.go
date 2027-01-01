package model

import (
	"fmt"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// What customers owe the stores and pay (RFC 0029). Money is a decimal string of whole rupiah.

type ReceivableResponse struct {
	CustomerID string `json:"customer_id"`
	Customer   string `json:"customer"`
	Phone      string `json:"phone"`
	// Branch names the branches they owe, joined.
	Branch string `json:"branch" example:"Jakarta"`
	Debt   string `json:"debt"`
	// Overdue is past its due date; DueSoon falls due within 7 days.
	Overdue string `json:"overdue"`
	DueSoon string `json:"due_soon"`
	Sales   int    `json:"sales"`
	NextDue string `json:"next_due"`
}

type ReceivablesResponse struct {
	List    []ReceivableResponse `json:"list"`
	Debt    string               `json:"debt"`
	Overdue string               `json:"overdue"`
	DueSoon string               `json:"due_soon"`
}

func ToReceivablesResponse(rows []entity.Receivable, t entity.ReceivableTotals) ReceivablesResponse {
	out := ReceivablesResponse{List: make([]ReceivableResponse, len(rows)), Debt: money.String(t.Debt), Overdue: money.String(t.Overdue),
		DueSoon: money.String(t.DueSoon)}
	for i, r := range rows {
		out.List[i] = ReceivableResponse{CustomerID: r.CustomerID, Customer: r.Customer, Phone: r.Phone, Branch: r.Branch, Debt: money.String(r.Debt),
			Overdue: money.String(r.Overdue), DueSoon: money.String(r.DueSoon), Sales: r.Sales, NextDue: r.NextDue.Format(dateLayout)}
	}
	return out
}

type OpenSaleResponse struct {
	ID           string `json:"id"`
	Number       string `json:"number" example:"SO-2027-00001"`
	BranchID     string `json:"branch_id"`
	Branch       string `json:"branch"`
	BusinessDate string `json:"business_date"`
	DueDate      string `json:"due_date"`
	TotalAmount  string `json:"total_amount"`
	OwedAmount   string `json:"owed_amount"`
}

type CustomerDebtResponse struct {
	Customer StoreCustomerResponse `json:"customer"`
	// Sales they still owe, first due first.
	Sales []OpenSaleResponse `json:"sales"`
}

func ToCustomerDebtResponse(d *entity.CustomerDebt) CustomerDebtResponse {
	out := CustomerDebtResponse{Customer: ToStoreCustomerResponse(&d.Customer), Sales: make([]OpenSaleResponse, len(d.Sales))}
	for i, s := range d.Sales {
		out.Sales[i] = OpenSaleResponse{ID: s.ID, Number: s.Number, BranchID: s.BranchID, Branch: s.Branch,
			BusinessDate: s.BusinessDate.Format(dateLayout), DueDate: s.DueDate.Format(dateLayout), TotalAmount: money.String(s.TotalAmount),
			OwedAmount: money.String(s.OwedAmount)}
	}
	return out
}

type ReceivableAllocationRequest struct {
	StoreSaleID string `json:"store_sale_id" validate:"required,uuid"`
	Amount      string `json:"amount" validate:"required" example:"100000"`
}

type ReceivablePaymentRequest struct {
	// ClientID makes a repeated request give one payment.
	ClientID   string `json:"client_id" validate:"required,max=100"`
	CustomerID string `json:"customer_id" validate:"required,uuid"`
	// BranchID is whose sales it pays.
	BranchID     string  `json:"branch_id" validate:"required,uuid"`
	BusinessDate *string `json:"business_date" example:"2027-01-31"`
	Method       string  `json:"method" validate:"required,oneof=cash transfer qris" enums:"cash,transfer,qris"`
	// CashAccountID: a cash account for cash, a bank or e-wallet for the rest.
	CashAccountID string `json:"cash_account_id" validate:"required,uuid"`
	Amount        string `json:"amount" validate:"required" example:"100000"`
	Reference     string `json:"reference" validate:"max=100"`
	Notes         string `json:"notes" validate:"max=500"`
	// Allocations must add up to the amount; empty pays what is due first.
	Allocations []ReceivableAllocationRequest `json:"allocations" validate:"max=200,dive"`
}

func (r ReceivablePaymentRequest) ToEntity() (entity.ReceivablePaymentInput, error) {
	var dec DecimalFields
	in := entity.ReceivablePaymentInput{ClientID: r.ClientID, CustomerID: r.CustomerID, BranchID: r.BranchID,
		BusinessDate: dec.Date("business_date", r.BusinessDate), Method: entity.StorePayment(r.Method), CashAccountID: r.CashAccountID,
		Amount: dec.Parse("amount", r.Amount), Reference: r.Reference, Notes: r.Notes}
	for i, a := range r.Allocations {
		in.Allocations = append(in.Allocations, entity.ReceivableAllocation{StoreSaleID: a.StoreSaleID,
			Amount: dec.Parse(fmt.Sprintf("allocations[%d].amount", i), a.Amount)})
	}
	return in, dec.Err()
}

type ReceivableAllocationResponse struct {
	StoreSaleID string `json:"store_sale_id"`
	Number      string `json:"number"`
	Amount      string `json:"amount"`
}

type ReceivablePaymentResponse struct {
	ID            string `json:"id"`
	Number        string `json:"number" example:"PP-2027-00001"`
	CustomerID    string `json:"customer_id"`
	Customer      string `json:"customer"`
	BranchID      string `json:"branch_id"`
	Branch        string `json:"branch"`
	BusinessDate  string `json:"business_date"`
	Method        string `json:"method" enums:"cash,transfer,qris"`
	CashAccountID string `json:"cash_account_id"`
	CashAccount   string `json:"cash_account"`
	Amount        string `json:"amount"`
	Reference     string `json:"reference"`
	Notes         string `json:"notes"`
	Status        string `json:"status" enums:"posted,voided"`
	VoidReason    string `json:"void_reason"`
	CreatedName   string `json:"created_name"`
	CreatedAt     string `json:"created_at"`
	// Allocations are empty in a list.
	Allocations []ReceivableAllocationResponse `json:"allocations"`
}

func ToReceivablePaymentResponse(p *entity.ReceivablePayment) ReceivablePaymentResponse {
	out := ReceivablePaymentResponse{ID: p.ID, Number: p.Number, CustomerID: p.CustomerID, Customer: p.Customer, BranchID: p.BranchID, Branch: p.Branch,
		BusinessDate: p.BusinessDate.Format(dateLayout), Method: string(p.Method), CashAccountID: p.CashAccountID, CashAccount: p.CashAccount,
		Amount: money.String(p.Amount), Reference: p.Reference, Notes: p.Notes, Status: string(p.Status), VoidReason: p.VoidReason,
		CreatedName: p.CreatedName, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		Allocations: make([]ReceivableAllocationResponse, len(p.Allocations))}
	for i, a := range p.Allocations {
		out.Allocations[i] = ReceivableAllocationResponse{StoreSaleID: a.StoreSaleID, Number: a.Number, Amount: money.String(a.Amount)}
	}
	return out
}

type ReceivablePaymentListResponse struct {
	List       []ReceivablePaymentResponse    `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToReceivablePaymentListResponse(r *entity.ReceivablePaymentList, page, limit int) ReceivablePaymentListResponse {
	out := ReceivablePaymentListResponse{List: make([]ReceivablePaymentResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i := range r.Items {
		out.List[i] = ToReceivablePaymentResponse(&r.Items[i])
	}
	return out
}
