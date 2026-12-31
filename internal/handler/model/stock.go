package model

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
)

// Stock (RFC 0010 §12). Quantities travel as decimal strings in base units
// unless a line names its unit; costs are rupiah decimal strings.

const dateLayout = "2006-01-02"

func qty(d decimal.Decimal) string { return d.Round(3).String() }

func cost(d decimal.Decimal) string { return d.Round(4).String() }

func costPtr(d *decimal.Decimal) *string {
	if d == nil {
		return nil
	}
	s := cost(*d)
	return &s
}

func datePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func timePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// ParseDate reads an optional yyyy-mm-dd date into dec's field errors.
func (p *DecimalFields) Date(field string, s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t, err := time.Parse(dateLayout, *s)
	if err != nil {
		p.fail(field, "must be a date yyyy-mm-dd")
		return nil
	}
	return &t
}

// --- Stock list ------------------------------------------------------------------

type StockRowResponse struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	// Barcode is empty without one.
	Barcode string `json:"barcode"`
	// VariantLabel joins option values, e.g. "M / Merah"; empty for a single variant.
	VariantLabel  string  `json:"variant_label"`
	IsActive      bool    `json:"is_active"`
	ProductID     string  `json:"product_id"`
	ProductName   string  `json:"product_name"`
	ProductStatus string  `json:"product_status"`
	ImageURL      *string `json:"image_url"`
	UnitCode      string  `json:"unit_code" example:"PCS"`
	// OtherUnits are the variant's other unit codes, smallest first.
	OtherUnits []string `json:"other_units" example:"DUS"`
	Price      string   `json:"price" example:"75000"`
	// LastPurchaseCost is per base unit before VAT; null before any purchase.
	LastPurchaseCost *string `json:"last_purchase_cost" example:"45000"`
	LotTracked       bool    `json:"lot_tracked"`
	CostMethod       string  `json:"cost_method" enums:"average,fifo"`
	// MinStock is where the stock counts as low.
	MinStock  string `json:"min_stock" example:"5"`
	OnHand    string `json:"on_hand" example:"12"`
	Reserved  string `json:"reserved" example:"2"`
	Available string `json:"available" example:"10"`
	// AvgCost is the value per base unit on hand; Value is on hand × cost.
	AvgCost string `json:"avg_cost" example:"45000"`
	Value   string `json:"value" example:"540000"`
	// NearestExpiry is the earliest expiry of a batch with stock (yyyy-mm-dd).
	NearestExpiry *string `json:"nearest_expiry"`
	// Branches say where the stock is; one without any is left out.
	Branches []StockAtBranchResponse `json:"branches"`
}

type StockAtBranchResponse struct {
	BranchID  string `json:"branch_id"`
	Branch    string `json:"branch" example:"Jakarta"`
	OnHand    string `json:"on_hand" example:"12"`
	Reserved  string `json:"reserved" example:"2"`
	Available string `json:"available" example:"10"`
}

type StockListResponse struct {
	List []StockRowResponse `json:"list"`
	// ExpiryWarningDays is how far ahead the expiring filter looks.
	ExpiryWarningDays int                            `json:"expiry_warning_days"`
	Pagination        response.HasMorePaginationMeta `json:"pagination"`
}

func ToStockListResponse(r *entity.StockList, page, limit int) StockListResponse {
	out := StockListResponse{
		List:              make([]StockRowResponse, len(r.Items)),
		ExpiryWarningDays: entity.ExpiryWarningDays,
		Pagination:        response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, s := range r.Items {
		out.List[i] = StockRowResponse{VariantID: s.VariantID, SKU: s.SKU, Barcode: s.Barcode, VariantLabel: s.VariantLabel,
			IsActive: s.IsActive, ProductID: s.ProductID, ProductName: s.ProductName,
			ProductStatus: string(s.ProductStatus), ImageURL: s.ImageURL, UnitCode: s.UnitCode,
			OtherUnits: s.OtherUnits, Price: money.String(s.Price), LastPurchaseCost: costPtr(s.LastPurchaseCost),
			LotTracked: s.LotTracked, CostMethod: string(s.CostMethod), MinStock: qty(s.MinStock),
			OnHand: qty(s.OnHand), Reserved: qty(s.Reserved), Available: qty(s.Available()),
			AvgCost: cost(s.AvgCost()), Value: money.String(s.Value), NearestExpiry: datePtr(s.NearestExpiry),
			Branches: make([]StockAtBranchResponse, len(s.Branches))}
		for j, b := range s.Branches {
			out.List[i].Branches[j] = StockAtBranchResponse{BranchID: b.BranchID, Branch: b.Branch,
				OnHand: qty(b.OnHand), Reserved: qty(b.Reserved), Available: qty(b.OnHand.Sub(b.Reserved))}
		}
	}
	return out
}

// --- Ledger --------------------------------------------------------------------------

type LedgerRowResponse struct {
	ID           string `json:"id"`
	OccurredAt   string `json:"occurred_at"`
	BusinessDate string `json:"business_date" example:"2026-12-29"`
	MovementType string `json:"movement_type" enums:"receipt,issue,adjustment,return_in,return_out,transfer_in,transfer_out,reversal"`
	// ReferenceType is order, stock_adjustment, stock_opname or stock_transfer.
	ReferenceType   string `json:"reference_type"`
	ReferenceID     string `json:"reference_id"`
	ReferenceNumber string `json:"reference_number" example:"ADJ-2026-00002"`
	VariantID       string `json:"variant_id"`
	SKU             string `json:"sku"`
	VariantLabel    string `json:"variant_label"`
	ProductID       string `json:"product_id"`
	ProductName     string `json:"product_name"`
	WarehouseID     string `json:"warehouse_id"`
	WarehouseName   string `json:"warehouse_name"`
	BatchCode       string `json:"batch_code"`
	// Qty is signed, in UnitCode; QtyBase is signed, in the base unit.
	Qty      string `json:"qty" example:"-2"`
	UnitCode string `json:"unit_code" example:"DUS"`
	QtyBase  string `json:"qty_base" example:"-24"`
	UnitCost string `json:"unit_cost" example:"4500"`
	// TotalCost is signed like the quantity.
	TotalCost string `json:"total_cost" example:"-108000"`
	// BalanceAfter is the stock of the cell (variant × warehouse × batch) after the movement.
	BalanceAfter string  `json:"balance_after" example:"36"`
	ReversalOfID *string `json:"reversal_of_id"`
	UserName     string  `json:"user_name"`
	Notes        string  `json:"notes"`
	Branch       string  `json:"branch" example:"Jakarta"`
}

type LedgerResponse struct {
	List       []LedgerRowResponse            `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToLedgerResponse(r *entity.Ledger, page, limit int) LedgerResponse {
	out := LedgerResponse{List: make([]LedgerRowResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, x := range r.Items {
		out.List[i] = LedgerRowResponse{ID: x.ID, OccurredAt: x.OccurredAt.UTC().Format(time.RFC3339),
			BusinessDate: x.BusinessDate.Format(dateLayout), MovementType: string(x.MovementType),
			ReferenceType: x.ReferenceType, ReferenceID: x.ReferenceID, ReferenceNumber: x.ReferenceNumber,
			VariantID: x.VariantID, SKU: x.SKU, VariantLabel: x.VariantLabel, ProductID: x.ProductID,
			ProductName: x.ProductName, WarehouseID: x.WarehouseID, WarehouseName: x.WarehouseName,
			BatchCode: x.BatchCode, Qty: qty(x.Qty), UnitCode: x.UnitCode, QtyBase: qty(x.QtyBase),
			UnitCost: cost(x.UnitCost), TotalCost: money.String(x.TotalCost), BalanceAfter: qty(x.BalanceAfter),
			ReversalOfID: x.ReversalOfID, UserName: x.UserName, Notes: x.Notes, Branch: x.Branch}
	}
	return out
}

type BatchRowResponse struct {
	ID            string `json:"id"`
	BatchCode     string `json:"batch_code"`
	ExpiryDate    string `json:"expiry_date" example:"2027-06-30"`
	ReceivedDate  string `json:"received_date"`
	Expired       bool   `json:"expired"`
	WarehouseID   string `json:"warehouse_id"`
	WarehouseName string `json:"warehouse_name"`
	OnHand        string `json:"on_hand"`
	Reserved      string `json:"reserved"`
	Branch        string `json:"branch" example:"Jakarta"`
}

func ToBatchRowsResponse(rows []entity.BatchRow, today time.Time) []BatchRowResponse {
	out := make([]BatchRowResponse, len(rows))
	for i, b := range rows {
		out[i] = BatchRowResponse{ID: b.ID, BatchCode: b.BatchCode, ExpiryDate: b.ExpiryDate.Format(dateLayout),
			ReceivedDate: b.ReceivedDate.Format(dateLayout), Expired: b.Expired(today), WarehouseID: b.WarehouseID,
			WarehouseName: b.WarehouseName, OnHand: qty(b.OnHand), Reserved: qty(b.Reserved), Branch: b.Branch}
	}
	return out
}

// --- Warehouses & units --------------------------------------------------------------

type WarehouseRequest struct {
	// BranchID: empty keeps the branch, or takes the head office for a new one.
	BranchID string `json:"branch_id" validate:"omitempty,uuid"`
	Code     string `json:"code" validate:"required,max=16" example:"TOKO1"`
	Name     string `json:"name" validate:"required,max=100"`
	Address  string `json:"address" validate:"max=500"`
}

type ActiveRequest struct {
	IsActive bool `json:"is_active"`
}

type WarehouseResponse struct {
	ID       string `json:"id"`
	BranchID string `json:"branch_id"`
	Branch   string `json:"branch"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	IsActive bool   `json:"is_active"`
	IsSystem bool   `json:"is_system"`
	// IsOnline: its branch's online orders reserve and ship from this warehouse.
	IsOnline bool `json:"is_online"`
	// HasStock: it still holds or reserves stock, so it cannot be switched off.
	HasStock    bool   `json:"has_stock"`
	HasMovement bool   `json:"has_movement"`
	CreatedAt   string `json:"created_at"`
}

func ToWarehouseResponse(w *entity.Warehouse) WarehouseResponse {
	return WarehouseResponse{ID: w.ID, BranchID: w.BranchID, Branch: w.Branch, Code: w.Code, Name: w.Name, Address: w.Address, IsActive: w.IsActive,
		IsSystem: w.IsSystem, IsOnline: w.IsOnline, HasStock: w.HasStock, HasMovement: w.HasMovement,
		CreatedAt: w.CreatedAt.UTC().Format(time.RFC3339)}
}

func ToWarehousesResponse(ws []entity.Warehouse) []WarehouseResponse {
	out := make([]WarehouseResponse, len(ws))
	for i := range ws {
		out[i] = ToWarehouseResponse(&ws[i])
	}
	return out
}

type UnitRequest struct {
	Code         string `json:"code" validate:"required,max=16" example:"DUS"`
	Name         string `json:"name" validate:"required,max=50" example:"Dus"`
	AllowDecimal bool   `json:"allow_decimal"`
	// IsActive defaults to true.
	IsActive *bool `json:"is_active"`
}

type UnitResponse struct {
	ID           string `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	AllowDecimal bool   `json:"allow_decimal"`
	IsActive     bool   `json:"is_active"`
	IsSystem     bool   `json:"is_system"`
	// InUse: a variant counts in it, so it cannot be switched off.
	InUse bool `json:"in_use"`
}

func ToUnitResponse(u *entity.Unit) UnitResponse {
	return UnitResponse{ID: u.ID, Code: u.Code, Name: u.Name, AllowDecimal: u.AllowDecimal, IsActive: u.IsActive,
		IsSystem: u.IsSystem, InUse: u.InUse}
}

func ToUnitsResponse(us []entity.Unit) []UnitResponse {
	out := make([]UnitResponse, len(us))
	for i := range us {
		out[i] = ToUnitResponse(&us[i])
	}
	return out
}

// --- Stock documents -----------------------------------------------------------------

// StockLineRequest is one line of a stock document.
type StockLineRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid"`
	// UnitID defaults to the variant's base unit.
	UnitID string `json:"unit_id" validate:"omitempty,uuid"`
	// Qty in the line's unit, a decimal string above 0 (0 allowed in a stock count).
	Qty string `json:"qty" validate:"required" example:"2"`
	// Reason (adjustments only): opening and found add stock; loss, damage, scrap and expiry remove it.
	Reason string `json:"reason" validate:"omitempty,oneof=opening found loss damage scrap expiry" enums:"opening,found,loss,damage,scrap,expiry"`
	// UnitCost per line unit for stock coming in; empty uses the average cost.
	UnitCost *string `json:"unit_cost" example:"54000"`
	// Lot-tracked products: an existing batch_id, or batch_code (+ expiry_date for a new batch).
	BatchID    *string `json:"batch_id" validate:"omitempty,uuid"`
	BatchCode  string  `json:"batch_code" validate:"max=64"`
	ExpiryDate *string `json:"expiry_date" example:"2027-06-30"`
	Notes      string  `json:"notes" validate:"max=500"`
}

func (r StockLineRequest) toEntity(dec *DecimalFields, field string) entity.StockLineInput {
	return entity.StockLineInput{VariantID: r.VariantID, UnitID: r.UnitID, BatchID: r.BatchID, BatchCode: r.BatchCode,
		ExpiryDate: dec.Date(field+"expiry_date", r.ExpiryDate), Qty: dec.Parse(field+"qty", r.Qty),
		UnitCost: dec.Optional(field+"unit_cost", r.UnitCost), Reason: entity.AdjustmentReason(r.Reason), Notes: r.Notes}
}

func linesToEntity(dec *DecimalFields, lines []StockLineRequest) []entity.StockLineInput {
	out := make([]entity.StockLineInput, len(lines))
	for i, l := range lines {
		out[i] = l.toEntity(dec, fmt.Sprintf("lines[%d].", i))
	}
	return out
}

// QuickAdjustRequest is the product page's "Atur stok": one posted adjustment line.
type QuickAdjustRequest struct {
	// WarehouseID defaults to the online warehouse.
	WarehouseID string `json:"warehouse_id" validate:"omitempty,uuid"`
	UnitID      string `json:"unit_id" validate:"omitempty,uuid"`
	Qty         string `json:"qty" validate:"required" example:"5"`
	Reason      string `json:"reason" validate:"required,oneof=opening found loss damage scrap expiry" enums:"opening,found,loss,damage,scrap,expiry"`
	// UnitCost per unit for stock coming in; required while the item has no cost yet.
	UnitCost   *string `json:"unit_cost" example:"54000"`
	BatchID    *string `json:"batch_id" validate:"omitempty,uuid"`
	BatchCode  string  `json:"batch_code" validate:"max=64"`
	ExpiryDate *string `json:"expiry_date" example:"2027-06-30"`
	Notes      string  `json:"notes" validate:"max=500"`
}

func (r QuickAdjustRequest) ToEntity(variantID string) (entity.StockLineInput, error) {
	var dec DecimalFields
	l := StockLineRequest{VariantID: variantID, UnitID: r.UnitID, Qty: r.Qty, Reason: r.Reason, UnitCost: r.UnitCost,
		BatchID: r.BatchID, BatchCode: r.BatchCode, ExpiryDate: r.ExpiryDate, Notes: r.Notes}.toEntity(&dec, "")
	return l, dec.Err()
}

type AdjustmentRequest struct {
	WarehouseID string `json:"warehouse_id" validate:"required,uuid"`
	// BusinessDate defaults to today (yyyy-mm-dd); not in the future.
	BusinessDate *string            `json:"business_date" example:"2026-12-29"`
	Notes        string             `json:"notes" validate:"max=500"`
	Lines        []StockLineRequest `json:"lines" validate:"required,min=1,max=500,dive"`
}

func (r AdjustmentRequest) ToEntity() (entity.AdjustmentInput, error) {
	var dec DecimalFields
	in := entity.AdjustmentInput{WarehouseID: r.WarehouseID, BusinessDate: dec.Date("business_date", r.BusinessDate),
		Notes: r.Notes, Lines: linesToEntity(&dec, r.Lines)}
	return in, dec.Err()
}

type OpnameRequest struct {
	WarehouseID  string  `json:"warehouse_id" validate:"required,uuid"`
	BusinessDate *string `json:"business_date" example:"2026-12-29"`
	// Scope: all items, one category (category_id), or items picked while counting.
	Scope      string  `json:"scope" validate:"required,oneof=all category items" enums:"all,category,items"`
	CategoryID *string `json:"category_id" validate:"omitempty,uuid"`
	Notes      string  `json:"notes" validate:"max=500"`
}

func (r OpnameRequest) ToEntity() (entity.OpnameInput, error) {
	var dec DecimalFields
	in := entity.OpnameInput{WarehouseID: r.WarehouseID, BusinessDate: dec.Date("business_date", r.BusinessDate),
		Scope: entity.OpnameScope(r.Scope), CategoryID: r.CategoryID, Notes: r.Notes}
	return in, dec.Err()
}

type OpnameCountRequest struct {
	// Lines are counted quantities; counting a cell again replaces it.
	Lines []StockLineRequest `json:"lines" validate:"max=500,dive"`
	// Remove lists line ids to drop.
	Remove []string `json:"remove" validate:"max=500,dive,uuid"`
}

func (r OpnameCountRequest) ToEntity() ([]entity.StockLineInput, error) {
	var dec DecimalFields
	return linesToEntity(&dec, r.Lines), dec.Err()
}

type TransferRequest struct {
	SourceWarehouseID string             `json:"source_warehouse_id" validate:"required,uuid"`
	DestWarehouseID   string             `json:"dest_warehouse_id" validate:"required,uuid"`
	BusinessDate      *string            `json:"business_date" example:"2026-12-29"`
	Notes             string             `json:"notes" validate:"max=500"`
	Lines             []StockLineRequest `json:"lines" validate:"required,min=1,max=500,dive"`
}

func (r TransferRequest) ToEntity() (entity.TransferInput, error) {
	var dec DecimalFields
	in := entity.TransferInput{SourceID: r.SourceWarehouseID, DestID: r.DestWarehouseID,
		BusinessDate: dec.Date("business_date", r.BusinessDate), Notes: r.Notes, Lines: linesToEntity(&dec, r.Lines)}
	return in, dec.Err()
}

type DocItemResponse struct {
	ProductID    string  `json:"product_id"`
	ProductName  string  `json:"product_name"`
	SKU          string  `json:"sku"`
	VariantLabel string  `json:"variant_label"`
	UnitCode     string  `json:"unit_code"`
	BatchCode    string  `json:"batch_code"`
	ExpiryDate   *string `json:"expiry_date"`
	LotTracked   bool    `json:"lot_tracked"`
}

func toDocItem(it entity.DocLineItem) DocItemResponse {
	return DocItemResponse{ProductID: it.ProductID, ProductName: it.ProductName, SKU: it.SKU,
		VariantLabel: it.VariantLabel, UnitCode: it.UnitCode, BatchCode: it.BatchCode,
		ExpiryDate: datePtr(it.ExpiryDate), LotTracked: it.LotTracked}
}

// DocHeaderResponse is what every stock document shares.
type DocHeaderResponse struct {
	ID     string  `json:"id"`
	Number *string `json:"number" example:"ADJ-2026-00002"`
	// Status: draft can change; posted moved the stock; cancelled never will.
	Status       string  `json:"status" enums:"draft,posted,cancelled"`
	BusinessDate string  `json:"business_date"`
	Notes        string  `json:"notes"`
	CreatedName  string  `json:"created_name"`
	PostedName   string  `json:"posted_name"`
	PostedAt     *string `json:"posted_at"`
	CreatedAt    string  `json:"created_at"`
}

func docHeader(id string, number *string, status entity.DocStatus, day time.Time, notes, created, posted string, postedAt *time.Time, createdAt time.Time) DocHeaderResponse {
	return DocHeaderResponse{ID: id, Number: number, Status: string(status), BusinessDate: day.Format(dateLayout),
		Notes: notes, CreatedName: created, PostedName: posted, PostedAt: timePtr(postedAt),
		CreatedAt: createdAt.UTC().Format(time.RFC3339)}
}

type AdjustmentLineResponse struct {
	ID        string  `json:"id"`
	VariantID string  `json:"variant_id"`
	UnitID    string  `json:"unit_id"`
	BatchID   *string `json:"batch_id"`
	Factor    string  `json:"factor" example:"12"`
	Reason    string  `json:"reason"`
	// Qty is signed, in the line's unit.
	Qty      string          `json:"qty" example:"-2"`
	UnitCost *string         `json:"unit_cost"`
	Notes    string          `json:"notes"`
	Item     DocItemResponse `json:"item"`
}

type AdjustmentResponse struct {
	DocHeaderResponse
	WarehouseID string                   `json:"warehouse_id"`
	Warehouse   string                   `json:"warehouse"`
	Lines       []AdjustmentLineResponse `json:"lines"`
}

func ToAdjustmentResponse(a *entity.StockAdjustment) AdjustmentResponse {
	out := AdjustmentResponse{DocHeaderResponse: docHeader(a.ID, a.Number, a.Status, a.BusinessDate, a.Notes,
		a.CreatedName, a.PostedName, a.PostedAt, a.CreatedAt), WarehouseID: a.WarehouseID, Warehouse: a.Warehouse,
		Lines: make([]AdjustmentLineResponse, len(a.Lines))}
	for i, l := range a.Lines {
		out.Lines[i] = AdjustmentLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Factor: l.Factor.String(), Reason: string(l.Reason), Qty: qty(l.Qty), UnitCost: costPtr(l.UnitCost),
			Notes: l.Notes, Item: toDocItem(l.Item)}
	}
	return out
}

type OpnameLineResponse struct {
	ID        string  `json:"id"`
	VariantID string  `json:"variant_id"`
	UnitID    string  `json:"unit_id"`
	BatchID   *string `json:"batch_id"`
	Factor    string  `json:"factor"`
	// SystemQty, CountedQty and Diff are in the base unit; SystemQty is the stock when counted.
	SystemQty  string          `json:"system_qty"`
	CountedQty string          `json:"counted_qty"`
	Diff       string          `json:"diff"`
	CountedAt  string          `json:"counted_at"`
	UnitCost   *string         `json:"unit_cost"`
	Item       DocItemResponse `json:"item"`
}

type OpnameResponse struct {
	DocHeaderResponse
	WarehouseID  string               `json:"warehouse_id"`
	Warehouse    string               `json:"warehouse"`
	Scope        string               `json:"scope" enums:"all,category,items"`
	CategoryID   *string              `json:"category_id"`
	CategoryName string               `json:"category_name"`
	Lines        []OpnameLineResponse `json:"lines"`
}

func ToOpnameResponse(o *entity.StockOpname) OpnameResponse {
	out := OpnameResponse{DocHeaderResponse: docHeader(o.ID, o.Number, o.Status, o.BusinessDate, o.Notes,
		o.CreatedName, o.PostedName, o.PostedAt, o.CreatedAt), WarehouseID: o.WarehouseID, Warehouse: o.Warehouse,
		Scope: string(o.Scope), CategoryID: o.CategoryID, CategoryName: o.CategoryName,
		Lines: make([]OpnameLineResponse, len(o.Lines))}
	for i := range o.Lines {
		l := &o.Lines[i]
		out.Lines[i] = OpnameLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Factor: l.Factor.String(), SystemQty: qty(l.SystemQty), CountedQty: qty(l.CountedQty), Diff: qty(l.Diff()),
			CountedAt: l.CountedAt.UTC().Format(time.RFC3339), UnitCost: costPtr(l.UnitCost), Item: toDocItem(l.Item)}
	}
	return out
}

type OpnameItemResponse struct {
	VariantID    string `json:"variant_id"`
	ProductName  string `json:"product_name"`
	SKU          string `json:"sku"`
	VariantLabel string `json:"variant_label"`
	UnitID       string `json:"unit_id"`
	UnitCode     string `json:"unit_code"`
	LotTracked   bool   `json:"lot_tracked"`
	// OnHand is the stock in the opname's warehouse now, in the base unit.
	OnHand  string `json:"on_hand"`
	Counted bool   `json:"counted"`
}

func ToOpnameItemsResponse(items []entity.OpnameItem) []OpnameItemResponse {
	out := make([]OpnameItemResponse, len(items))
	for i, x := range items {
		out[i] = OpnameItemResponse{VariantID: x.VariantID, ProductName: x.ProductName, SKU: x.SKU,
			VariantLabel: x.VariantLabel, UnitID: x.UnitID, UnitCode: x.UnitCode, LotTracked: x.LotTracked,
			OnHand: qty(x.OnHand), Counted: x.Counted}
	}
	return out
}

type TransferLineResponse struct {
	ID        string  `json:"id"`
	VariantID string  `json:"variant_id"`
	UnitID    string  `json:"unit_id"`
	BatchID   *string `json:"batch_id"`
	Factor    string  `json:"factor"`
	Qty       string  `json:"qty"`
	// UnitCost per base unit, set when posted.
	UnitCost *string         `json:"unit_cost"`
	Item     DocItemResponse `json:"item"`
}

type TransferResponse struct {
	DocHeaderResponse
	SourceWarehouseID string                 `json:"source_warehouse_id"`
	SourceWarehouse   string                 `json:"source_warehouse"`
	DestWarehouseID   string                 `json:"dest_warehouse_id"`
	DestWarehouse     string                 `json:"dest_warehouse"`
	Lines             []TransferLineResponse `json:"lines"`
}

func ToTransferResponse(t *entity.StockTransfer) TransferResponse {
	out := TransferResponse{DocHeaderResponse: docHeader(t.ID, t.Number, t.Status, t.BusinessDate, t.Notes,
		t.CreatedName, t.PostedName, t.PostedAt, t.CreatedAt), SourceWarehouseID: t.SourceID,
		SourceWarehouse: t.Source, DestWarehouseID: t.DestID, DestWarehouse: t.Dest,
		Lines: make([]TransferLineResponse, len(t.Lines))}
	for i, l := range t.Lines {
		out.Lines[i] = TransferLineResponse{ID: l.ID, VariantID: l.VariantID, UnitID: l.UnitID, BatchID: l.BatchID,
			Factor: l.Factor.String(), Qty: qty(l.Qty), UnitCost: costPtr(l.UnitCost), Item: toDocItem(l.Item)}
	}
	return out
}

type StockDocSummaryResponse struct {
	ID     string  `json:"id"`
	Number *string `json:"number"`
	// Warehouse is the source of a transfer; Dest its destination ("" otherwise).
	Warehouse    string  `json:"warehouse"`
	Dest         string  `json:"dest"`
	BusinessDate string  `json:"business_date"`
	Status       string  `json:"status" enums:"draft,posted,cancelled"`
	Notes        string  `json:"notes"`
	Lines        int     `json:"lines"`
	CreatedName  string  `json:"created_name"`
	CreatedAt    string  `json:"created_at"`
	PostedAt     *string `json:"posted_at"`
	Branch       string  `json:"branch" example:"Jakarta"`
	// DestBranch is the destination's, of a transfer.
	DestBranch string `json:"dest_branch"`
}

type StockDocListResponse struct {
	List       []StockDocSummaryResponse      `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToStockDocListResponse(r *entity.StockDocList, page, limit int) StockDocListResponse {
	out := StockDocListResponse{List: make([]StockDocSummaryResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore)}
	for i, d := range r.Items {
		out.List[i] = StockDocSummaryResponse{ID: d.ID, Number: d.Number, Warehouse: d.Warehouse, Dest: d.Dest,
			BusinessDate: d.BusinessDate.Format(dateLayout), Status: string(d.Status), Notes: d.Notes, Lines: d.Lines,
			CreatedName: d.CreatedName, CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339), PostedAt: timePtr(d.PostedAt),
			Branch: d.Branch, DestBranch: d.DestBranch}
	}
	return out
}
