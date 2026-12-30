package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
)

// ReviewSettingsBody is both the request and the response.
type ReviewSettingsBody struct {
	// Enabled shows reviews and ratings in the storefront and takes new ones.
	Enabled bool `json:"enabled"`
}

type RatingResponse struct {
	// Average has one decimal; 0 without reviews.
	Average float64 `json:"average" example:"4.8"`
	Count   int     `json:"count" example:"25"`
}

type ProductRatingResponse struct {
	RatingResponse
	// Stars counts reviews from one star to five.
	Stars []int `json:"stars" example:"0,0,1,3,21"`
}

func toRating(r *entity.RatingSummary) *RatingResponse {
	if r == nil {
		return nil
	}
	return &RatingResponse{Average: r.Average(), Count: r.Count()}
}

func toProductRating(r *entity.RatingSummary) *ProductRatingResponse {
	if r == nil {
		return nil
	}
	return &ProductRatingResponse{RatingResponse: *toRating(r), Stars: r.Stars[:]}
}

type PublicReviewResponse struct {
	ID string `json:"id"`
	// Author is a first name and an initial.
	Author       string     `json:"author" example:"Siti R."`
	VariantLabel string     `json:"variant_label"`
	Rating       int        `json:"rating"`
	Comment      string     `json:"comment"`
	Reply        string     `json:"reply"`
	RepliedAt    *time.Time `json:"replied_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type PublicReviewListResponse struct {
	List       []PublicReviewResponse         `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToPublicReviewListResponse(rows []entity.ProductReview, page, limit int, more bool) PublicReviewListResponse {
	out := PublicReviewListResponse{List: make([]PublicReviewResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		r := &rows[i]
		out.List[i] = PublicReviewResponse{ID: r.ID, Author: r.PublicAuthor(), VariantLabel: r.VariantLabel,
			Rating: r.Rating, Comment: r.Comment, Reply: r.Reply, RepliedAt: r.RepliedAt, CreatedAt: r.CreatedAt}
	}
	return out
}

// OrderReviewResponse is what the shopper wrote about an item.
type OrderReviewResponse struct {
	Rating  int    `json:"rating"`
	Comment string `json:"comment"`
	// IsHidden: the store does not show it on the product page.
	IsHidden  bool      `json:"is_hidden"`
	Reply     string    `json:"reply"`
	CreatedAt time.Time `json:"created_at"`
}

func ToOrderReviewResponse(r *entity.ProductReview) OrderReviewResponse {
	return OrderReviewResponse{Rating: r.Rating, Comment: r.Comment, IsHidden: r.IsHidden, Reply: r.Reply, CreatedAt: r.CreatedAt}
}

type WriteReviewRequest struct {
	Rating  int    `json:"rating" validate:"required,min=1,max=5" example:"5"`
	Comment string `json:"comment" validate:"max=1000"`
}

type ReviewVisibilityRequest struct {
	Hidden bool `json:"hidden"`
}

type ReviewReplyRequest struct {
	// Reply is shown under the review; empty takes it away.
	Reply string `json:"reply" validate:"max=1000"`
}

type AdminReviewResponse struct {
	ID           string     `json:"id"`
	ProductID    string     `json:"product_id"`
	ProductName  string     `json:"product_name"`
	ImageURL     *string    `json:"image_url"`
	VariantLabel string     `json:"variant_label"`
	OrderNo      string     `json:"order_no"`
	Author       string     `json:"author"`
	Rating       int        `json:"rating"`
	Comment      string     `json:"comment"`
	IsHidden     bool       `json:"is_hidden"`
	Reply        string     `json:"reply"`
	RepliedAt    *time.Time `json:"replied_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

func ToAdminReviewResponse(r *entity.ProductReview) AdminReviewResponse {
	return AdminReviewResponse{ID: r.ID, ProductID: r.ProductID, ProductName: r.ProductName, ImageURL: r.ImageURL,
		VariantLabel: r.VariantLabel, OrderNo: r.OrderNo, Author: r.AuthorName, Rating: r.Rating, Comment: r.Comment,
		IsHidden: r.IsHidden, Reply: r.Reply, RepliedAt: r.RepliedAt, CreatedAt: r.CreatedAt}
}

type AdminReviewListResponse struct {
	List       []AdminReviewResponse          `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToAdminReviewListResponse(rows []entity.ProductReview, page, limit int, more bool) AdminReviewListResponse {
	out := AdminReviewListResponse{List: make([]AdminReviewResponse, len(rows)),
		Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = ToAdminReviewResponse(&rows[i])
	}
	return out
}
