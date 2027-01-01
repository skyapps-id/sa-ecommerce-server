package model

import (
	"fmt"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// Sales made in a store (RFC 0029). Money is a decimal string of whole rupiah.

type StoreSaleLineRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid"`
	// UnitID defaults to the variant's base unit.
	UnitID string `json:"unit_id" validate:"omitempty,uuid"`
	// Qty is in the line's unit.
	Qty string `json:"qty" validate:"required" example:"2"`
	// UnitPrice per line unit; it need not be the product's price.
	UnitPrice     string `json:"unit_price" validate:"required" example:"75000"`
	DiscountKind  string `json:"discount_kind" validate:"omitempty,oneof=amount percent" enums:"amount,percent"`
	DiscountValue string `json:"discount_value" example:"0"`
}

type StoreSaleRequest struct {
	WarehouseID  string  `json:"warehouse_id" validate:"required,uuid"`
	BusinessDate *string `json:"business_date" example:"2027-01-01"`
	// CustomerID is required on credit; it fills the name and phone, and earns points once paid.
	CustomerID string `json:"customer_id" validate:"omitempty,uuid"`
	// BuyerName and BuyerPhone are optional.
	BuyerName     string `json:"buyer_name" validate:"max=100"`
	BuyerPhone    string `json:"buyer_phone" validate:"max=30"`
	DiscountKind  string `json:"discount_kind" validate:"omitempty,oneof=amount percent" enums:"amount,percent"`
	DiscountValue string `json:"discount_value" example:"0"`
	PaymentMethod string `json:"payment_method" validate:"required,oneof=cash transfer qris credit" enums:"cash,transfer,qris,credit"`
	// CashAccountID: a cash account for cash, a bank or e-wallet for the rest. On
	// credit it takes the down payment, and is not needed without one.
	CashAccountID string `json:"cash_account_id" validate:"omitempty,uuid"`
	// DueDate and DownAmount are for credit sales; the date is required there.
	DueDate    *string `json:"due_date" example:"2027-01-31"`
	DownAmount string  `json:"down_amount" example:"0"`
	// ReceivedAmount is the cash handed over, for the change.
	ReceivedAmount *string                `json:"received_amount" example:"200000"`
	Notes          string                 `json:"notes" validate:"max=500"`
	Lines          []StoreSaleLineRequest `json:"lines" validate:"required,min=1,max=200,dive"`
}

func (r StoreSaleRequest) ToEntity() (entity.StoreSaleInput, error) {
	var dec DecimalFields
	in := entity.StoreSaleInput{WarehouseID: r.WarehouseID, BusinessDate: dec.Date("business_date", r.BusinessDate),
		CustomerID: r.CustomerID, DueDate: dec.Date("due_date", r.DueDate), DownAmount: orZero(&dec, "down_amount", r.DownAmount),
		BuyerName: r.BuyerName, BuyerPhone: r.BuyerPhone, DiscountKind: entity.DiscountKind(r.DiscountKind),
		DiscountValue: orZero(&dec, "discount_value", r.DiscountValue), PaymentMethod: entity.StorePayment(r.PaymentMethod),
		CashAccountID: r.CashAccountID, ReceivedAmount: dec.Optional("received_amount", r.ReceivedAmount), Notes: r.Notes,
		Lines: make([]entity.StoreSaleLineInput, len(r.Lines))}
	for i, l := range r.Lines {
		f := fmt.Sprintf("lines[%d].", i)
		in.Lines[i] = entity.StoreSaleLineInput{VariantID: l.VariantID, UnitID: l.UnitID, Qty: dec.Parse(f+"qty", l.Qty),
			UnitPrice: dec.Parse(f+"unit_price", l.UnitPrice), DiscountKind: entity.DiscountKind(l.DiscountKind),
			DiscountValue: orZero(&dec, f+"discount_value", l.DiscountValue)}
	}
	return in, dec.Err()
}

type StoreSaleReturnLineRequest struct {
	// LineID is the line of the sale.
	LineID string `json:"line_id" validate:"required,uuid"`
	Qty    string `json:"qty" validate:"required" example:"1"`
	// Restock: fit to sell again. Otherwise it is written off.
	Restock bool `json:"restock"`
}

type StoreSaleReturnRequest struct {
	// ClientID makes a repeated request give one return.
	ClientID string `json:"client_id" validate:"required,max=100"`
	// CashAccountID is where the money given back comes from; not needed when it
	// all goes off what the buyer owes.
	CashAccountID string                       `json:"cash_account_id" validate:"omitempty,uuid"`
	Reason        string                       `json:"reason" validate:"required,max=500"`
	Lines         []StoreSaleReturnLineRequest `json:"lines" validate:"required,min=1,max=200,dive"`
}

func (r StoreSaleReturnRequest) ToEntity() (entity.StoreSaleReturnInput, error) {
	var dec DecimalFields
	in := entity.StoreSaleReturnInput{ClientID: r.ClientID, CashAccountID: r.CashAccountID, Reason: r.Reason,
		Lines: make([]entity.StoreSaleReturnLineInput, len(r.Lines))}
	for i, l := range r.Lines {
		in.Lines[i] = entity.StoreSaleReturnLineInput{SaleLineID: l.LineID, Qty: dec.Parse(fmt.Sprintf("lines[%d].qty", i), l.Qty),
			Restock: l.Restock}
	}
	return in, dec.Err()
}

type StoreSaleLineResponse struct {
	ID            string `json:"id"`
	VariantID     string `json:"variant_id"`
	UnitID        string `json:"unit_id"`
	Factor        string `json:"factor"`
	Qty           string `json:"qty"`
	UnitPrice     string `json:"unit_price"`
	DiscountKind  string `json:"discount_kind" enums:"amount,percent"`
	DiscountValue string `json:"discount_value"`
	// NetAmount is after the line's discount, LineAmount also after its share of the sale's.
	NetAmount      string          `json:"net_amount"`
	LineAmount     string          `json:"line_amount"`
	ReturnedQty    string          `json:"returned_qty"`
	ReturnedAmount string          `json:"returned_amount"`
	Item           DocItemResponse `json:"item"`
}

type StoreSaleReturnLineResponse struct {
	LineID     string `json:"line_id"`
	Qty        string `json:"qty"`
	Restock    bool   `json:"restock"`
	LineAmount string `json:"line_amount"`
}

type StoreSaleReturnResponse struct {
	ID           string `json:"id"`
	Number       string `json:"number" example:"RSO-2027-00001"`
	BusinessDate string `json:"business_date"`
	CashAccount  string `json:"cash_account"`
	TotalAmount  string `json:"total_amount"`
	// DebtAmount was taken off the debt; the rest was paid out.
	DebtAmount  string                        `json:"debt_amount"`
	Reason      string                        `json:"reason"`
	CreatedName string                        `json:"created_name"`
	CreatedAt   string                        `json:"created_at"`
	Lines       []StoreSaleReturnLineResponse `json:"lines"`
}

// SalePaymentResponse is what one later payment put towards a sale.
type SalePaymentResponse struct {
	ID           string `json:"id"`
	Number       string `json:"number" example:"PP-2027-00001"`
	BusinessDate string `json:"business_date"`
	Method       string `json:"method" enums:"cash,transfer,qris"`
	CashAccount  string `json:"cash_account"`
	Amount       string `json:"amount"`
}

type StoreSaleResponse struct {
	ID           string  `json:"id"`
	Number       *string `json:"number" example:"SO-2027-00001"`
	BranchID     string  `json:"branch_id"`
	Branch       string  `json:"branch"`
	WarehouseID  string  `json:"warehouse_id"`
	Warehouse    string  `json:"warehouse"`
	BusinessDate string  `json:"business_date"`
	// SoldAt is the business date at the time it was posted.
	SoldAt *string `json:"sold_at"`
	// Status: draft can change; posted moved stock and money; voided was reversed.
	Status        string  `json:"status" enums:"draft,posted,cancelled,voided"`
	CustomerID    *string `json:"customer_id"`
	BuyerName     string  `json:"buyer_name"`
	BuyerPhone    string  `json:"buyer_phone"`
	DiscountKind  string  `json:"discount_kind" enums:"amount,percent"`
	DiscountValue string  `json:"discount_value"`
	// GoodsAmount is before any discount; DiscountAmount is the lines' and the sale's.
	GoodsAmount    string `json:"goods_amount"`
	DiscountAmount string `json:"discount_amount"`
	TotalAmount    string `json:"total_amount"`
	ReturnedAmount string `json:"returned_amount"`
	PaymentMethod  string `json:"payment_method" enums:"cash,transfer,qris,credit"`
	// CashAccountID is empty for a credit sale without a down payment.
	CashAccountID string  `json:"cash_account_id"`
	DueDate       *string `json:"due_date"`
	DownAmount    string  `json:"down_amount"`
	// OwedAmount is what the buyer still has to pay, after payments and returns.
	OwedAmount     string  `json:"owed_amount"`
	CashAccount    string  `json:"cash_account"`
	ReceivedAmount *string `json:"received_amount"`
	// ChangeAmount is what the buyer got back of the cash.
	ChangeAmount string `json:"change_amount"`
	Notes        string `json:"notes"`
	// Points are what it earned the customer.
	Points      int                       `json:"points"`
	CreatedName string                    `json:"created_name"`
	PostedName  string                    `json:"posted_name"`
	PostedAt    *string                   `json:"posted_at"`
	VoidedName  string                    `json:"voided_name"`
	VoidedAt    *string                   `json:"voided_at"`
	VoidReason  string                    `json:"void_reason"`
	CreatedAt   string                    `json:"created_at"`
	Lines       []StoreSaleLineResponse   `json:"lines"`
	Returns     []StoreSaleReturnResponse `json:"returns"`
	// Payments made later on a credit sale, without voided ones.
	Payments []SalePaymentResponse `json:"payments"`
}

func ToStoreSaleResponse(s *entity.StoreSale) StoreSaleResponse {
	out := StoreSaleResponse{ID: s.ID, Number: s.Number, BranchID: s.BranchID, Branch: s.Branch, WarehouseID: s.WarehouseID,
		Warehouse: s.Warehouse, BusinessDate: s.BusinessDate.Format(dateLayout), SoldAt: timePtr(s.SoldAt), Status: string(s.Status),
		CustomerID: s.CustomerID, DueDate: datePtr(s.DueDate), DownAmount: money.String(s.DownAmount), OwedAmount: money.String(s.OwedAmount),
		BuyerName: s.BuyerName, BuyerPhone: s.BuyerPhone, DiscountKind: string(s.DiscountKind), DiscountValue: price(s.DiscountValue),
		GoodsAmount: money.String(s.GoodsAmount), DiscountAmount: money.String(s.DiscountAmount), TotalAmount: money.String(s.TotalAmount),
		ReturnedAmount: money.String(s.ReturnedAmount), PaymentMethod: string(s.PaymentMethod), CashAccountID: s.CashAccountID,
		CashAccount: s.CashAccount, ReceivedAmount: money.StringPtr(s.ReceivedAmount), ChangeAmount: money.String(s.Change()),
		Notes: s.Notes, Points: s.Points, CreatedName: s.CreatedName, PostedName: s.PostedName, PostedAt: timePtr(s.PostedAt), VoidedName: s.VoidedName,
		VoidedAt: timePtr(s.VoidedAt), VoidReason: s.VoidReason,
		Lines: make([]StoreSaleLineResponse, len(s.Lines)), Returns: make([]StoreSaleReturnResponse, len(s.Returns)),
		Payments: make([]SalePaymentResponse, len(s.Payments))}
	for i, p := range s.Payments {
		out.Payments[i] = SalePaymentResponse{ID: p.ID, Number: p.Number, BusinessDate: p.BusinessDate.Format(dateLayout), Method: string(p.Method),
			CashAccount: p.CashAccount, Amount: money.String(p.Amount)}
	}
	if !s.CreatedAt.IsZero() {
		out.CreatedAt = s.CreatedAt.UTC().Format(time.RFC3339)
	}
	for i, l := range s.Lines {
		out.Lines[i] = StoreSaleLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, Factor: l.Factor.String(), Qty: qty(l.Qty),
			UnitPrice: money.String(l.UnitPrice), DiscountKind: string(l.DiscountKind), DiscountValue: price(l.DiscountValue),
			NetAmount: money.String(l.NetAmount), LineAmount: money.String(l.LineAmount), ReturnedQty: qty(l.ReturnedQty),
			ReturnedAmount: money.String(l.ReturnedAmount), Item: toDocItem(l.Item)}
	}
	for i, r := range s.Returns {
		x := StoreSaleReturnResponse{ID: r.ID, Number: r.Number, BusinessDate: r.BusinessDate.Format(dateLayout), CashAccount: r.CashAccount,
			TotalAmount: money.String(r.TotalAmount), DebtAmount: money.String(r.DebtAmount), Reason: r.Reason, CreatedName: r.CreatedName,
			CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339), Lines: make([]StoreSaleReturnLineResponse, len(r.Lines))}
		for j, l := range r.Lines {
			x.Lines[j] = StoreSaleReturnLineResponse{LineID: l.SaleLineID, Qty: qty(l.Qty), Restock: l.Restock, LineAmount: money.String(l.LineAmount)}
		}
		out.Returns[i] = x
	}
	return out
}

type StoreSaleSummaryResponse struct {
	ID             string  `json:"id"`
	Number         *string `json:"number"`
	Branch         string  `json:"branch" example:"Jakarta"`
	BusinessDate   string  `json:"business_date"`
	BuyerName      string  `json:"buyer_name"`
	Status         string  `json:"status" enums:"draft,posted,cancelled,voided"`
	PaymentMethod  string  `json:"payment_method" enums:"cash,transfer,qris,credit"`
	TotalAmount    string  `json:"total_amount"`
	ReturnedAmount string  `json:"returned_amount"`
	OwedAmount     string  `json:"owed_amount"`
	DueDate        *string `json:"due_date"`
	Lines          int     `json:"lines"`
	CreatedName    string  `json:"created_name"`
	CreatedAt      string  `json:"created_at"`
}

type StoreSaleListResponse struct {
	List       []StoreSaleSummaryResponse     `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToStoreSaleListResponse(r *entity.StoreSaleList, page, limit int) StoreSaleListResponse {
	out := StoreSaleListResponse{List: make([]StoreSaleSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, s := range r.Items {
		out.List[i] = StoreSaleSummaryResponse{ID: s.ID, Number: s.Number, Branch: s.Branch, BusinessDate: s.BusinessDate.Format(dateLayout),
			BuyerName: s.BuyerName, Status: string(s.Status), PaymentMethod: string(s.PaymentMethod), TotalAmount: money.String(s.TotalAmount),
			ReturnedAmount: money.String(s.ReturnedAmount), OwedAmount: money.String(s.OwedAmount), DueDate: datePtr(s.DueDate), Lines: s.Lines, CreatedName: s.CreatedName,
			CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339)}
	}
	return out
}

type StoreItemUnitResponse struct {
	ID           string `json:"id"`
	Code         string `json:"code" example:"DUS"`
	Name         string `json:"name"`
	AllowDecimal bool   `json:"allow_decimal"`
	// Factor is how many base units it holds.
	Factor string `json:"factor" example:"12"`
}

type StoreItemResponse struct {
	VariantID    string  `json:"variant_id"`
	SKU          string  `json:"sku"`
	Barcode      string  `json:"barcode"`
	ProductID    string  `json:"product_id"`
	ProductName  string  `json:"product_name"`
	VariantLabel string  `json:"variant_label"`
	ImageURL     *string `json:"image_url"`
	// Price and Available are per base unit; Available leaves out what online orders hold.
	Price     string `json:"price" example:"75000"`
	Available string `json:"available" example:"10"`
	// Units: the base unit first.
	Units []StoreItemUnitResponse `json:"units"`
}

func ToStoreItemsResponse(items []entity.StoreItem) []StoreItemResponse {
	out := make([]StoreItemResponse, len(items))
	for i, x := range items {
		out[i] = StoreItemResponse{VariantID: x.VariantID, SKU: x.SKU, Barcode: x.Barcode, ProductID: x.ProductID, ProductName: x.ProductName,
			VariantLabel: x.VariantLabel, ImageURL: x.ImageURL, Price: money.String(x.Price), Available: qty(x.Available()),
			Units: make([]StoreItemUnitResponse, len(x.Units))}
		for j, n := range x.Units {
			out[i].Units[j] = StoreItemUnitResponse{ID: n.UnitID, Code: n.UnitCode, Name: n.UnitName, AllowDecimal: n.AllowDecimal, Factor: n.Factor.String()}
		}
	}
	return out
}
