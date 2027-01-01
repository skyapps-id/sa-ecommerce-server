package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

type FlashSale struct {
	ID        string `gorm:"primaryKey"`
	Title     string
	StartsAt  time.Time
	EndsAt    time.Time
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (FlashSale) TableName() string { return "flash_sales" }

func (m *FlashSale) ToEntity() *entity.FlashSale {
	return &entity.FlashSale{ID: m.ID, Title: m.Title, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		IsActive: m.IsActive, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// FlashSaleItemRow is an item read with its variant and product for display.
type FlashSaleItemRow struct {
	ID               string
	FlashSaleID      string
	VariantID        string
	FlashPrice       decimal.Decimal
	Quota            int
	Sold             int
	PerCustomerLimit *int
	SortOrder        int
	ProductID        string
	SKU              string `gorm:"column:sku"`
	Options          JSONStringMap
	Price            decimal.Decimal
	CompareAtPrice   *decimal.Decimal
	StockOnHand      int
	StockReserved    int
	VariantActive    bool
	ProductName      string
	ProductSlug      string
	ProductStatus    string
	ShopOnly         bool
	OptionNames      JSONStrings
	Translations     ProductTranslations
	CategoryActive   bool
	ImageURL         *string
}

func (r *FlashSaleItemRow) ToEntity() entity.FlashSaleItem {
	return entity.FlashSaleItem{
		ID: r.ID, FlashSaleID: r.FlashSaleID, VariantID: r.VariantID, FlashPrice: r.FlashPrice,
		Quota: r.Quota, Sold: r.Sold, PerCustomerLimit: r.PerCustomerLimit, SortOrder: r.SortOrder,
		Variant: entity.ProductVariant{
			ID: r.VariantID, ProductID: r.ProductID, SKU: r.SKU, Options: map[string]string(r.Options),
			Price: r.Price, CompareAtPrice: r.CompareAtPrice,
			StockOnHand: r.StockOnHand, StockReserved: r.StockReserved, IsActive: r.VariantActive,
		},
		Product: entity.Product{
			ID: r.ProductID, Name: r.ProductName, Slug: r.ProductSlug,
			Status: entity.ProductStatus(r.ProductStatus), ShopOnly: r.ShopOnly, OptionNames: append([]string{}, r.OptionNames...),
			Translations: map[string]entity.ProductTranslation(r.Translations),
		},
		CategoryActive: r.CategoryActive,
		ImageURL:       r.ImageURL,
	}
}

// LiveFlashJoin adds the live flash offer of variant v as fl.* (RFC 0009 §2):
// the session is active and running, and quota is left. Active sessions do
// not overlap, so there is at most one.
const LiveFlashJoin = `
LEFT JOIN LATERAL (
    SELECT fi.id AS flash_item_id, fi.flash_price, fi.quota AS flash_quota, fi.sold AS flash_sold,
           fi.per_customer_limit AS flash_limit, fs.ends_at AS flash_ends_at
    FROM flash_sale_items fi
    JOIN flash_sales fs ON fs.id = fi.flash_sale_id
    WHERE fi.variant_id = v.id AND fs.is_active
      AND fs.starts_at <= now() AND now() < fs.ends_at AND fi.sold < fi.quota
    ORDER BY fs.starts_at
    LIMIT 1
) fl ON true`

// FlashBoughtBy counts what a customer holds under the offer fl, in orders
// that still count; the customer is the expression given.
func FlashBoughtBy(customer string) string {
	return `COALESCE((
    SELECT SUM(oi.quantity) FROM order_items oi JOIN orders o ON o.id = oi.order_id
    WHERE oi.flash_sale_item_id = fl.flash_item_id AND o.customer_id = ` + customer + `
      AND o.status NOT IN ('EXPIRED', 'CANCELLED')), 0) AS flash_bought`
}

// FlashOfferColumns are the fl.* columns a read selects with LiveFlashJoin.
const FlashOfferColumns = `fl.flash_item_id, fl.flash_price, fl.flash_quota, fl.flash_sold, fl.flash_limit, fl.flash_ends_at`

// FlashOfferRow scans the columns of LiveFlashJoin (and flash_bought).
type FlashOfferRow struct {
	FlashItemID *string
	FlashPrice  *decimal.Decimal
	FlashQuota  *int
	FlashSold   *int
	FlashLimit  *int
	FlashEndsAt *time.Time
	FlashBought int
}

func (r FlashOfferRow) ToEntity() *entity.FlashOffer {
	if r.FlashItemID == nil || r.FlashPrice == nil || r.FlashEndsAt == nil {
		return nil
	}
	return &entity.FlashOffer{
		ItemID: *r.FlashItemID, Price: *r.FlashPrice, EndsAt: *r.FlashEndsAt,
		Quota: derefInt(r.FlashQuota), Sold: derefInt(r.FlashSold), PerCustomerLimit: r.FlashLimit,
		Bought: r.FlashBought,
	}
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
