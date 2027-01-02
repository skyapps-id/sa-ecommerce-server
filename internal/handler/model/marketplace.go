package model

import (
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
)

// --- Connection --------------------------------------------------------------------

type MarketplaceAppResponse struct {
	Mode      string `json:"mode" enums:"simulator,sandbox,production"`
	PartnerID string `json:"partner_id" example:"2001887"`
	// Hints end like the key that is set; empty when there is none.
	KeyHint     string `json:"key_hint" example:"••••9f2c"`
	PushKeyHint string `json:"push_key_hint"`
	// Configured: a shop can be connected.
	Configured bool `json:"configured"`
	// Unreadable: saved with another SETTINGS_SECRET; fill the keys in again.
	Unreadable bool `json:"unreadable"`
	CanStore   bool `json:"can_store"`
	// Simulator: that mode may be chosen (development only).
	Simulator bool `json:"simulator"`
	// RedirectURL and PushURL are to be registered in the Shopee console.
	RedirectURL string `json:"redirect_url"`
	PushURL     string `json:"push_url"`
}

func ToMarketplaceAppResponse(a *entity.MarketplaceApp) MarketplaceAppResponse {
	return MarketplaceAppResponse{Mode: a.Mode, PartnerID: a.PartnerID, KeyHint: a.KeyHint, PushKeyHint: a.PushKeyHint,
		Configured: a.Configured, Unreadable: a.Unreadable, CanStore: a.CanStore, Simulator: a.Simulator,
		RedirectURL: a.RedirectURL, PushURL: a.PushURL}
}

type MarketplaceAppRequest struct {
	Mode      string `json:"mode" validate:"required,oneof=simulator sandbox production" enums:"simulator,sandbox,production"`
	PartnerID string `json:"partner_id"`
	// Keys left out stay as they are.
	PartnerKey *string `json:"partner_key"`
	PushKey    *string `json:"push_key"`
}

type MarketplaceConnectRequest struct {
	WarehouseID string `json:"warehouse_id" validate:"required"`
	// CashAccountID holds the money until it is withdrawn; empty uses, or makes, Saldo Shopee.
	CashAccountID string `json:"cash_account_id"`
}

type MarketplaceConnectResponse struct {
	// URL is the Shopee page where the shop's owner says yes.
	URL string `json:"url"`
}

type MarketplaceShopResponse struct {
	ID            string `json:"id"`
	Mode          string `json:"mode" enums:"simulator,sandbox,production"`
	ExternalID    string `json:"external_id" example:"700001"`
	Name          string `json:"name"`
	Status        string `json:"status" enums:"connected,expired,disconnected"`
	WarehouseID   string `json:"warehouse_id"`
	Warehouse     string `json:"warehouse"`
	CashAccountID string `json:"cash_account_id"`
	CashAccount   string `json:"cash_account"`
	// BankAccountID is where withdrawals arrive; null while they are booked by hand.
	BankAccountID *string `json:"bank_account_id"`
	BankAccount   string  `json:"bank_account"`
	// PushStock: stock changes here are sent to the marketplace.
	PushStock   bool      `json:"push_stock"`
	StockBuffer int       `json:"stock_buffer"`
	ConnectedAt time.Time `json:"connected_at"`
	// SyncedAt is how far its orders, ProductsSyncedAt its products were read.
	SyncedAt         *time.Time `json:"synced_at"`
	ProductsSyncedAt *time.Time `json:"products_synced_at"`
	// Syncing: asked for, and not done yet.
	Syncing     bool       `json:"syncing"`
	LastError   string     `json:"last_error"`
	LastErrorAt *time.Time `json:"last_error_at"`
	// WalletError is why the balance at the marketplace could not be read.
	WalletError string `json:"wallet_error"`
	Listings    int    `json:"listings"`
	Unmapped    int    `json:"unmapped"`
	// Failing orders could not be read several times; FailingError is why.
	Failing      int    `json:"failing"`
	FailingError string `json:"failing_error"`
}

func ToMarketplaceShopResponse(s *entity.MarketplaceShop) MarketplaceShopResponse {
	return MarketplaceShopResponse{ID: s.ID, Mode: s.Mode, ExternalID: s.ExternalID, Name: s.Name, Status: string(s.Status),
		WarehouseID: s.WarehouseID, Warehouse: s.Warehouse, CashAccountID: s.CashAccountID, CashAccount: s.CashAccount,
		BankAccountID: s.BankAccountID, BankAccount: s.BankAccount, WalletError: s.WalletError,
		PushStock: s.PushStock, StockBuffer: s.StockBuffer, ConnectedAt: s.ConnectedAt, SyncedAt: s.OrdersSyncedAt,
		ProductsSyncedAt: s.ProductsSyncedAt, Syncing: s.Status == entity.MarketConnected && s.LastError == "" && (s.ProductsWanted || s.OrdersCheckedAt == nil || s.WalletCheckedAt == nil),
		LastError: s.LastError, LastErrorAt: s.LastErrorAt, Listings: s.Listings, Unmapped: s.Unmapped, Failing: s.Failing, FailingError: s.FailingError}
}

func ToMarketplaceShopsResponse(list []entity.MarketplaceShop) []MarketplaceShopResponse {
	out := make([]MarketplaceShopResponse, len(list))
	for i := range list {
		out[i] = ToMarketplaceShopResponse(&list[i])
	}
	return out
}

type MarketplaceShopRequest struct {
	WarehouseID   string `json:"warehouse_id" validate:"required"`
	CashAccountID string `json:"cash_account_id" validate:"required"`
	// BankAccountID books withdrawals as transfers to it; empty leaves them to staff.
	BankAccountID string `json:"bank_account_id"`
	PushStock     bool   `json:"push_stock"`
	StockBuffer   int    `json:"stock_buffer"`
}

// --- Products ----------------------------------------------------------------------

type MarketplaceListingResponse struct {
	ID        string `json:"id"`
	ShopID    string `json:"shop_id"`
	Shop      string `json:"shop"`
	ItemID    string `json:"item_id"`
	Name      string `json:"name"`
	Variation string `json:"variation"`
	SKU       string `json:"sku"`
	ImageURL  string `json:"image_url"`
	Status    string `json:"status" enums:"active,inactive,deleted"`
	Price     string `json:"price" example:"75000"`
	// VariantID is null while it is no product of the store.
	VariantID  *string `json:"variant_id"`
	ProductID  string  `json:"product_id"`
	Product    string  `json:"product"`
	VariantSKU string  `json:"variant_sku"`
	// Available is what the shop may sell of it, Stock what the marketplace shows.
	Available  string `json:"available"`
	Stock      *int   `json:"stock"`
	StockError string `json:"stock_error"`
	// Waiting orders move once it is mapped.
	Waiting int `json:"waiting"`
}

func ToMarketplaceListingResponse(l *entity.MarketplaceListing) MarketplaceListingResponse {
	return MarketplaceListingResponse{ID: l.ID, ShopID: l.ShopID, Shop: l.Shop, ItemID: l.ItemID, Name: l.Name, Variation: l.Variation,
		SKU: l.SKU, ImageURL: l.ImageURL, Status: l.Status, Price: money.String(l.Price), VariantID: l.VariantID, ProductID: l.ProductID,
		Product: l.Product, VariantSKU: l.VariantSKU, Available: l.Available.String(), Stock: l.Stock, StockError: l.StockError, Waiting: l.Waiting}
}

type MarketplaceListingsResponse struct {
	Items   []MarketplaceListingResponse `json:"items"`
	Page    int                          `json:"page"`
	Limit   int                          `json:"limit"`
	HasMore bool                         `json:"has_more"`
	// Unmapped counts those still to map, whatever the filter.
	Unmapped int `json:"unmapped"`
}

func ToMarketplaceListingsResponse(l *entity.MarketplaceListingList, page, limit int) MarketplaceListingsResponse {
	out := MarketplaceListingsResponse{Items: make([]MarketplaceListingResponse, len(l.Items)), Page: page, Limit: limit, HasMore: l.HasMore, Unmapped: l.Unmapped}
	for i := range l.Items {
		out.Items[i] = ToMarketplaceListingResponse(&l.Items[i])
	}
	return out
}

type MarketplaceMapRequest struct {
	// VariantID null says that it is no product of the store.
	VariantID *string `json:"variant_id"`
	// Automatic goes by the SKU again.
	Automatic bool `json:"automatic"`
}

type MarketplaceImportRequest struct {
	CategoryID string `json:"category_id" validate:"required"`
}

type MarketplaceImportResponse struct {
	ProductID string `json:"product_id"`
	Product   string `json:"product"`
	// Created is false when it was a product of the store already.
	Created bool `json:"created"`
	// ImagesFailed could not be copied.
	ImagesFailed int `json:"images_failed"`
}

type MarketplaceDraftResponse struct {
	// Problems to solve first; the rest is empty then.
	Problems []string `json:"problems" enums:"listed,no_image,too_many_options,too_many_variants,no_variant"`
	// Settings of the last product of its category, null for the first.
	Settings    *entity.MarketplacePublishSettings `json:"settings"`
	Suggestions []entity.MarketplaceCategory       `json:"suggestions"`
}

type MarketplaceCategoryFormResponse struct {
	Attributes []entity.MarketplaceAttribute `json:"attributes"`
	Channels   []entity.MarketplaceChannel   `json:"channels"`
}

type MarketplacePublishRequest struct {
	ProductID string `json:"product_id" validate:"required"`
	// CategoryID is at the marketplace.
	CategoryID string `json:"category_id" validate:"required"`
	// Brand 0 is none.
	Brand entity.MarketplaceBrand `json:"brand"`
	// Attributes typed by hand have a value with id 0; a date is in seconds since 1970.
	Attributes []entity.MarketplaceAttributeChoice `json:"attributes"`
	ChannelIDs []string                            `json:"channel_ids"`
	// The size of the parcel: all three, or 0.
	LengthCM int `json:"length_cm"`
	WidthCM  int `json:"width_cm"`
	HeightCM int `json:"height_cm"`
	// MarkupPercent goes on top of the price here, rounded up to Rp100.
	MarkupPercent int `json:"markup_percent"`
	// Active shows it to buyers at once.
	Active bool `json:"active"`
}

func (r *MarketplacePublishRequest) ToEntity() entity.MarketplacePublishInput {
	return entity.MarketplacePublishInput{ProductID: r.ProductID, Active: r.Active, MarketplacePublishSettings: entity.MarketplacePublishSettings{
		Category: entity.MarketplaceCategory{ID: r.CategoryID}, Brand: r.Brand, Attributes: r.Attributes, ChannelIDs: r.ChannelIDs,
		LengthCM: r.LengthCM, WidthCM: r.WidthCM, HeightCM: r.HeightCM, MarkupPercent: r.MarkupPercent}}
}

type MarketplacePublishResponse struct {
	ItemID string `json:"item_id"`
	// Active is false while buyers do not see it.
	Active bool `json:"active"`
	// URL is its page; empty outside the real Shopee.
	URL string `json:"url"`
}

type MarketplaceLinksResponse struct {
	// Filled products got a link.
	Filled int `json:"filled"`
}

// --- Orders ------------------------------------------------------------------------

type MarketplaceOrderLineResponse struct {
	ID string `json:"id"`
	// VariantID is null while its listing is not mapped.
	VariantID   *string `json:"variant_id"`
	ListingID   string  `json:"listing_id"`
	ProductID   string  `json:"product_id"`
	Product     string  `json:"product"`
	Name        string  `json:"name"`
	Variation   string  `json:"variation"`
	SKU         string  `json:"sku"`
	ImageURL    string  `json:"image_url"`
	Qty         int     `json:"qty"`
	UnitPrice   string  `json:"unit_price"`
	LineAmount  string  `json:"line_amount"`
	ReturnedQty int     `json:"returned_qty"`
}

type MarketplaceOrderSummaryResponse struct {
	ID     string `json:"id"`
	ShopID string `json:"shop_id"`
	Shop   string `json:"shop"`
	Number string `json:"number" example:"260102ABCD1234"`
	Status string `json:"status" enums:"unpaid,to_ship,packed,shipped,delivered,completed,cancelled"`
	// The buyer asks to cancel, or to send it back.
	CancelRequested bool `json:"cancel_requested"`
	ReturnRequested bool `json:"return_requested"`
	// Hold is why it does not move stock: a product not mapped, too little stock, or sent from Shopee's own warehouse.
	Hold     string `json:"hold" enums:",unmapped,stock,external"`
	HoldNote string `json:"hold_note"`
	// GoodsOpen: the money went back, and staff must say where the goods are.
	GoodsOpen bool      `json:"goods_open"`
	Buyer     string    `json:"buyer"`
	IsCOD     bool      `json:"is_cod"`
	Total     string    `json:"total"`
	OrderedAt time.Time `json:"ordered_at"`
	// Payout is null until it is settled.
	Payout *string                        `json:"payout"`
	Lines  []MarketplaceOrderLineResponse `json:"lines"`
}

func toMarketplaceOrderSummary(o *entity.MarketplaceOrder) MarketplaceOrderSummaryResponse {
	out := MarketplaceOrderSummaryResponse{ID: o.ID, ShopID: o.ShopID, Shop: o.Shop, Number: o.Number, Status: string(o.Status),
		CancelRequested: o.CancelRequested, ReturnRequested: o.ReturnRequested, Hold: o.Hold, HoldNote: o.HoldNote, GoodsOpen: o.GoodsOpen,
		Buyer: o.Buyer, IsCOD: o.IsCod, Total: money.String(o.TotalAmount), OrderedAt: o.OrderedAt, Payout: money.StringPtr(o.PayoutAmount),
		Lines: make([]MarketplaceOrderLineResponse, len(o.Lines))}
	for i, l := range o.Lines {
		out.Lines[i] = MarketplaceOrderLineResponse{ID: l.ID, VariantID: l.VariantID, ListingID: l.ListingID, ProductID: l.ProductID, Product: l.Product,
			Name: l.Name, Variation: l.Variation, SKU: l.SKU, ImageURL: l.ImageURL, Qty: l.Qty, UnitPrice: money.String(l.UnitPrice),
			LineAmount: money.String(l.LineAmount), ReturnedQty: l.ReturnedQty}
	}
	return out
}

type MarketplaceOrdersResponse struct {
	Items   []MarketplaceOrderSummaryResponse `json:"items"`
	Page    int                               `json:"page"`
	Limit   int                               `json:"limit"`
	HasMore bool                              `json:"has_more"`
	// Attention counts the orders staff must act on, whatever the filter.
	Attention int `json:"attention"`
}

func ToMarketplaceOrdersResponse(l *entity.MarketplaceOrderList, page, limit int) MarketplaceOrdersResponse {
	out := MarketplaceOrdersResponse{Items: make([]MarketplaceOrderSummaryResponse, len(l.Items)), Page: page, Limit: limit, HasMore: l.HasMore, Attention: l.Attention}
	for i := range l.Items {
		out.Items[i] = toMarketplaceOrderSummary(&l.Items[i])
	}
	return out
}

type MarketplaceOrderEventResponse struct {
	At    time.Time `json:"at"`
	Event string    `json:"event" enums:"received,status,cancel_requested,return_requested,reserved,issued,released,hold,settled,goods_returned,goods_closed"`
	Note  string    `json:"note"`
	// Admin is empty for what Shopee or the server did.
	Admin string `json:"admin"`
}

type MarketplaceReturnLineResponse struct {
	LineID  string `json:"line_id"`
	Qty     int    `json:"qty"`
	Restock bool   `json:"restock"`
}

type MarketplaceReturnResponse struct {
	ID          string                          `json:"id"`
	Note        string                          `json:"note"`
	CreatedName string                          `json:"created_name"`
	CreatedAt   time.Time                       `json:"created_at"`
	Lines       []MarketplaceReturnLineResponse `json:"lines"`
}

type MarketplaceOrderResponse struct {
	MarketplaceOrderSummaryResponse
	Branch       string     `json:"branch"`
	Warehouse    string     `json:"warehouse"`
	CashAccount  string     `json:"cash_account"`
	StockState   string     `json:"stock_state" enums:"none,reserved,issued"`
	Recipient    string     `json:"recipient"`
	City         string     `json:"city"`
	Carrier      string     `json:"carrier"`
	TrackingNo   string     `json:"tracking_no"`
	CancelReason string     `json:"cancel_reason"`
	PaidAt       *time.Time `json:"paid_at"`
	CompletedAt  *time.Time `json:"completed_at"`
	CancelledAt  *time.Time `json:"cancelled_at"`
	BookedAt     *time.Time `json:"booked_at"`
	SettledAt    *time.Time `json:"settled_at"`
	// Goods less Discount is the total; the total less Fee, Tax, Voucher and Refund is the payout.
	Goods    string `json:"goods"`
	Discount string `json:"discount"`
	Fee      string `json:"fee"`
	Tax      string `json:"tax"`
	Voucher  string `json:"voucher"`
	Refund   string `json:"refund"`
	// FeeDetails is Shopee's own split of the fee: commission, service, transaction, processing, campaign, protection, affiliate, ads, shipping, return_shipping.
	FeeDetails map[string]string               `json:"fee_details"`
	Returns    []MarketplaceReturnResponse     `json:"returns"`
	Events     []MarketplaceOrderEventResponse `json:"events"`
}

func ToMarketplaceOrderResponse(o *entity.MarketplaceOrder) MarketplaceOrderResponse {
	out := MarketplaceOrderResponse{MarketplaceOrderSummaryResponse: toMarketplaceOrderSummary(o), Branch: o.Branch, Warehouse: o.Warehouse,
		CashAccount: o.CashAccount, StockState: o.StockState, Recipient: o.Recipient, City: o.City, Carrier: o.Carrier, TrackingNo: o.TrackingNo,
		CancelReason: o.CancelReason, PaidAt: o.PaidAt, CompletedAt: o.CompletedAt, CancelledAt: o.CancelledAt, BookedAt: o.BookedAt, SettledAt: o.SettledAt,
		Goods: money.String(o.GoodsAmount), Discount: money.String(o.DiscountAmount), Fee: money.String(o.FeeAmount), Tax: money.String(o.TaxAmount),
		Voucher: money.String(o.VoucherAmount), Refund: money.String(o.RefundAmount), FeeDetails: amounts(o.FeeDetails),
		Returns: make([]MarketplaceReturnResponse, len(o.Returns)), Events: make([]MarketplaceOrderEventResponse, len(o.Events))}
	for i, r := range o.Returns {
		x := MarketplaceReturnResponse{ID: r.ID, Note: r.Note, CreatedName: r.CreatedName, CreatedAt: r.CreatedAt, Lines: make([]MarketplaceReturnLineResponse, len(r.Lines))}
		for j, l := range r.Lines {
			x.Lines[j] = MarketplaceReturnLineResponse{LineID: l.LineID, Qty: l.Qty, Restock: l.Restock}
		}
		out.Returns[i] = x
	}
	for i, e := range o.Events {
		out.Events[i] = MarketplaceOrderEventResponse{At: e.At, Event: e.Event, Note: e.Note, Admin: e.Admin}
	}
	return out
}

func amounts(in map[string]decimal.Decimal) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = money.String(v)
	}
	return out
}

type MarketplaceReturnLineRequest struct {
	LineID string `json:"line_id" validate:"required"`
	Qty    int    `json:"qty" validate:"required,min=1"`
	// Restock: fit to sell. Otherwise it is written off.
	Restock bool `json:"restock"`
}

type MarketplaceReturnRequest struct {
	// ClientID makes a repeated request give one return.
	ClientID string                         `json:"client_id" validate:"required,max=100"`
	Note     string                         `json:"note"`
	Lines    []MarketplaceReturnLineRequest `json:"lines" validate:"max=200,dive"`
	// Done: nothing else is coming back. Without lines: nothing came back at all.
	Done bool `json:"done"`
}

func (r MarketplaceReturnRequest) ToEntity() entity.MarketplaceReturnInput {
	out := entity.MarketplaceReturnInput{ClientID: r.ClientID, Note: r.Note, Done: r.Done, Lines: make([]entity.MarketplaceReturnLine, len(r.Lines))}
	for i, l := range r.Lines {
		out.Lines[i] = entity.MarketplaceReturnLine{LineID: l.LineID, Qty: l.Qty, Restock: l.Restock}
	}
	return out
}

// --- Balance -----------------------------------------------------------------------

type MarketplaceWalletEntryResponse struct {
	ID     string `json:"id"`
	ShopID string `json:"shop_id"`
	Shop   string `json:"shop"`
	// Type is the marketplace's own name for it.
	Type string `json:"type" example:"PAID_ADS_CHARGE"`
	Kind string `json:"kind" enums:"order,ads,affiliate,adjustment,withdrawal,withdrawal_cancelled,other"`
	// Amount is below 0 for money that left.
	Amount      string    `json:"amount" example:"-50000"`
	OccurredAt  time.Time `json:"occurred_at"`
	OrderNumber string    `json:"order_number"`
	// OrderID is empty for an order that is not here.
	OrderID string `json:"order_id"`
	Note    string `json:"note"`
	// State: open waits for staff; matched needs no booking of its own.
	State string `json:"state" enums:"open,booked,matched,ignored"`
	// Problem is the error code that kept it from being booked by itself.
	Problem string `json:"problem"`
	// Voided: it waits because its cash transaction was voided.
	Voided bool `json:"voided"`
	// The cash transaction it is booked as; BookedAs is its category or other account.
	CashTransactionID *string `json:"cash_transaction_id"`
	CashNumber        string  `json:"cash_number"`
	CashType          string  `json:"cash_type"`
	BookedAs          string  `json:"booked_as"`
}

func ToMarketplaceWalletEntryResponse(e *entity.MarketplaceWalletEntry) MarketplaceWalletEntryResponse {
	out := MarketplaceWalletEntryResponse{ID: e.ID, ShopID: e.ShopID, Shop: e.Shop, Type: e.Type, Kind: e.Kind, Amount: money.String(e.Amount),
		OccurredAt: e.OccurredAt, OrderNumber: e.OrderNumber, OrderID: e.OrderID, Note: e.Note, State: e.State, Problem: e.Problem}
	out.Voided = e.State == entity.WalletOpen && e.CashTransactionID != nil
	// A voided one says nothing any more.
	if e.State == entity.WalletBooked {
		out.CashTransactionID, out.CashNumber, out.CashType, out.BookedAs = e.CashTransactionID, e.CashNumber, e.CashType, e.BookedAs
	}
	return out
}

type MarketplaceWalletAccountResponse struct {
	CashAccountID string   `json:"cash_account_id"`
	CashAccount   string   `json:"cash_account"`
	Shops         []string `json:"shops"`
	// Balance is in the books, Theirs at the marketplace: null until it was read.
	Balance string     `json:"balance"`
	Theirs  *string    `json:"theirs"`
	ReadAt  *time.Time `json:"read_at"`
	Error   string     `json:"error"`
}

type MarketplaceWalletResponse struct {
	Accounts []MarketplaceWalletAccountResponse `json:"accounts"`
	Items    []MarketplaceWalletEntryResponse   `json:"items"`
	Page     int                                `json:"page"`
	Limit    int                                `json:"limit"`
	HasMore  bool                               `json:"has_more"`
	// Open counts what waits for staff, whatever the filter.
	Open int `json:"open"`
}

func ToMarketplaceWalletResponse(w *entity.MarketplaceWallet, page, limit int) MarketplaceWalletResponse {
	out := MarketplaceWalletResponse{Accounts: make([]MarketplaceWalletAccountResponse, len(w.Accounts)),
		Items: make([]MarketplaceWalletEntryResponse, len(w.Items)), Page: page, Limit: limit, HasMore: w.HasMore, Open: w.Open}
	for i, a := range w.Accounts {
		out.Accounts[i] = MarketplaceWalletAccountResponse{CashAccountID: a.CashAccountID, CashAccount: a.CashAccount, Shops: a.Shops,
			Balance: money.String(a.Balance), Theirs: money.StringPtr(a.Theirs), ReadAt: a.ReadAt, Error: a.Error}
	}
	for i := range w.Items {
		out.Items[i] = ToMarketplaceWalletEntryResponse(&w.Items[i])
	}
	return out
}

type MarketplaceWalletBookRequest struct {
	// Type is expense or transfer for money that left, other_income or transfer for money that came.
	Type string `json:"type" validate:"required,oneof=expense other_income transfer" enums:"expense,other_income,transfer"`
	// ExpenseCategoryID is for an expense.
	ExpenseCategoryID string `json:"expense_category_id"`
	// CashAccountID is the other side of a transfer.
	CashAccountID string `json:"cash_account_id"`
}
