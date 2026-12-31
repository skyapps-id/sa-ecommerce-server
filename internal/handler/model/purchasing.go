package model

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// Purchasing & cash accounts (RFC 0011, RFC 0012 §1). Money is a decimal
// string of whole rupiah; unit prices may carry 2 decimals.

func price(d decimal.Decimal) string { return d.Round(2).String() }

func orZero(dec *DecimalFields, field, s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	return dec.Parse(field, s)
}

// --- Cash accounts ------------------------------------------------------------------

type CashAccountRequest struct {
	// BranchID: empty for an account every branch shares.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
	Code     string `json:"code" validate:"required,max=20" example:"BCA"`
	Name     string `json:"name" validate:"required,max=100" example:"Rekening BCA"`
	// Type: cash is physical money and never goes below 0.
	Type          string `json:"type" validate:"required,oneof=cash bank ewallet" enums:"cash,bank,ewallet"`
	BankName      string `json:"bank_name" validate:"max=100"`
	AccountNumber string `json:"account_number" validate:"max=50"`
	AccountHolder string `json:"account_holder" validate:"max=100"`
	// OpeningBalance is read only when creating.
	OpeningBalance string `json:"opening_balance" example:"0"`
}

func (r CashAccountRequest) ToEntity() (entity.CashAccountInput, error) {
	var dec DecimalFields
	in := entity.CashAccountInput{BranchID: r.BranchID, Code: r.Code, Name: r.Name, Type: entity.CashAccountType(r.Type),
		BankName: r.BankName, AccountNumber: r.AccountNumber, AccountHolder: r.AccountHolder,
		Opening: orZero(&dec, "opening_balance", r.OpeningBalance)}
	return in, dec.Err()
}

type CashAccountResponse struct {
	ID string `json:"id"`
	// BranchID is empty for an account every branch shares.
	BranchID      string `json:"branch_id"`
	Branch        string `json:"branch"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	Type          string `json:"type" enums:"cash,bank,ewallet"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
	// Balance is empty for users without cash.view.
	Balance  string `json:"balance"`
	IsActive bool   `json:"is_active"`
	IsSystem bool   `json:"is_system"`
	// HasEntries: the type can no longer change.
	HasEntries bool `json:"has_entries"`
}

func ToCashAccountResponse(a *entity.CashAccount) CashAccountResponse {
	return CashAccountResponse{ID: a.ID, BranchID: a.BranchID, Branch: a.Branch, Code: a.Code, Name: a.Name, Type: string(a.Type), BankName: a.BankName,
		AccountNumber: a.AccountNumber, AccountHolder: a.AccountHolder, Balance: money.String(a.Balance),
		IsActive: a.IsActive, IsSystem: a.IsSystem, HasEntries: a.HasEntries}
}

func ToCashAccountsResponse(as []entity.CashAccount) []CashAccountResponse {
	out := make([]CashAccountResponse, len(as))
	for i := range as {
		out[i] = ToCashAccountResponse(&as[i])
	}
	return out
}

type CashEntryResponse struct {
	ID        string `json:"id"`
	EntryType string `json:"entry_type"`
	// Amount is signed: money in is positive.
	Amount          string  `json:"amount"`
	BalanceAfter    string  `json:"balance_after"`
	ReferenceType   string  `json:"reference_type"`
	ReferenceID     *string `json:"reference_id"`
	ReferenceNumber string  `json:"reference_number"`
	OccurredAt      string  `json:"occurred_at"`
	BusinessDate    string  `json:"business_date"`
	UserName        string  `json:"user_name"`
	Notes           string  `json:"notes"`
	// Ticked in a bank reconciliation: its document cannot be voided.
	Ticked bool `json:"ticked"`
}

type CashEntryListResponse struct {
	List       []CashEntryResponse            `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToCashEntryListResponse(r *entity.CashEntryList, page, limit int) CashEntryListResponse {
	out := CashEntryListResponse{List: make([]CashEntryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, e := range r.Items {
		out.List[i] = CashEntryResponse{ID: e.ID, EntryType: string(e.EntryType), Amount: money.String(e.Amount),
			BalanceAfter: money.String(e.BalanceAfter), ReferenceType: e.ReferenceType, ReferenceID: e.ReferenceID,
			ReferenceNumber: e.ReferenceNumber, OccurredAt: e.OccurredAt.UTC().Format(time.RFC3339),
			BusinessDate: e.BusinessDate.Format(dateLayout), UserName: e.UserName, Notes: e.Notes,
			Ticked: e.ReconciliationID != nil}
	}
	return out
}

// --- Tax settings -------------------------------------------------------------------

type TaxSettingsRequest struct {
	// TaxEnabled: the store is PKP, so input VAT is credited and stays out of cost.
	TaxEnabled      bool   `json:"tax_enabled"`
	PurchaseTaxRate string `json:"purchase_tax_rate" validate:"required" example:"11"`
}

func (r TaxSettingsRequest) ToEntity() (entity.TaxSettings, error) {
	var dec DecimalFields
	return entity.TaxSettings{TaxEnabled: r.TaxEnabled, PurchaseTaxRate: dec.Parse("purchase_tax_rate", r.PurchaseTaxRate)},
		dec.Err()
}

type TaxSettingsResponse struct {
	TaxEnabled      bool   `json:"tax_enabled"`
	PurchaseTaxRate string `json:"purchase_tax_rate"`
}

func ToTaxSettingsResponse(s entity.TaxSettings) TaxSettingsResponse {
	return TaxSettingsResponse{TaxEnabled: s.TaxEnabled, PurchaseTaxRate: s.PurchaseTaxRate.String()}
}

// --- Suppliers ----------------------------------------------------------------------

type SupplierRequest struct {
	// Code: empty numbers it SUP-0001.
	Code            string `json:"code" validate:"max=30"`
	Name            string `json:"name" validate:"required,max=128"`
	ContactName     string `json:"contact_name" validate:"max=100"`
	Phone           string `json:"phone" validate:"max=30"`
	Email           string `json:"email" validate:"omitempty,email,max=254"`
	Address         string `json:"address" validate:"max=500"`
	TaxID           string `json:"tax_id" validate:"max=30"`
	PaymentTermDays int    `json:"payment_term_days" validate:"min=0,max=365"`
	BankName        string `json:"bank_name" validate:"max=100"`
	BankAccountNo   string `json:"bank_account_no" validate:"max=50"`
	BankAccountName string `json:"bank_account_name" validate:"max=100"`
	Notes           string `json:"notes" validate:"max=500"`
}

func (r SupplierRequest) ToEntity() entity.Supplier {
	return entity.Supplier{Code: r.Code, Name: r.Name, ContactName: r.ContactName, Phone: r.Phone, Email: r.Email,
		Address: r.Address, TaxID: r.TaxID, PaymentTermDays: r.PaymentTermDays, BankName: r.BankName,
		BankAccountNo: r.BankAccountNo, BankAccountName: r.BankAccountName, Notes: r.Notes}
}

type SupplierResponse struct {
	ID              string `json:"id"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	ContactName     string `json:"contact_name"`
	Phone           string `json:"phone"`
	Email           string `json:"email"`
	Address         string `json:"address"`
	TaxID           string `json:"tax_id"`
	PaymentTermDays int    `json:"payment_term_days"`
	BankName        string `json:"bank_name"`
	BankAccountNo   string `json:"bank_account_no"`
	BankAccountName string `json:"bank_account_name"`
	Notes           string `json:"notes"`
	IsActive        bool   `json:"is_active"`
	// Debt is what the store still owes on posted purchases.
	Debt string `json:"debt"`
}

func ToSupplierResponse(s *entity.Supplier) SupplierResponse {
	return SupplierResponse{ID: s.ID, Code: s.Code, Name: s.Name, ContactName: s.ContactName, Phone: s.Phone,
		Email: s.Email, Address: s.Address, TaxID: s.TaxID, PaymentTermDays: s.PaymentTermDays, BankName: s.BankName,
		BankAccountNo: s.BankAccountNo, BankAccountName: s.BankAccountName, Notes: s.Notes, IsActive: s.IsActive,
		Debt: money.String(s.Debt)}
}

type SupplierListResponse struct {
	List       []SupplierResponse             `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToSupplierListResponse(r *entity.SupplierList, page, limit int) SupplierListResponse {
	out := SupplierListResponse{List: make([]SupplierResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i := range r.Items {
		out.List[i] = ToSupplierResponse(&r.Items[i])
	}
	return out
}

// --- Purchases ----------------------------------------------------------------------

type PurchaseLineRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid"`
	// UnitID defaults to the variant's base unit.
	UnitID string `json:"unit_id" validate:"omitempty,uuid"`
	// Qty bought, in the line's unit.
	Qty string `json:"qty" validate:"required" example:"10"`
	// BonusQty is free from the supplier: stock without cost.
	BonusQty string `json:"bonus_qty" example:"0"`
	// UnitPrice per line unit, before VAT unless the invoice includes it.
	UnitPrice     string `json:"unit_price" validate:"required" example:"12000"`
	DiscountKind  string `json:"discount_kind" validate:"omitempty,oneof=amount percent" enums:"amount,percent"`
	DiscountValue string `json:"discount_value" example:"0"`
	// TaxRate defaults to the store's purchase tax rate.
	TaxRate *string `json:"tax_rate" example:"11"`
	// Lot-tracked products: batch code, plus expiry for a new batch.
	BatchCode  string  `json:"batch_code" validate:"max=64"`
	ExpiryDate *string `json:"expiry_date" example:"2027-06-30"`
}

type PurchaseRequest struct {
	// SupplierID is optional for cash purchases, required for credit.
	SupplierID        *string `json:"supplier_id" validate:"omitempty,uuid"`
	SupplierInvoiceNo string  `json:"supplier_invoice_no" validate:"max=64"`
	WarehouseID       string  `json:"warehouse_id" validate:"required,uuid"`
	BusinessDate      *string `json:"business_date" example:"2026-12-29"`
	DiscountKind      string  `json:"discount_kind" validate:"omitempty,oneof=amount percent" enums:"amount,percent"`
	DiscountValue     string  `json:"discount_value" example:"0"`
	ShippingAmount    string  `json:"shipping_amount" example:"0"`
	// TaxMode is how the supplier's invoice shows VAT.
	TaxMode string `json:"tax_mode" validate:"omitempty,oneof=none included excluded" enums:"none,included,excluded"`
	// TaxInvoiceAmount is the VAT on the supplier's tax invoice, if it differs by rounding.
	TaxInvoiceAmount *string `json:"tax_invoice_amount"`
	// PaymentType: cash is paid at posting from cash_account_id; credit becomes debt due on due_date.
	PaymentType   string                `json:"payment_type" validate:"required,oneof=cash credit" enums:"cash,credit"`
	CashAccountID *string               `json:"cash_account_id" validate:"omitempty,uuid"`
	DueDate       *string               `json:"due_date" example:"2027-01-28"`
	Notes         string                `json:"notes" validate:"max=500"`
	Lines         []PurchaseLineRequest `json:"lines" validate:"required,min=1,max=500,dive"`
}

func (r PurchaseRequest) ToEntity() (entity.PurchaseInput, error) {
	var dec DecimalFields
	in := entity.PurchaseInput{SupplierID: r.SupplierID, SupplierInvoiceNo: r.SupplierInvoiceNo,
		WarehouseID: r.WarehouseID, BusinessDate: dec.Date("business_date", r.BusinessDate),
		DiscountKind: entity.DiscountKind(r.DiscountKind), DiscountValue: orZero(&dec, "discount_value", r.DiscountValue),
		ShippingAmount: orZero(&dec, "shipping_amount", r.ShippingAmount), TaxMode: entity.TaxMode(r.TaxMode),
		TaxInvoiceAmount: dec.Optional("tax_invoice_amount", r.TaxInvoiceAmount),
		PaymentType:      entity.PaymentType(r.PaymentType), CashAccountID: r.CashAccountID,
		DueDate: dec.Date("due_date", r.DueDate), Notes: r.Notes, Lines: make([]entity.PurchaseLineInput, len(r.Lines))}
	for i, l := range r.Lines {
		f := fmt.Sprintf("lines[%d].", i)
		in.Lines[i] = entity.PurchaseLineInput{VariantID: l.VariantID, UnitID: l.UnitID, Qty: dec.Parse(f+"qty", l.Qty),
			BonusQty: orZero(&dec, f+"bonus_qty", l.BonusQty), UnitPrice: dec.Parse(f+"unit_price", l.UnitPrice),
			DiscountKind: entity.DiscountKind(l.DiscountKind), DiscountValue: orZero(&dec, f+"discount_value", l.DiscountValue),
			TaxRate: dec.Optional(f+"tax_rate", l.TaxRate), BatchCode: l.BatchCode,
			ExpiryDate: dec.Date(f+"expiry_date", l.ExpiryDate)}
	}
	return in, dec.Err()
}

type PurchaseLineResponse struct {
	ID            string `json:"id"`
	VariantID     string `json:"variant_id"`
	UnitID        string `json:"unit_id"`
	Factor        string `json:"factor"`
	Qty           string `json:"qty"`
	BonusQty      string `json:"bonus_qty"`
	UnitPrice     string `json:"unit_price"`
	DiscountKind  string `json:"discount_kind"`
	DiscountValue string `json:"discount_value"`
	TaxRate       string `json:"tax_rate"`
	// LineAmount is after the line's and its share of the invoice discount.
	LineAmount     string  `json:"line_amount"`
	TaxAmount      string  `json:"tax_amount"`
	ShippingAmount string  `json:"shipping_amount"`
	BatchCode      string  `json:"batch_code"`
	ExpiryDate     *string `json:"expiry_date"`
	// UnitCostBase is the cost per base unit the stock enters at.
	UnitCostBase string          `json:"unit_cost_base"`
	Item         DocItemResponse `json:"item"`
}

type PurchasePaymentResponse struct {
	PaymentID    string `json:"payment_id"`
	Number       string `json:"number"`
	BusinessDate string `json:"business_date"`
	Method       string `json:"method"`
	Amount       string `json:"amount"`
	Status       string `json:"status"`
}

type PriceAlertResponse struct {
	VariantID    string `json:"variant_id"`
	ProductID    string `json:"product_id"`
	ProductName  string `json:"product_name"`
	SKU          string `json:"sku"`
	VariantLabel string `json:"variant_label"`
	Price        string `json:"price"`
	// OldCost is the previous purchase price per base unit (before VAT), if it rose.
	OldCost *string `json:"old_cost"`
	// NewCost is this purchase's cost per base unit.
	NewCost string `json:"new_cost"`
}

type PurchaseResponse struct {
	ID                string  `json:"id"`
	BranchID          string  `json:"branch_id"`
	Number            *string `json:"number" example:"PB-2026-00001"`
	SupplierID        *string `json:"supplier_id"`
	Supplier          string  `json:"supplier"`
	SupplierInvoiceNo string  `json:"supplier_invoice_no"`
	WarehouseID       string  `json:"warehouse_id"`
	Warehouse         string  `json:"warehouse"`
	BusinessDate      string  `json:"business_date"`
	// Status: draft can change; posted received the stock; voided was reversed.
	Status           string                    `json:"status" enums:"draft,posted,cancelled,voided"`
	DiscountKind     string                    `json:"discount_kind"`
	DiscountValue    string                    `json:"discount_value"`
	ShippingAmount   string                    `json:"shipping_amount"`
	TaxMode          string                    `json:"tax_mode" enums:"none,included,excluded"`
	TaxEnabled       bool                      `json:"tax_enabled"`
	TaxInvoiceAmount *string                   `json:"tax_invoice_amount"`
	TaxAdjustment    string                    `json:"tax_adjustment"`
	SubtotalAmount   string                    `json:"subtotal_amount"`
	DiscountAmount   string                    `json:"discount_amount"`
	TaxAmount        string                    `json:"tax_amount"`
	TotalAmount      string                    `json:"total_amount"`
	PaymentType      string                    `json:"payment_type" enums:"cash,credit"`
	CashAccountID    *string                   `json:"cash_account_id"`
	CashAccount      string                    `json:"cash_account"`
	DueDate          *string                   `json:"due_date"`
	PaidAmount       string                    `json:"paid_amount"`
	PayStatus        string                    `json:"pay_status" enums:"unpaid,partial,paid"`
	Notes            string                    `json:"notes"`
	CreatedName      string                    `json:"created_name"`
	PostedName       string                    `json:"posted_name"`
	PostedAt         *string                   `json:"posted_at"`
	VoidedName       string                    `json:"voided_name"`
	VoidedAt         *string                   `json:"voided_at"`
	VoidReason       string                    `json:"void_reason"`
	CreatedAt        string                    `json:"created_at"`
	Lines            []PurchaseLineResponse    `json:"lines"`
	Payments         []PurchasePaymentResponse `json:"payments"`
	// Warnings do not stop saving, e.g. a supplier invoice number used before.
	Warnings []string `json:"warnings"`
	// PriceAlerts follow posting: items sold below the new cost, or bought dearer than before.
	PriceAlerts []PriceAlertResponse `json:"price_alerts"`
}

func ToPurchaseResponse(p *entity.Purchase) PurchaseResponse {
	out := PurchaseResponse{ID: p.ID, BranchID: p.BranchID, Number: p.Number, SupplierID: p.SupplierID, Supplier: p.Supplier,
		SupplierInvoiceNo: p.SupplierInvoiceNo, WarehouseID: p.WarehouseID, Warehouse: p.Warehouse,
		BusinessDate: p.BusinessDate.Format(dateLayout), Status: string(p.Status), DiscountKind: string(p.DiscountKind),
		DiscountValue: price(p.DiscountValue), ShippingAmount: money.String(p.ShippingAmount),
		TaxMode: string(p.TaxMode), TaxEnabled: p.TaxEnabled, TaxInvoiceAmount: money.StringPtr(p.TaxInvoiceAmount),
		TaxAdjustment: money.String(p.TaxAdjustment), SubtotalAmount: money.String(p.SubtotalAmount),
		DiscountAmount: money.String(p.DiscountAmount), TaxAmount: money.String(p.TaxAmount),
		TotalAmount: money.String(p.TotalAmount), PaymentType: string(p.PaymentType), CashAccountID: p.CashAccountID,
		CashAccount: p.CashAccount, DueDate: datePtr(p.DueDate), PaidAmount: money.String(p.PaidAmount),
		PayStatus: string(p.PayStatus()), Notes: p.Notes, CreatedName: p.CreatedName, PostedName: p.PostedName,
		PostedAt: timePtr(p.PostedAt), VoidedName: p.VoidedName, VoidedAt: timePtr(p.VoidedAt),
		VoidReason: p.VoidReason, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		Lines: make([]PurchaseLineResponse, len(p.Lines)), Payments: make([]PurchasePaymentResponse, len(p.Payments)),
		Warnings: p.Warnings, PriceAlerts: make([]PriceAlertResponse, len(p.PriceAlerts))}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	if p.CreatedAt.IsZero() {
		out.CreatedAt = ""
	}
	for i, l := range p.Lines {
		out.Lines[i] = PurchaseLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, Factor: l.Factor.String(),
			Qty: qty(l.Qty), BonusQty: qty(l.BonusQty), UnitPrice: price(l.UnitPrice),
			DiscountKind: string(l.DiscountKind), DiscountValue: price(l.DiscountValue), TaxRate: l.TaxRate.String(),
			LineAmount: money.String(l.LineAmount), TaxAmount: money.String(l.TaxAmount),
			ShippingAmount: money.String(l.ShippingAmount), BatchCode: l.BatchCode, ExpiryDate: datePtr(l.ExpiryDate),
			UnitCostBase: cost(l.UnitCostBase), Item: toDocItem(l.Item)}
	}
	for i, x := range p.Payments {
		out.Payments[i] = PurchasePaymentResponse{PaymentID: x.PaymentID, Number: x.Number,
			BusinessDate: x.BusinessDate.Format(dateLayout), Method: string(x.Method), Amount: money.String(x.Amount),
			Status: string(x.Status)}
	}
	for i, a := range p.PriceAlerts {
		out.PriceAlerts[i] = PriceAlertResponse{VariantID: a.VariantID, ProductID: a.ProductID,
			ProductName: a.ProductName, SKU: a.SKU, VariantLabel: a.VariantLabel, Price: money.String(a.Price),
			OldCost: costPtr(a.OldCost), NewCost: cost(a.NewCost)}
	}
	return out
}

type VoidRequest struct {
	Reason string `json:"reason" validate:"required,max=500"`
}

type PurchaseSummaryResponse struct {
	ID                string  `json:"id"`
	Number            *string `json:"number"`
	Supplier          string  `json:"supplier"`
	SupplierInvoiceNo string  `json:"supplier_invoice_no"`
	Warehouse         string  `json:"warehouse"`
	BusinessDate      string  `json:"business_date"`
	Status            string  `json:"status" enums:"draft,posted,cancelled,voided"`
	PaymentType       string  `json:"payment_type" enums:"cash,credit"`
	TotalAmount       string  `json:"total_amount"`
	PaidAmount        string  `json:"paid_amount"`
	PayStatus         string  `json:"pay_status" enums:"unpaid,partial,paid"`
	DueDate           *string `json:"due_date"`
	Lines             int     `json:"lines"`
	CreatedAt         string  `json:"created_at"`
	Branch            string  `json:"branch" example:"Jakarta"`
}

type PurchaseListResponse struct {
	List       []PurchaseSummaryResponse      `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPurchaseListResponse(r *entity.PurchaseList, page, limit int) PurchaseListResponse {
	out := PurchaseListResponse{List: make([]PurchaseSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, d := range r.Items {
		out.List[i] = PurchaseSummaryResponse{ID: d.ID, Number: d.Number, Supplier: d.Supplier,
			SupplierInvoiceNo: d.SupplierInvoiceNo, Warehouse: d.Warehouse,
			BusinessDate: d.BusinessDate.Format(dateLayout), Status: string(d.Status),
			PaymentType: string(d.PaymentType), TotalAmount: money.String(d.TotalAmount),
			PaidAmount: money.String(d.PaidAmount), PayStatus: string(entity.PayStatusOf(d.TotalAmount, d.PaidAmount)),
			DueDate: datePtr(d.DueDate), Lines: d.Lines, CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339), Branch: d.Branch}
	}
	return out
}

// --- Payables & supplier payments ---------------------------------------------------

type PayableResponse struct {
	SupplierID   string `json:"supplier_id"`
	SupplierCode string `json:"supplier_code"`
	Supplier     string `json:"supplier"`
	Debt         string `json:"debt"`
	// Overdue is past its due date; DueSoon falls due within 7 days.
	Overdue  string  `json:"overdue"`
	DueSoon  string  `json:"due_soon"`
	Invoices int     `json:"invoices"`
	NextDue  *string `json:"next_due"`
	// Branch names the branches that owe, joined.
	Branch string `json:"branch" example:"Jakarta"`
}

type PayablesResponse struct {
	List    []PayableResponse `json:"list"`
	Debt    string            `json:"debt"`
	Overdue string            `json:"overdue"`
	DueSoon string            `json:"due_soon"`
}

func ToPayablesResponse(rows []entity.Payable, t entity.PayableTotals) PayablesResponse {
	out := PayablesResponse{List: make([]PayableResponse, len(rows)), Debt: money.String(t.Debt),
		Overdue: money.String(t.Overdue), DueSoon: money.String(t.DueSoon)}
	for i, r := range rows {
		out.List[i] = PayableResponse{SupplierID: r.SupplierID, SupplierCode: r.SupplierCode, Supplier: r.Supplier,
			Debt: money.String(r.Debt), Overdue: money.String(r.Overdue), DueSoon: money.String(r.DueSoon),
			Invoices: r.Invoices, NextDue: datePtr(r.NextDue), Branch: r.Branch}
	}
	return out
}

type PaymentAllocationRequest struct {
	PurchaseID string `json:"purchase_id" validate:"required,uuid"`
	Amount     string `json:"amount" validate:"required"`
}

type SupplierPaymentRequest struct {
	// ClientID makes the request idempotent: sending it again returns the same payment.
	ClientID   string `json:"client_id" validate:"required,max=64"`
	SupplierID string `json:"supplier_id" validate:"required,uuid"`
	// BranchID pays only what this branch owes; empty is every branch the user reaches.
	BranchID      string  `json:"branch_id" validate:"omitempty,uuid"`
	BusinessDate  *string `json:"business_date" example:"2026-12-29"`
	Method        string  `json:"method" validate:"required,oneof=cash transfer other" enums:"cash,transfer,other"`
	Reference     string  `json:"reference" validate:"max=100"`
	Amount        string  `json:"amount" validate:"required" example:"500000"`
	CashAccountID string  `json:"cash_account_id" validate:"required,uuid"`
	Notes         string  `json:"notes" validate:"max=500"`
	// Allocations must add up to amount; empty pays the oldest due first.
	Allocations []PaymentAllocationRequest `json:"allocations" validate:"max=500,dive"`
}

func (r SupplierPaymentRequest) ToEntity() (entity.SupplierPaymentInput, error) {
	var dec DecimalFields
	in := entity.SupplierPaymentInput{ClientID: r.ClientID, SupplierID: r.SupplierID, BranchID: r.BranchID,
		BusinessDate: dec.Date("business_date", r.BusinessDate), Method: entity.PaymentMethod(r.Method),
		Reference: r.Reference, Amount: dec.Parse("amount", r.Amount), CashAccountID: r.CashAccountID, Notes: r.Notes}
	for i, a := range r.Allocations {
		in.Allocations = append(in.Allocations, entity.PaymentAllocationInput{PurchaseID: a.PurchaseID,
			Amount: dec.Parse(fmt.Sprintf("allocations[%d].amount", i), a.Amount)})
	}
	return in, dec.Err()
}

type PaymentAllocationResponse struct {
	PurchaseID string `json:"purchase_id"`
	Number     string `json:"number"`
	Amount     string `json:"amount"`
}

type SupplierPaymentResponse struct {
	ID           string  `json:"id"`
	Number       string  `json:"number" example:"BH-2026-00001"`
	SupplierID   *string `json:"supplier_id"`
	Supplier     string  `json:"supplier"`
	BusinessDate string  `json:"business_date"`
	// Method return is made by a purchase return (no money moves).
	Method        string                      `json:"method" enums:"cash,transfer,other,return"`
	Reference     string                      `json:"reference"`
	Amount        string                      `json:"amount"`
	CashAccountID *string                     `json:"cash_account_id"`
	CashAccount   string                      `json:"cash_account"`
	Status        string                      `json:"status" enums:"posted,voided"`
	Notes         string                      `json:"notes"`
	VoidReason    string                      `json:"void_reason"`
	CreatedName   string                      `json:"created_name"`
	VoidedAt      *string                     `json:"voided_at"`
	CreatedAt     string                      `json:"created_at"`
	Allocations   []PaymentAllocationResponse `json:"allocations"`
	// Branch is empty when a shared account paid several branches at once.
	Branch string `json:"branch" example:"Jakarta"`
}

func ToSupplierPaymentResponse(p *entity.SupplierPayment) SupplierPaymentResponse {
	out := SupplierPaymentResponse{ID: p.ID, Number: p.Number, SupplierID: p.SupplierID, Supplier: p.Supplier,
		BusinessDate: p.BusinessDate.Format(dateLayout), Method: string(p.Method), Reference: p.Reference,
		Amount: money.String(p.Amount), CashAccountID: p.CashAccountID, CashAccount: p.CashAccount,
		Status: string(p.Status), Notes: p.Notes, VoidReason: p.VoidReason, CreatedName: p.CreatedName,
		VoidedAt: timePtr(p.VoidedAt), CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		Branch: p.Branch, Allocations: make([]PaymentAllocationResponse, len(p.Allocations))}
	for i, a := range p.Allocations {
		out.Allocations[i] = PaymentAllocationResponse{PurchaseID: a.PurchaseID, Number: a.Number,
			Amount: money.String(a.Amount)}
	}
	return out
}

type SupplierPaymentListResponse struct {
	List       []SupplierPaymentResponse      `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToSupplierPaymentListResponse(r *entity.SupplierPaymentList, page, limit int) SupplierPaymentListResponse {
	out := SupplierPaymentListResponse{List: make([]SupplierPaymentResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i := range r.Items {
		out.List[i] = ToSupplierPaymentResponse(&r.Items[i])
	}
	return out
}

// --- Purchase returns ---------------------------------------------------------------

type PurchaseReturnLineRequest struct {
	VariantID string  `json:"variant_id" validate:"required,uuid"`
	UnitID    string  `json:"unit_id" validate:"omitempty,uuid"`
	BatchID   *string `json:"batch_id" validate:"omitempty,uuid"`
	Qty       string  `json:"qty" validate:"required" example:"2"`
	// UnitValue per line unit; empty uses the purchase's cost, else the last purchase price.
	UnitValue *string `json:"unit_value"`
}

type PurchaseReturnRequest struct {
	SupplierID   string  `json:"supplier_id" validate:"required,uuid"`
	WarehouseID  string  `json:"warehouse_id" validate:"required,uuid"`
	PurchaseID   *string `json:"purchase_id" validate:"omitempty,uuid"`
	BusinessDate *string `json:"business_date" example:"2026-12-29"`
	// Settlement: reduce_debt cuts the debt, cash_refund puts money in refund_cash_account_id, replacement waits for goods.
	Settlement          string                      `json:"settlement" validate:"required,oneof=reduce_debt cash_refund replacement" enums:"reduce_debt,cash_refund,replacement"`
	RefundCashAccountID *string                     `json:"refund_cash_account_id" validate:"omitempty,uuid"`
	Notes               string                      `json:"notes" validate:"max=500"`
	Lines               []PurchaseReturnLineRequest `json:"lines" validate:"required,min=1,max=500,dive"`
}

func (r PurchaseReturnRequest) ToEntity() (entity.PurchaseReturnInput, error) {
	var dec DecimalFields
	in := entity.PurchaseReturnInput{SupplierID: r.SupplierID, WarehouseID: r.WarehouseID, PurchaseID: r.PurchaseID,
		BusinessDate: dec.Date("business_date", r.BusinessDate), Settlement: entity.ReturnSettlement(r.Settlement),
		RefundCashAccountID: r.RefundCashAccountID, Notes: r.Notes,
		Lines: make([]entity.PurchaseReturnLineInput, len(r.Lines))}
	for i, l := range r.Lines {
		f := fmt.Sprintf("lines[%d].", i)
		in.Lines[i] = entity.PurchaseReturnLineInput{VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Qty: dec.Parse(f+"qty", l.Qty), UnitValue: dec.Optional(f+"unit_value", l.UnitValue)}
	}
	return in, dec.Err()
}

type PurchaseReturnLineResponse struct {
	ID           string          `json:"id"`
	VariantID    string          `json:"variant_id"`
	UnitID       string          `json:"unit_id"`
	BatchID      *string         `json:"batch_id"`
	Factor       string          `json:"factor"`
	Qty          string          `json:"qty"`
	UnitValue    string          `json:"unit_value"`
	LineAmount   string          `json:"line_amount"`
	UnitCostBase *string         `json:"unit_cost_base"`
	Item         DocItemResponse `json:"item"`
}

type PurchaseReturnResponse struct {
	ID                  string  `json:"id"`
	Number              *string `json:"number" example:"RB-2026-00001"`
	SupplierID          string  `json:"supplier_id"`
	Supplier            string  `json:"supplier"`
	WarehouseID         string  `json:"warehouse_id"`
	Warehouse           string  `json:"warehouse"`
	PurchaseID          *string `json:"purchase_id"`
	PurchaseNumber      string  `json:"purchase_number"`
	BusinessDate        string  `json:"business_date"`
	Settlement          string  `json:"settlement" enums:"reduce_debt,cash_refund,replacement"`
	RefundCashAccountID *string `json:"refund_cash_account_id"`
	RefundCashAccount   string  `json:"refund_cash_account"`
	TotalAmount         string  `json:"total_amount"`
	// CogsAmount is the cost of the stock that went out.
	CogsAmount        string                       `json:"cogs_amount"`
	Status            string                       `json:"status" enums:"draft,posted,cancelled"`
	SupplierPaymentID *string                      `json:"supplier_payment_id"`
	Notes             string                       `json:"notes"`
	CreatedName       string                       `json:"created_name"`
	PostedName        string                       `json:"posted_name"`
	PostedAt          *string                      `json:"posted_at"`
	CreatedAt         string                       `json:"created_at"`
	Lines             []PurchaseReturnLineResponse `json:"lines"`
}

func ToPurchaseReturnResponse(r *entity.PurchaseReturn) PurchaseReturnResponse {
	out := PurchaseReturnResponse{ID: r.ID, Number: r.Number, SupplierID: r.SupplierID, Supplier: r.Supplier,
		WarehouseID: r.WarehouseID, Warehouse: r.Warehouse, PurchaseID: r.PurchaseID, PurchaseNumber: r.PurchaseNumber,
		BusinessDate: r.BusinessDate.Format(dateLayout), Settlement: string(r.Settlement),
		RefundCashAccountID: r.RefundCashAccountID, RefundCashAccount: r.RefundCashAccount,
		TotalAmount: money.String(r.TotalAmount), CogsAmount: money.String(r.CogsAmount), Status: string(r.Status),
		SupplierPaymentID: r.SupplierPaymentID, Notes: r.Notes, CreatedName: r.CreatedName, PostedName: r.PostedName,
		PostedAt: timePtr(r.PostedAt), CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339),
		Lines: make([]PurchaseReturnLineResponse, len(r.Lines))}
	for i, l := range r.Lines {
		out.Lines[i] = PurchaseReturnLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Factor: l.Factor.String(), Qty: qty(l.Qty), UnitValue: price(l.UnitValue),
			LineAmount: money.String(l.LineAmount), UnitCostBase: costPtr(l.UnitCostBase), Item: toDocItem(l.Item)}
	}
	return out
}

type PurchaseReturnSummaryResponse struct {
	ID           string  `json:"id"`
	Number       *string `json:"number"`
	Supplier     string  `json:"supplier"`
	Warehouse    string  `json:"warehouse"`
	BusinessDate string  `json:"business_date"`
	Settlement   string  `json:"settlement" enums:"reduce_debt,cash_refund,replacement"`
	TotalAmount  string  `json:"total_amount"`
	Status       string  `json:"status" enums:"draft,posted,cancelled"`
	Lines        int     `json:"lines"`
	CreatedAt    string  `json:"created_at"`
	Branch       string  `json:"branch" example:"Jakarta"`
}

type PurchaseReturnListResponse struct {
	List       []PurchaseReturnSummaryResponse `json:"list"`
	Pagination response.HasMorePaginationMeta  `json:"pagination"`
}

func ToPurchaseReturnListResponse(r *entity.PurchaseReturnList, page, limit int) PurchaseReturnListResponse {
	out := PurchaseReturnListResponse{List: make([]PurchaseReturnSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, d := range r.Items {
		out.List[i] = PurchaseReturnSummaryResponse{ID: d.ID, Number: d.Number, Supplier: d.Supplier,
			Warehouse: d.Warehouse, BusinessDate: d.BusinessDate.Format(dateLayout), Settlement: string(d.Settlement),
			TotalAmount: money.String(d.TotalAmount), Status: string(d.Status), Lines: d.Lines,
			CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339), Branch: d.Branch}
	}
	return out
}
