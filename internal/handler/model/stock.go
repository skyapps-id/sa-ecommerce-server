package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
)

type StockMovementResponse struct {
	ID            string `json:"id"`
	DeltaOnHand   int    `json:"delta_on_hand"`
	DeltaReserved int    `json:"delta_reserved"`
	// Reason is adjustment, initial, order_reserve, order_commit, order_release or order_restock.
	Reason string `json:"reason"`
	// RefType is "order" when the movement came from one; RefID is its id.
	RefType *string `json:"ref_type"`
	RefID   *string `json:"ref_id"`
	// Note is the admin's note, or the order number.
	Note          string    `json:"note"`
	OnHandAfter   int       `json:"on_hand_after"`
	ReservedAfter int       `json:"reserved_after"`
	CreatedAt     time.Time `json:"created_at"`
}

type StockMovementVariantResponse struct {
	ID            string `json:"id"`
	SKU           string `json:"sku"`
	StockOnHand   int    `json:"stock_on_hand"`
	StockReserved int    `json:"stock_reserved"`
}

type StockMovementListResponse struct {
	Variant    StockMovementVariantResponse   `json:"variant"`
	List       []StockMovementResponse        `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToStockMovementListResponse(r *entity.StockMovementList, page, limit int) StockMovementListResponse {
	out := StockMovementListResponse{
		Variant: StockMovementVariantResponse{
			ID: r.Variant.ID, SKU: r.Variant.SKU,
			StockOnHand: r.Variant.StockOnHand, StockReserved: r.Variant.StockReserved,
		},
		List:       make([]StockMovementResponse, len(r.Items)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, r.HasMore),
	}
	for i, m := range r.Items {
		out.List[i] = StockMovementResponse{
			ID: m.ID, DeltaOnHand: m.DeltaOnHand, DeltaReserved: m.DeltaReserved,
			Reason: m.Reason, RefType: m.RefType, RefID: m.RefID, Note: m.Note,
			OnHandAfter: m.OnHandAfter, ReservedAfter: m.ReservedAfter, CreatedAt: m.CreatedAt,
		}
	}
	return out
}
