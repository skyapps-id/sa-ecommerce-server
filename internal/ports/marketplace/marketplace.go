// Package marketplace is what the store needs from a marketplace (RFC 0031).
package marketplace

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// ErrNotFound: the platform does not know the order.
var ErrNotFound = errors.New("marketplace: not found")

// Error is the platform's own no.
type Error struct {
	Code    string
	Message string
	// Revoked: the shop's authorization is gone; only its owner can give it again.
	Revoked bool
	// Limited: asked too often, try later.
	Limited bool
	// Stale: the token no longer works, a new one may.
	Stale bool
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

type Token struct {
	Access          string
	Refresh         string
	AccessExpiresAt time.Time
}

// Access is a shop with a token that works.
type Access struct {
	ShopID string
	Token  string
}

type Shop struct {
	ID   string
	Name string
}

// Callback is what the platform sent the owner back with.
type Callback struct {
	Code          string
	ShopID        string
	MainAccountID string
}

type Order struct {
	Number string
	Status entity.MarketplaceStatus
	// Requests of the buyer leave the status as it was; a new order then has Status as a guess.
	CancelRequested bool
	ReturnRequested bool
	// External: shipped from the platform's own warehouse.
	External     bool
	Buyer        string
	Recipient    string
	City         string
	COD          bool
	Carrier      string
	TrackingNo   string
	CancelReason string
	OrderedAt    time.Time
	PaidAt       *time.Time
	UpdatedAt    *time.Time
	Lines        []OrderLine
}

type OrderLine struct {
	ItemID    string
	ModelID   string
	SKU       string
	Name      string
	Variation string
	Qty       int
	// UnitPrice is before, Discounted after the seller's own discount.
	UnitPrice  decimal.Decimal
	Discounted decimal.Decimal
}

// Income is what the seller gets for an order.
type Income struct {
	Payout  decimal.Decimal
	Tax     decimal.Decimal
	Voucher decimal.Decimal
	Refund  decimal.Decimal
	// Parts of what the platform keeps that are a cost of their own.
	Affiliate decimal.Decimal
	Shipping  decimal.Decimal
	Ads       decimal.Decimal
	Details   map[string]decimal.Decimal
}

// WalletEntry is one change of the seller's balance.
type WalletEntry struct {
	ID   string
	Type string
	// Kind is one of entity.WalletKinds.
	Kind string
	// Amount is below 0 for money that left.
	Amount       decimal.Decimal
	At           time.Time
	OrderNumber  string
	WithdrawalID string
	Note         string
}

// Wallet is what moved the balance in a time, and the last balance in it.
type Wallet struct {
	Entries   []WalletEntry
	Balance   *decimal.Decimal
	BalanceAt time.Time
}

type Listing struct {
	ItemID    string
	ModelID   string
	SKU       string
	Name      string
	Variation string
	ImageURL  string
	Status    string
	Price     decimal.Decimal
	Stock     *int
}

// Item is a product there, whole. Without variations it has one model, "0".
type Item struct {
	ID          string
	Name        string
	Description string
	Images      []string
	WeightGram  int
	Active      bool
	// Tiers are the names of its variations, as Options of a model go.
	Tiers  []string
	Models []ItemModel
}

type ItemModel struct {
	ID      string
	SKU     string
	Options []string
	// Price is before any discount there, Current after it.
	Price      decimal.Decimal
	Current    decimal.Decimal
	Stock      *int
	WeightGram int
}

type Category struct {
	ID       string
	ParentID string
	Name     string
	// Leaf: products go in it.
	Leaf bool
}

type Tier struct {
	Name    string
	Options []string
}

type NewModel struct {
	// Tier is which option of each tier it is.
	Tier       []int
	SKU        string
	Price      int64
	Stock      int
	WeightGram int
}

// NewItem is a product to put there. Without tiers it has one model.
type NewItem struct {
	Name        string
	Description string
	CategoryID  string
	Brand       entity.MarketplaceBrand
	Attributes  []entity.MarketplaceAttributeChoice
	ChannelIDs  []string
	ImageIDs    []string
	WeightGram  int
	// Size of the parcel in cm; 0 leaves it out.
	LengthCM int
	WidthCM  int
	HeightCM int
	// Active shows it to buyers at once.
	Active bool
	Tiers  []Tier
	Models []NewModel
}

type Added struct {
	ItemID string
	// ModelIDs are in the order of NewItem.Models.
	ModelIDs []string
	Active   bool
}

type StockLevel struct {
	ModelID string
	Stock   int
}

// Push is a message the platform sent.
type Push struct {
	// ShopIDs it is about.
	ShopIDs []string
	// Number is the order to read again.
	Number string
	// Revoked: the owner took the authorization back.
	Revoked bool
}

type Client interface {
	// AuthorizeURL is where the owner says yes; state comes back with them.
	AuthorizeURL(redirect, state string) string
	Exchange(ctx context.Context, c Callback) (*Token, []Shop, error)
	// Refresh gives a new pair; the old refresh token no longer works.
	Refresh(ctx context.Context, shopID, refresh string) (*Token, error)

	// Changed are the numbers of orders changed in [from, to].
	Changed(ctx context.Context, a Access, from, to time.Time) ([]string, error)
	Order(ctx context.Context, a Access, number string) (*Order, error)
	// Income is nil while it is not known yet.
	Income(ctx context.Context, a Access, number string) (*Income, error)
	// Wallet is what moved the seller's balance in [from, to].
	Wallet(ctx context.Context, a Access, from, to time.Time) (*Wallet, error)
	Listings(ctx context.Context, a Access) ([]Listing, error)
	// Item is ErrNotFound when it is gone.
	Item(ctx context.Context, a Access, itemID string) (*Item, error)

	// What a new product needs to know. SuggestCategories goes by its name.
	Categories(ctx context.Context, a Access) ([]Category, error)
	SuggestCategories(ctx context.Context, a Access, name string) ([]string, error)
	Attributes(ctx context.Context, a Access, categoryID string) ([]entity.MarketplaceAttribute, error)
	Brands(ctx context.Context, a Access, categoryID string) ([]entity.MarketplaceBrand, error)
	Channels(ctx context.Context, a Access) ([]entity.MarketplaceChannel, error)
	// UploadImage takes a JPEG or PNG and gives its id there.
	UploadImage(ctx context.Context, data []byte, contentType string) (string, error)
	// AddItem adds a product whole, or nothing when the platform says no.
	AddItem(ctx context.Context, a Access, in NewItem) (*Added, error)

	// SetStock sets levels of one item and says why some were refused, by model.
	SetStock(ctx context.Context, a Access, itemID string, levels []StockLevel) (refused map[string]string, err error)

	// ReadPush checks the signature over the body as it came; nil is a message
	// of no interest.
	ReadPush(signature, url string, body []byte) (*Push, error)
}

// ErrSignature: the push is not from the platform.
var ErrSignature = errors.New("marketplace: wrong signature")

// Keys are the store's app at the platform.
type Keys struct {
	Mode       string
	PartnerID  string
	PartnerKey string
	PushKey    string
}

// Connector makes a client of the keys; an error is about the keys.
type Connector func(k Keys) (Client, error)
