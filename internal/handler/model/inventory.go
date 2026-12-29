package model

import (
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
)

type StockItemResponse struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	// VariantLabel joins option values in the product's option order, e.g. "M / Merah"; empty for a single variant.
	VariantLabel  string  `json:"variant_label"`
	IsActive      bool    `json:"is_active"`
	StockOnHand   int     `json:"stock_on_hand"`
	StockReserved int     `json:"stock_reserved"`
	Available     int     `json:"available"`
	ProductID     string  `json:"product_id"`
	ProductName   string  `json:"product_name"`
	ProductStatus string  `json:"product_status"`
	ImageURL      *string `json:"image_url"`
}

type StockCountsResponse struct {
	All int `json:"all"`
	Low int `json:"low"`
	Out int `json:"out"`
}

type StockListResponse struct {
	List   []StockItemResponse `json:"list"`
	Counts StockCountsResponse `json:"counts"`
	// LowAt is the most available stock that still counts as low.
	LowAt      int                            `json:"low_at"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToStockListResponse(r *entity.StockList, page, limit int) StockListResponse {
	out := StockListResponse{
		List:       make([]StockItemResponse, len(r.Items)),
		Counts:     StockCountsResponse(r.Counts),
		LowAt:      entity.LowStockThreshold,
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, s := range r.Items {
		out.List[i] = StockItemResponse{
			VariantID: s.VariantID, SKU: s.SKU, VariantLabel: s.VariantLabel, IsActive: s.IsActive,
			StockOnHand: s.StockOnHand, StockReserved: s.StockReserved, Available: s.Available(),
			ProductID: s.ProductID, ProductName: s.ProductName, ProductStatus: string(s.ProductStatus),
			ImageURL: s.ImageURL,
		}
	}
	return out
}

type StockLedgerRowResponse struct {
	StockMovementResponse
	VariantID    string `json:"variant_id"`
	SKU          string `json:"sku"`
	VariantLabel string `json:"variant_label"`
	ProductID    string `json:"product_id"`
	ProductName  string `json:"product_name"`
}

type StockLedgerResponse struct {
	List       []StockLedgerRowResponse       `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToStockLedgerResponse(r *entity.StockLedger, page, limit int) StockLedgerResponse {
	out := StockLedgerResponse{
		List:       make([]StockLedgerRowResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, row := range r.Items {
		m := row.StockMovement
		out.List[i] = StockLedgerRowResponse{
			StockMovementResponse: StockMovementResponse{
				ID: m.ID, DeltaOnHand: m.DeltaOnHand, DeltaReserved: m.DeltaReserved,
				Reason: m.Reason, RefType: m.RefType, RefID: m.RefID, Note: m.Note,
				OnHandAfter: m.OnHandAfter, ReservedAfter: m.ReservedAfter, CreatedAt: m.CreatedAt,
			},
			VariantID: m.VariantID, SKU: row.SKU, VariantLabel: row.VariantLabel,
			ProductID: row.ProductID, ProductName: row.ProductName,
		}
	}
	return out
}
