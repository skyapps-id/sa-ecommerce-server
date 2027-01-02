package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

// Selling on a marketplace (RFC 0031). The marketplace runs the order; here it
// takes stock, earns money and reaches the books.

const (
	PlatformShopee = "shopee"

	RefMarketplaceOrder      = "marketplace_order"
	RefMarketplaceSettlement = "marketplace_settlement"
	RefMarketplaceReturn     = "marketplace_return"
)

// Sides of the platform. The simulator is built in, for development only.
const (
	MarketSimulator  = "simulator"
	MarketSandbox    = "sandbox"
	MarketProduction = "production"
)

// MarketplaceApp is the store's app at the platform; no key is in it.
type MarketplaceApp struct {
	Mode      string
	PartnerID string
	// Hints are the last characters of the keys that are set.
	KeyHint     string
	PushKeyHint string
	Configured  bool
	// Unreadable: the keys were saved with another SETTINGS_SECRET.
	Unreadable bool
	// CanStore is false until SETTINGS_SECRET is set.
	CanStore bool
	// Simulator: it may be chosen on this server.
	Simulator bool
	// RedirectURL and PushURL are what to register at the platform.
	RedirectURL string
	PushURL     string
}

// MarketplaceAppInput: a nil key is kept.
type MarketplaceAppInput struct {
	Mode       string
	PartnerID  string
	PartnerKey *string
	PushKey    *string
}

type MarketplaceShopStatus string

const (
	MarketConnected MarketplaceShopStatus = "connected"
	// MarketExpired: the platform refused the tokens, so the owner must connect again.
	MarketExpired      MarketplaceShopStatus = "expired"
	MarketDisconnected MarketplaceShopStatus = "disconnected"
)

type MarketplaceShop struct {
	ID              string
	Platform        string
	Mode            string
	ExternalID      string
	Name            string
	Status          MarketplaceShopStatus
	AccessToken     string
	RefreshToken    string
	AccessExpiresAt *time.Time
	WarehouseID     string
	Warehouse       string `gorm:"->"`
	BranchID        string
	CashAccountID   string
	CashAccount     string          `gorm:"->"`
	Balance         decimal.Decimal `gorm:"->"`
	// BankAccountID is where withdrawals arrive.
	BankAccountID *string
	BankAccount   string `gorm:"->"`
	PushStock     bool
	StockBuffer   int
	ConnectedAt   time.Time
	// OrdersSyncedAt: every change up to then has been seen.
	OrdersSyncedAt   *time.Time
	OrdersCheckedAt  *time.Time
	ProductsSyncedAt *time.Time
	// ProductsWanted: the list of products is to be read again.
	ProductsWanted bool
	// WalletBalance is the seller's balance there, as of WalletBalanceAt.
	WalletBalance   *decimal.Decimal
	WalletBalanceAt *time.Time
	WalletSyncedAt  *time.Time
	WalletCheckedAt *time.Time
	WalletError     string
	LastError       string
	LastErrorAt     *time.Time
	// Listings and Unmapped count what is for sale there.
	Listings int `gorm:"->"`
	Unmapped int `gorm:"->"`
	// Failing orders could not be read for a while; FailingError is why.
	Failing      int    `gorm:"->"`
	FailingError string `gorm:"->"`
}

// StockAllocation is stock held for a document in one cell.
type StockAllocation struct {
	VariantID   string
	WarehouseID string
	BatchID     *string
	QtyBase     decimal.Decimal
}

type MarketplaceShopInput struct {
	WarehouseID   string
	CashAccountID string
	// BankAccountID is empty while withdrawals are booked by hand.
	BankAccountID string
	PushStock     bool
	StockBuffer   int
}

type MarketplaceListing struct {
	ID        string
	ShopID    string
	Shop      string
	ItemID    string
	ModelID   string
	Name      string
	Variation string
	SKU       string
	ImageURL  string
	Status    string
	Price     decimal.Decimal
	VariantID *string
	// Product and VariantSKU are of the variant it is.
	ProductID  string
	Product    string
	VariantSKU string
	// Available is what the shop's warehouse can sell, less its buffer.
	Available decimal.Decimal
	Stock     *int
	// StockError is why the marketplace refused the last stock sent.
	StockError string
	// Waiting orders cannot move until it is mapped.
	Waiting int
}

// MarketplaceImported is what became of a product taken from a shop.
type MarketplaceImported struct {
	ProductID string
	Product   string
	// Created is false when its SKUs were a product of the store already.
	Created bool
	// ImagesFailed could not be copied.
	ImagesFailed int
}

// MarketplaceCategory is one that takes products; Path has those above it.
type MarketplaceCategory struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// MarketplaceBrand with ID 0 is no brand.
type MarketplaceBrand struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Kinds of value typed by hand.
const (
	MarketAttrText   = "text"
	MarketAttrNumber = "number"
	MarketAttrDate   = "date"
	MarketAttrMonth  = "month"
)

// MarketplaceAttribute is something the marketplace asks about products of a category.
type MarketplaceAttribute struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
	// Multiple: up to Max values.
	Multiple bool `json:"multiple"`
	Max      int  `json:"max"`
	// Free: a value may be typed instead of chosen.
	Free   bool                        `json:"free"`
	Kind   string                      `json:"kind" enums:"text,number,date,month"`
	Units  []string                    `json:"units"`
	Values []MarketplaceAttributeValue `json:"values"`
}

type MarketplaceAttributeValue struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Children are asked once this value is chosen.
	Children []MarketplaceAttribute `json:"children"`
}

// MarketplaceAttributeChoice answers an attribute. A value typed by hand has ID 0.
type MarketplaceAttributeChoice struct {
	ID     string                   `json:"id"`
	Values []MarketplaceChosenValue `json:"values"`
}

type MarketplaceChosenValue struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Unit string `json:"unit"`
}

// MarketplaceChannel is a way of shipping the shop has switched on.
type MarketplaceChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// MaxGram is 0 without a limit.
	MaxGram int `json:"max_gram"`
}

// MarketplaceCategoryForm is what to fill in for a category.
type MarketplaceCategoryForm struct {
	Attributes []MarketplaceAttribute
	Channels   []MarketplaceChannel
}

// MarketplacePublishSettings are remembered per category of the store.
type MarketplacePublishSettings struct {
	Category      MarketplaceCategory          `json:"category"`
	Brand         MarketplaceBrand             `json:"brand"`
	Attributes    []MarketplaceAttributeChoice `json:"attributes"`
	ChannelIDs    []string                     `json:"channel_ids"`
	LengthCM      int                          `json:"length_cm"`
	WidthCM       int                          `json:"width_cm"`
	HeightCM      int                          `json:"height_cm"`
	MarkupPercent int                          `json:"markup_percent"`
}

type MarketplacePublishInput struct {
	ProductID string
	MarketplacePublishSettings
	// Active shows it to buyers at once.
	Active bool
}

// Why a product cannot go to the marketplace as it is.
const (
	MarketProblemListed   = "listed"
	MarketProblemImage    = "no_image"
	MarketProblemOptions  = "too_many_options"
	MarketProblemVariants = "too_many_variants"
	MarketProblemNone     = "no_variant"
)

// MarketplaceDraft is how the form to publish a product starts.
type MarketplaceDraft struct {
	Problems []string
	// Settings are those of the last product of its category; nil for the first.
	Settings    *MarketplacePublishSettings
	Suggestions []MarketplaceCategory
}

type MarketplacePublished struct {
	ItemID string
	Active bool
	// URL is its page there; empty outside the real Shopee.
	URL string
}

type MarketplaceListingFilter struct {
	ShopID string
	// Mapped is nil for both.
	Mapped *bool
	Search string
	Page   int
	Limit  int
}

type MarketplaceListingList struct {
	Items    []MarketplaceListing
	HasMore  bool
	Unmapped int
}

type MarketplaceStatus string

const (
	MarketUnpaid    MarketplaceStatus = "unpaid"
	MarketToShip    MarketplaceStatus = "to_ship"
	MarketPacked    MarketplaceStatus = "packed"
	MarketShipped   MarketplaceStatus = "shipped"
	MarketDelivered MarketplaceStatus = "delivered"
	MarketCompleted MarketplaceStatus = "completed"
	MarketCancelled MarketplaceStatus = "cancelled"
)

// MarketplaceStatuses in the order an order goes through them.
var MarketplaceStatuses = []MarketplaceStatus{MarketUnpaid, MarketToShip, MarketPacked, MarketShipped, MarketDelivered,
	MarketCompleted, MarketCancelled}

func (s MarketplaceStatus) Valid() bool {
	for _, x := range MarketplaceStatuses {
		if x == s {
			return true
		}
	}
	return false
}

// Left is true once the goods are with the courier or beyond.
func (s MarketplaceStatus) Left() bool {
	return s == MarketShipped || s == MarketDelivered || s == MarketCompleted
}

// Why an order does not move stock yet.
const (
	HoldUnmapped = "unmapped"
	HoldStock    = "stock"
	// HoldExternal: the marketplace ships it from its own warehouse.
	HoldExternal = "external"
)

// What an order has done to the stock.
const (
	StockNone     = "none"
	StockReserved = "reserved"
	StockIssued   = "issued"
)

type MarketplaceOrder struct {
	ID              string
	ShopID          string
	Shop            string `gorm:"->"`
	Number          string
	BranchID        string
	Branch          string `gorm:"->"`
	WarehouseID     string
	Warehouse       string `gorm:"->"`
	CashAccountID   string
	CashAccount     string `gorm:"->"`
	Status          MarketplaceStatus
	CancelRequested bool
	ReturnRequested bool
	Hold            string
	HoldNote        string
	StockState      string
	Buyer           string
	Recipient       string
	City            string
	IsCod           bool
	Carrier         string
	TrackingNo      string
	CancelReason    string
	GoodsAmount     decimal.Decimal
	DiscountAmount  decimal.Decimal
	TotalAmount     decimal.Decimal
	CogsAmount      decimal.Decimal
	PayoutAmount    *decimal.Decimal
	FeeAmount       decimal.Decimal
	TaxAmount       decimal.Decimal
	VoucherAmount   decimal.Decimal
	RefundAmount    decimal.Decimal
	// Parts of FeeAmount that are a cost of their own.
	AffiliateAmount decimal.Decimal
	ShippingAmount  decimal.Decimal
	AdsAmount       decimal.Decimal
	// FeeDetails is the platform's own split, for reading only.
	FeeDetails        map[string]decimal.Decimal `gorm:"serializer:json"`
	GoodsOpen         bool
	OrderedAt         time.Time
	PaidAt            *time.Time
	CompletedAt       *time.Time
	CancelledAt       *time.Time
	BookedAt          *time.Time
	SettledAt         *time.Time
	ExternalUpdatedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
	Lines             []MarketplaceOrderLine  `gorm:"-"`
	Returns           []MarketplaceReturn     `gorm:"-"`
	Events            []MarketplaceOrderEvent `gorm:"-"`
}

// Settle splits what the marketplace owed into what it paid and what it kept.
// Whatever it does not explain is its fee, so the order always closes.
func (o *MarketplaceOrder) Settle(payout, tax, voucher, refund decimal.Decimal) {
	refund = decimal.Min(refund.Abs(), o.TotalAmount)
	voucher = decimal.Min(voucher.Abs(), o.TotalAmount.Sub(refund))
	tax = tax.Abs()
	o.PayoutAmount, o.TaxAmount, o.VoucherAmount, o.RefundAmount = &payout, tax, voucher, refund
	o.FeeAmount = o.TotalAmount.Sub(payout).Sub(tax).Sub(voucher).Sub(refund)
}

type MarketplaceOrderLine struct {
	ID          string
	OrderID     string
	LineNumber  int
	ListingID   string
	VariantID   *string
	ProductID   string `gorm:"->"`
	Product     string `gorm:"->"`
	VariantSKU  string `gorm:"->;column:variant_sku"`
	ImageURL    string `gorm:"->;column:image_url"`
	Name        string
	Variation   string
	SKU         string
	Qty         int
	UnitPrice   decimal.Decimal
	LineAmount  decimal.Decimal
	CogsAmount  decimal.Decimal
	ReturnedQty int
}

// MarketplaceReturn is what became of goods whose money went back.
type MarketplaceReturn struct {
	ID               string
	ClientID         string
	OrderID          string
	BranchID         string
	BusinessDate     time.Time
	CogsAmount       decimal.Decimal
	WrittenOffAmount decimal.Decimal
	Note             string
	CreatedBy        *string
	CreatedName      string `gorm:"->"`
	CreatedAt        time.Time
	Lines            []MarketplaceReturnLine `gorm:"-"`
}

type MarketplaceReturnLine struct {
	ID       string
	ReturnID string
	LineID   string
	Qty      int
	// Restock: fit to sell, so it is back in stock; otherwise it is lost.
	Restock    bool
	CogsAmount decimal.Decimal
}

type MarketplaceReturnInput struct {
	// ClientID makes a repeated request give one return.
	ClientID string
	Note     string
	Lines    []MarketplaceReturnLine
	// Done: nothing else is coming back.
	Done bool
}

type MarketplaceOrderEvent struct {
	At    time.Time
	Event string
	Note  string
	// Admin is who did it; empty for the marketplace.
	Admin string
}

type MarketplaceOrderFilter struct {
	ShopID   string
	Statuses []MarketplaceStatus
	// Attention keeps what staff must act on: a hold, or goods to take back.
	Attention bool
	Search    string
	From, To  *time.Time
	Page      int
	Limit     int
}

type MarketplaceOrderList struct {
	Items     []MarketplaceOrder
	HasMore   bool
	Attention int
}

// --- Wallet -------------------------------------------------------------------------

// What moved the seller's balance at the platform.
const (
	// WalletOrder pays out an order, or charges it: its settlement has it.
	WalletOrder      = "order"
	WalletAds        = "ads"
	WalletAffiliate  = "affiliate"
	WalletAdjustment = "adjustment"
	WalletWithdrawal = "withdrawal"
	// WalletWithdrawalCancelled gives a withdrawal back.
	WalletWithdrawalCancelled = "withdrawal_cancelled"
	// WalletOther is for staff to say.
	WalletOther = "other"
)

// WalletKinds are the kinds the dashboard filters by.
var WalletKinds = []string{WalletOrder, WalletAds, WalletAffiliate, WalletAdjustment, WalletWithdrawal, WalletWithdrawalCancelled, WalletOther}

const (
	// WalletOpen waits for staff.
	WalletOpen   = "open"
	WalletBooked = "booked"
	// WalletMatched needs no booking of its own.
	WalletMatched = "matched"
	WalletIgnored = "ignored"
)

var WalletStates = []string{WalletOpen, WalletBooked, WalletMatched, WalletIgnored}

type MarketplaceWalletEntry struct {
	ID           string
	ShopID       string
	Shop         string `gorm:"->"`
	ExternalID   string
	Type         string
	Kind         string
	Amount       decimal.Decimal
	OccurredAt   time.Time
	OrderNumber  string
	WithdrawalID string
	Note         string
	State        string
	// Problem is the error code that kept it from being booked by itself.
	Problem           string
	CashTransactionID *string
	// CashNumber and BookedAs are of the cash transaction: its number and category or other account.
	CashNumber string `gorm:"->"`
	CashType   string `gorm:"->"`
	BookedAs   string `gorm:"->"`
	// OrderID is the order here, when there is one.
	OrderID string `gorm:"->"`
}

type MarketplaceWalletFilter struct {
	ShopID string
	State  string
	Kind   string
	Page   int
	Limit  int
}

// MarketplaceWalletAccount compares a cash account with the balances it keeps.
type MarketplaceWalletAccount struct {
	CashAccountID string
	CashAccount   string
	Balance       decimal.Decimal
	// Theirs is the balance at the platform, nil until every shop's was read.
	Theirs *decimal.Decimal
	ReadAt *time.Time
	Shops  []string
	Error  string
}

type MarketplaceWallet struct {
	Accounts []MarketplaceWalletAccount
	Items    []MarketplaceWalletEntry
	HasMore  bool
	// Open counts what waits for staff, whatever the filter.
	Open int
}

// MarketplaceWalletBooking says what an entry was.
type MarketplaceWalletBooking struct {
	// Type is expense or transfer for money that left, other_income or transfer for money that came.
	Type              CashTxType
	ExpenseCategoryID string
	// CashAccountID is the other side of a transfer.
	CashAccountID string
}

// MarketplaceSample is a product of the store the simulator lists.
type MarketplaceSample struct {
	VariantID string
	ProductID string
	Name      string
	Variation string
	SKU       string
	Price     int64
	ImageURL  string
}
