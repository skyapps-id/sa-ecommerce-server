package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// MarketplaceJob is an order to read from the marketplace.
type MarketplaceJob struct {
	ShopID   string
	Number   string
	Version  int
	Attempts int
}

// MarketplaceAllocation is stock a line of an order holds.
type MarketplaceAllocation struct {
	LineID string
	entity.StockAllocation
}

// StockToSend is a listing whose stock at the marketplace is not ours.
type StockToSend struct {
	ListingID string
	ItemID    string
	ModelID   string
	Available int
}

// MarketplaceRepository keeps the shops on a marketplace (RFC 0031). Reads of
// one document return gorm.ErrRecordNotFound.
type MarketplaceRepository interface {
	Shops(ctx context.Context) ([]entity.MarketplaceShop, error)
	Shop(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceShop, error)
	// SaveShop adds a shop, or gives new tokens to the one with its external id.
	SaveShop(ctx context.Context, tx *gorm.DB, s *entity.MarketplaceShop) error
	UpdateShop(ctx context.Context, tx *gorm.DB, id string, fields map[string]any) error
	// ConnectedIDs are the shops of a mode at the platform: external id to id.
	ConnectedIDs(ctx context.Context, mode string) (map[string]string, error)
	// WantOrders and WantProducts take the shops to read from now; no other
	// server gets the same ones.
	WantOrders(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error)
	WantProducts(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error)
	WantWallets(ctx context.Context, mode string, before, now time.Time) ([]entity.MarketplaceShop, error)

	// SaveWallet adds the entries that are not there yet.
	SaveWallet(ctx context.Context, tx *gorm.DB, list []entity.MarketplaceWalletEntry) error
	// MatchWallet closes the payouts of orders that are here.
	MatchWallet(ctx context.Context, tx *gorm.DB, shopID string) error
	// WalletToBook are the open entries of these kinds, the oldest first.
	WalletToBook(ctx context.Context, shopID string, kinds []string, limit int) ([]string, error)
	WalletEntry(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceWalletEntry, error)
	// Withdrawal is the one with a number, nil when there is none.
	Withdrawal(ctx context.Context, tx *gorm.DB, shopID, withdrawalID string) (*entity.MarketplaceWalletEntry, error)
	UpdateWalletEntry(ctx context.Context, tx *gorm.DB, id string, fields map[string]any) error
	// WalletEntries fills the items and the count of those open.
	WalletEntries(ctx context.Context, f entity.MarketplaceWalletFilter) (*entity.MarketplaceWallet, error)
	// CategoryID is a built-in expense category.
	CategoryID(ctx context.Context, tx *gorm.DB, key string) (string, error)

	// SaveListings replaces what a shop listed at a time and finds the variants
	// by SKU; what was added since stays.
	SaveListings(ctx context.Context, tx *gorm.DB, shopID string, at time.Time, list []entity.MarketplaceListing) error
	// AddListings saves listings with the variant each is, as if mapped by hand.
	AddListings(ctx context.Context, tx *gorm.DB, shopID string, list []entity.MarketplaceListing) error
	// ItemListings are those of one item, once its SKUs were looked up again.
	ItemListings(ctx context.Context, shopID, itemID string) ([]entity.MarketplaceListing, error)
	// Listed: the shop has a listing of this product.
	Listed(ctx context.Context, shopID, productID string) (bool, error)
	// ShopStock is what the shop may sell of a product, by variant.
	ShopStock(ctx context.Context, shopID, productID string) (map[string]int, error)
	// PublishSettings are nil for a category nothing was published from.
	PublishSettings(ctx context.Context, shopID, categoryID string) (*entity.MarketplacePublishSettings, error)
	SavePublishSettings(ctx context.Context, tx *gorm.DB, shopID, categoryID string, s *entity.MarketplacePublishSettings) error
	// EnsureListing finds the listing of an ordered item, or adds it.
	EnsureListing(ctx context.Context, tx *gorm.DB, l *entity.MarketplaceListing) error
	Listings(ctx context.Context, f entity.MarketplaceListingFilter) (*entity.MarketplaceListingList, error)
	Listing(ctx context.Context, id string) (*entity.MarketplaceListing, error)
	ListingVariant(ctx context.Context, tx *gorm.DB, id string) (*string, error)
	// SetListingVariant maps by hand; automatic gives the choice back to the SKU.
	SetListingVariant(ctx context.Context, tx *gorm.DB, id string, variantID *string, automatic bool) error
	VariantExists(ctx context.Context, id string) (bool, error)
	// StockToSend leaves out variants that never had stock here: nobody counted them yet.
	StockToSend(ctx context.Context, shopID string, now time.Time, limit int) ([]StockToSend, error)
	// SetListingStock keeps what was sent, or why it was refused.
	SetListingStock(ctx context.Context, id string, stock *int, refusal string, retry *time.Time) error
	// FillLinks gives products without a link to the marketplace the one of
	// their listing; productID is empty for all of them.
	FillLinks(ctx context.Context, shopID, productID string) (int, error)

	Enqueue(ctx context.Context, tx *gorm.DB, shopID string, numbers []string, at time.Time) error
	// EnqueueOpen asks for every order of a shop that is not finished.
	EnqueueOpen(ctx context.Context, tx *gorm.DB, shopID string, at time.Time) error
	Jobs(ctx context.Context, mode string, now, lease time.Time, limit int) ([]MarketplaceJob, error)
	// JobDone keeps a job that was asked for again meanwhile.
	JobDone(ctx context.Context, j MarketplaceJob) error
	JobFailed(ctx context.Context, j MarketplaceJob, reason string, retry time.Time) error

	// LockOrder makes everyone wait who works on the same order.
	LockOrder(ctx context.Context, tx *gorm.DB, shopID, number string) error
	// OrderByNumber is nil for an order not seen before.
	OrderByNumber(ctx context.Context, tx *gorm.DB, shopID, number string) (*entity.MarketplaceOrder, error)
	Order(ctx context.Context, tx *gorm.DB, id string) (*entity.MarketplaceOrder, error)
	Orders(ctx context.Context, f entity.MarketplaceOrderFilter) (*entity.MarketplaceOrderList, error)
	// Held are orders that may move now: on hold, in a connected shop.
	Held(ctx context.Context, mode, listingID string, limit int) ([]string, error)
	// Reserved are the orders of a shop that hold stock.
	Reserved(ctx context.Context, shopID string) ([]string, error)
	CreateOrder(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error
	UpdateOrder(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error
	ReplaceLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error
	// UpdateLines saves the variant, cost and returned pieces.
	UpdateLines(ctx context.Context, tx *gorm.DB, o *entity.MarketplaceOrder) error
	AddEvent(ctx context.Context, tx *gorm.DB, orderID, event, note string, adminID *string) error

	Allocations(ctx context.Context, tx *gorm.DB, orderID string) ([]MarketplaceAllocation, error)
	SaveAllocations(ctx context.Context, tx *gorm.DB, list []MarketplaceAllocation) error
	DeleteAllocations(ctx context.Context, tx *gorm.DB, orderID string) error
	CreateReturn(ctx context.Context, tx *gorm.DB, r *entity.MarketplaceReturn) error
}
