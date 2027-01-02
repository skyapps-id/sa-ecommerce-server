package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// MarketplaceConnect is what a shop connected now starts with.
type MarketplaceConnect struct {
	WarehouseID string
	// CashAccountID holds the money until it is withdrawn; empty uses the
	// account called Saldo Shopee, made when there is none.
	CashAccountID string
}

// MarketplaceCallback is how the platform sends the owner back.
type MarketplaceCallback struct {
	State, Code, ShopID, MainAccountID string
}

// MarketplaceUsecase is RFC 0031: shops on a marketplace. actor is the
// signed-in admin.
type MarketplaceUsecase interface {
	App(ctx context.Context) (*entity.MarketplaceApp, error)
	// SaveApp changes the keys. Another side of the platform, or another app,
	// disconnects the shops of the one before.
	SaveApp(ctx context.Context, in entity.MarketplaceAppInput) (*entity.MarketplaceApp, error)

	Shops(ctx context.Context) ([]entity.MarketplaceShop, error)
	// Connect gives the page where the shop's owner says yes.
	Connect(ctx context.Context, actor string, in MarketplaceConnect) (url string, err error)
	// Connected finishes it.
	Connected(ctx context.Context, c MarketplaceCallback) error
	SaveShop(ctx context.Context, id string, in entity.MarketplaceShopInput) (*entity.MarketplaceShop, error)
	// Disconnect forgets the tokens and lets go of reserved stock.
	Disconnect(ctx context.Context, id string) (*entity.MarketplaceShop, error)
	// SyncShop asks for its products and orders again; Work does it.
	SyncShop(ctx context.Context, id string) (*entity.MarketplaceShop, error)

	Listings(ctx context.Context, f entity.MarketplaceListingFilter) (*entity.MarketplaceListingList, error)
	// MapListing says which variant a listing is, nil for none of ours;
	// automatic goes by the SKU again.
	MapListing(ctx context.Context, id string, variantID *string, automatic bool) (*entity.MarketplaceListing, error)
	// Import makes a listing's product, with all its variations, one of the
	// store: a draft without stock. One whose SKUs are here already is mapped.
	Import(ctx context.Context, actor, listingID, categoryID string) (*entity.MarketplaceImported, error)
	// Draft is how the form to publish a product in a shop starts; Categories,
	// CategoryForm and Brands fill it.
	Draft(ctx context.Context, shopID, productID string) (*entity.MarketplaceDraft, error)
	Categories(ctx context.Context, shopID, search string) ([]entity.MarketplaceCategory, error)
	CategoryForm(ctx context.Context, shopID, categoryID string) (*entity.MarketplaceCategoryForm, error)
	Brands(ctx context.Context, shopID, categoryID, search string) ([]entity.MarketplaceBrand, error)
	// Publish puts a product of the store in a shop, with the shop's stock.
	Publish(ctx context.Context, shopID string, in entity.MarketplacePublishInput) (*entity.MarketplacePublished, error)
	// FillLinks links products to where a shop lists them.
	FillLinks(ctx context.Context, shopID string) (int, error)

	Orders(ctx context.Context, f entity.MarketplaceOrderFilter) (*entity.MarketplaceOrderList, error)
	Order(ctx context.Context, id string) (*entity.MarketplaceOrder, error)
	// RefreshOrder reads it from the marketplace now.
	RefreshOrder(ctx context.Context, id string) (*entity.MarketplaceOrder, error)
	ReturnGoods(ctx context.Context, actor, id string, in entity.MarketplaceReturnInput) (*entity.MarketplaceOrder, error)

	// Wallet is what moved the sellers' balances, and how the books compare.
	Wallet(ctx context.Context, f entity.MarketplaceWalletFilter) (*entity.MarketplaceWallet, error)
	// BookWallet writes the cash transaction of an entry that waits or was ignored.
	BookWallet(ctx context.Context, actor, id string, in entity.MarketplaceWalletBooking) (*entity.MarketplaceWalletEntry, error)
	// IgnoreWallet leaves an entry out of the books.
	IgnoreWallet(ctx context.Context, id string) (*entity.MarketplaceWalletEntry, error)

	// Push takes a message of the platform; false when it is not from there.
	Push(ctx context.Context, signature string, body []byte) (bool, error)
	// Work does what is due; several servers may call it at once.
	Work(ctx context.Context)
}
