package entity

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// ReviewSettings switches product reviews on or off for the whole store
// (RFC 0016). Off hides them everywhere and takes no new ones; nothing is deleted.
type ReviewSettings struct {
	Enabled bool `json:"enabled"`
}

func DefaultReviewSettings() ReviewSettings { return ReviewSettings{Enabled: true} }

// ProductReview is a shopper's opinion of one ordered item.
type ProductReview struct {
	ID          string
	OrderItemID string
	ProductID   string
	Rating      int
	Comment     string
	// IsHidden: the store took it off the product page.
	IsHidden  bool
	Reply     string
	RepliedAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time

	// Read from the order.
	AuthorName   string
	VariantLabel string
	OrderNo      string
	ProductName  string
	ImageURL     *string
}

// PublicAuthor is the first name and the initial of the last one: enough to
// feel like a person, too little to find them.
func (r *ProductReview) PublicAuthor() string {
	parts := strings.Fields(r.AuthorName)
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	initial, _ := utf8.DecodeRuneInString(parts[len(parts)-1])
	return parts[0] + " " + strings.ToUpper(string(initial)) + "."
}

// RatingSummary counts a product's visible reviews per star; Stars[0] is one star.
type RatingSummary struct {
	Stars [5]int
}

func (r RatingSummary) Count() int {
	n := 0
	for _, c := range r.Stars {
		n += c
	}
	return n
}

// Average has one decimal; 0 without reviews.
func (r RatingSummary) Average() float64 {
	n, sum := 0, 0
	for i, c := range r.Stars {
		n += c
		sum += (i + 1) * c
	}
	if n == 0 {
		return 0
	}
	return math.Round(float64(sum)*10/float64(n)) / 10
}

type ReviewSort string

const (
	ReviewNewest  ReviewSort = "newest"
	ReviewHighest ReviewSort = "highest"
	ReviewLowest  ReviewSort = "lowest"
)

type ReviewStatus string

const (
	ReviewVisible ReviewStatus = "visible"
	ReviewHidden  ReviewStatus = "hidden"
)

type ReviewFilter struct {
	ProductID string
	// Ratings and Statuses keep any of these; empty keeps all.
	Ratings  []int
	Statuses []ReviewStatus
	// Query matches product, author, comment or order number.
	Query string
	Sort  ReviewSort
	Page  int
	Limit int
}
