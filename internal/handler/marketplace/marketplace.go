// Package marketplace serves RFC 0031: the store's shops on a marketplace.
package marketplace

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxPush caps a message's body; real ones are a few kilobytes.
const maxPush = 256 << 10

type MarketplaceHandler struct {
	uc usecase.MarketplaceUsecase
	// adminURL is where the owner lands after saying yes.
	adminURL string
}

func NewMarketplaceHandler(uc usecase.MarketplaceUsecase, adminURL string) *MarketplaceHandler {
	return &MarketplaceHandler{uc: uc, adminURL: strings.TrimRight(adminURL, "/")}
}

// --- From the platform -------------------------------------------------------------

// Callback is where Shopee sends the shop's owner back to.
// @Summary Shopee authorization callback
// @Description Opened by the browser after the owner says yes at Shopee; goes on to the dashboard.
// @Tags Webhooks
// @Param state query string true "From the authorization link"
// @Param code query string true "One-time code"
// @Param shop_id query string false "Shop"
// @Param main_account_id query string false "Main account, for several shops at once"
// @Success 303
// @Router /v1/marketplace/shopee/callback [get]
func (h *MarketplaceHandler) Callback(c echo.Context) error {
	err := h.uc.Connected(c.Request().Context(), usecase.MarketplaceCallback{State: c.QueryParam("state"), Code: c.QueryParam("code"),
		ShopID: c.QueryParam("shop_id"), MainAccountID: c.QueryParam("main_account_id")})
	q := url.Values{"connected": {"1"}}
	if err != nil {
		code := apperror.InternalError
		var ae *apperror.AppError
		if errors.As(err, &ae) {
			code = ae.BizCode
		}
		q = url.Values{"failed": {code}}
		if ae != nil && ae.Details["reason"] != "" {
			q.Set("reason", ae.Details["reason"])
		}
	}
	// The address still has the code.
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	return c.Redirect(http.StatusSeeOther, h.adminURL+"/settings/shopee?"+q.Encode())
}

// @Summary Shopee push
// @Description Messages of Shopee's push mechanism, signed with the push partner key. Only says which order changed; the order itself is then read from Shopee.
// @Tags Webhooks
// @Accept json
// @Success 200 "empty body"
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/webhooks/shopee [post]
func (h *MarketplaceHandler) Push(c echo.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxPush+1))
	if err != nil || len(body) > maxPush {
		return apperror.New(apperror.InvalidRequest, "body too large or unreadable")
	}
	ok, err := h.uc.Push(c.Request().Context(), c.Request().Header.Get(echo.HeaderAuthorization), body)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.New(apperror.Unauthorized, "wrong signature")
	}
	// Shopee wants an empty answer.
	return c.NoContent(http.StatusOK)
}

// --- Connection --------------------------------------------------------------------

// @Summary Shopee app
// @Description The store's app at the Shopee Open Platform. Keys are never sent back.
// @Tags Admin Marketplace
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceAppResponse}
// @Router /v1/admin/marketplace/app [get]
func (h *MarketplaceHandler) App(c echo.Context) error {
	out, err := h.uc.App(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceAppResponse(out))
}

// @Summary Save the Shopee app
// @Description Another mode or partner disconnects the shops connected so far.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param body body model.MarketplaceAppRequest true "App"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceAppResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/app [put]
func (h *MarketplaceHandler) SaveApp(c echo.Context) error {
	var req model.MarketplaceAppRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveApp(c.Request().Context(), entity.MarketplaceAppInput{Mode: req.Mode, PartnerID: req.PartnerID,
		PartnerKey: req.PartnerKey, PushKey: req.PushKey})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceAppResponse(out))
}

// @Summary Start connecting a shop
// @Description Gives the Shopee page where the shop's owner says yes, good for 15 minutes. Shopee then sends the browser back to the dashboard.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param body body model.MarketplaceConnectRequest true "Where its goods come from and its money goes"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceConnectResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/connect [post]
func (h *MarketplaceHandler) Connect(c echo.Context) error {
	var req model.MarketplaceConnectRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Connect(c.Request().Context(), actor(c), usecase.MarketplaceConnect{WarehouseID: req.WarehouseID, CashAccountID: req.CashAccountID})
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplaceConnectResponse{URL: out})
}

// @Summary Marketplace shops
// @Tags Admin Marketplace
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.MarketplaceShopResponse}
// @Router /v1/admin/marketplace/shops [get]
func (h *MarketplaceHandler) Shops(c echo.Context) error {
	out, err := h.uc.Shops(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceShopsResponse(out))
}

func shopReply(c echo.Context, s *entity.MarketplaceShop, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceShopResponse(s))
}

// @Summary Change a marketplace shop
// @Description Orders already here keep their warehouse and account.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Shop ID"
// @Param body body model.MarketplaceShopRequest true "Shop"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceShopResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/shops/{id} [put]
func (h *MarketplaceHandler) SaveShop(c echo.Context) error {
	var req model.MarketplaceShopRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveShop(c.Request().Context(), c.Param("id"), entity.MarketplaceShopInput{WarehouseID: req.WarehouseID,
		CashAccountID: req.CashAccountID, BankAccountID: req.BankAccountID, PushStock: req.PushStock, StockBuffer: req.StockBuffer})
	return shopReply(c, out, err)
}

// @Summary Disconnect a marketplace shop
// @Description Forgets its tokens and lets go of the stock its orders hold. Its orders and products stay.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceShopResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/shops/{id}/disconnect [post]
func (h *MarketplaceHandler) Disconnect(c echo.Context) error {
	out, err := h.uc.Disconnect(c.Request().Context(), c.Param("id"))
	return shopReply(c, out, err)
}

// @Summary Read a shop's products and orders again
// @Description Done in the background within seconds; syncing is true until then.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceShopResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Router /v1/admin/marketplace/shops/{id}/sync [post]
func (h *MarketplaceHandler) Sync(c echo.Context) error {
	out, err := h.uc.SyncShop(c.Request().Context(), c.Param("id"))
	return shopReply(c, out, err)
}

// @Summary Link products to a shop
// @Description Products without a Shopee link get the one of their listing. Real shops only.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceLinksResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/shops/{id}/links [post]
func (h *MarketplaceHandler) FillLinks(c echo.Context) error {
	n, err := h.uc.FillLinks(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplaceLinksResponse{Filled: n})
}

// --- Products ----------------------------------------------------------------------

// @Summary Marketplace products
// @Description One row per variation, of shops not disconnected.
// @Tags Admin Marketplace
// @Produce json
// @Param shop_id query string false "One shop"
// @Param mapped query bool false "Only those that are, or are not, a product of the store"
// @Param search query string false "Name, variation, SKU or item number"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceListingsResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/listings [get]
func (h *MarketplaceHandler) Listings(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	f := entity.MarketplaceListingFilter{ShopID: c.QueryParam("shop_id"), Search: c.QueryParam("search"), Page: page, Limit: limit}
	if v := c.QueryParam("mapped"); v == "true" || v == "false" {
		yes := v == "true"
		f.Mapped = &yes
	}
	out, err := h.uc.Listings(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceListingsResponse(out, page, limit))
}

// @Summary Map a marketplace product
// @Description Orders that waited for it take their stock at once.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Listing ID"
// @Param body body model.MarketplaceMapRequest true "Variant"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceListingResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/listings/{id}/variant [put]
func (h *MarketplaceHandler) MapListing(c echo.Context) error {
	var req model.MarketplaceMapRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.MapListing(c.Request().Context(), c.Param("id"), req.VariantID, req.Automatic)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceListingResponse(out))
}

// @Summary Import a marketplace product
// @Description Makes the product of this listing, with all its variations, one of the store: a draft without stock, mapped to its listings. created is false when its SKUs were here already; then it is only mapped.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Listing ID, of any of its variations"
// @Param body body model.MarketplaceImportRequest true "Category of the store"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_PARTLY_MAPPED, MARKETPLACE_NOT_CONNECTED or VARIANT_SKU_TAKEN"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/listings/{id}/import [post]
func (h *MarketplaceHandler) Import(c echo.Context) error {
	var req model.MarketplaceImportRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Import(c.Request().Context(), actor(c), c.Param("id"), req.CategoryID)
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplaceImportResponse{ProductID: out.ProductID, Product: out.Product, Created: out.Created, ImagesFailed: out.ImagesFailed})
}

// @Summary Start publishing a product
// @Description What keeps it from the shop, how the last product of its category was published, and categories that fit its name.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Param product_id query string true "Product of the store"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceDraftResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/shops/{id}/draft [get]
func (h *MarketplaceHandler) Draft(c echo.Context) error {
	out, err := h.uc.Draft(c.Request().Context(), c.Param("id"), c.QueryParam("product_id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplaceDraftResponse{Problems: out.Problems, Settings: out.Settings, Suggestions: out.Suggestions})
}

// @Summary Categories of the marketplace
// @Description At most 50 that have every word.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Param search query string false "Words in its path"
// @Success 200 {object} response.SuccessResponse{data=[]entity.MarketplaceCategory}
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/shops/{id}/categories [get]
func (h *MarketplaceHandler) Categories(c echo.Context) error {
	out, err := h.uc.Categories(c.Request().Context(), c.Param("id"), c.QueryParam("search"))
	if err != nil {
		return err
	}
	return response.OK(c, out)
}

// @Summary What a category asks for
// @Description Its attributes, and the couriers the shop has switched on.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Param category_id path string true "Category at the marketplace"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceCategoryFormResponse}
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/shops/{id}/categories/{category_id} [get]
func (h *MarketplaceHandler) CategoryForm(c echo.Context) error {
	out, err := h.uc.CategoryForm(c.Request().Context(), c.Param("id"), c.Param("category_id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplaceCategoryFormResponse{Attributes: out.Attributes, Channels: out.Channels})
}

// @Summary Brands of a marketplace category
// @Description At most 50 that have every word.
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Shop ID"
// @Param category_id path string true "Category at the marketplace"
// @Param search query string false "Words in its name"
// @Success 200 {object} response.SuccessResponse{data=[]entity.MarketplaceBrand}
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/shops/{id}/categories/{category_id}/brands [get]
func (h *MarketplaceHandler) Brands(c echo.Context) error {
	out, err := h.uc.Brands(c.Request().Context(), c.Param("id"), c.Param("category_id"), c.QueryParam("search"))
	if err != nil {
		return err
	}
	return response.OK(c, out)
}

// @Summary Publish a product
// @Description Adds a product of the store to the shop, with its pictures, variations and the stock the shop may sell, and maps it. Takes up to some minutes. The choices are kept for the next product of its category.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Shop ID"
// @Param body body model.MarketplacePublishRequest true "Product"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplacePublishResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_LISTED or MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/shops/{id}/publish [post]
func (h *MarketplaceHandler) Publish(c echo.Context) error {
	var req model.MarketplacePublishRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Publish(c.Request().Context(), c.Param("id"), req.ToEntity())
	if err != nil {
		return err
	}
	return response.OK(c, model.MarketplacePublishResponse{ItemID: out.ItemID, Active: out.Active, URL: out.URL})
}

// --- Orders ------------------------------------------------------------------------

// @Summary Marketplace orders
// @Tags Admin Marketplace
// @Produce json
// @Param shop_id query string false "One shop"
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(unpaid,to_ship,packed,shipped,delivered,completed,cancelled) collectionFormat(csv)
// @Param attention query bool false "Only orders staff must act on"
// @Param from query string false "First day ordered, yyyy-mm-dd"
// @Param to query string false "Last day ordered, yyyy-mm-dd"
// @Param search query string false "Number, buyer, tracking number, product or SKU"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceOrdersResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/orders [get]
func (h *MarketplaceHandler) Orders(c echo.Context) error {
	var dec model.DecimalFields
	from, to := c.QueryParam("from"), c.QueryParam("to")
	page, limit := response.ParsePagination(c)
	f := entity.MarketplaceOrderFilter{ShopID: c.QueryParam("shop_id"), Statuses: request.CSV[entity.MarketplaceStatus](c, "status"),
		Attention: c.QueryParam("attention") == "true", From: dec.Date("from", &from), To: dec.Date("to", &to), Search: c.QueryParam("search"),
		Page: page, Limit: limit}
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.Orders(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceOrdersResponse(out, page, limit))
}

func orderReply(c echo.Context, o *entity.MarketplaceOrder, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceOrderResponse(o))
}

// @Summary Marketplace order
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceOrderResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/orders/{id} [get]
func (h *MarketplaceHandler) Order(c echo.Context) error {
	out, err := h.uc.Order(c.Request().Context(), c.Param("id"))
	return orderReply(c, out, err)
}

// @Summary Read a marketplace order again
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceOrderResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NOT_CONNECTED"
// @Failure 502 {object} response.ErrorResponse "MARKETPLACE_REFUSED or MARKETPLACE_UNREACHABLE"
// @Router /v1/admin/marketplace/orders/{id}/refresh [post]
func (h *MarketplaceHandler) Refresh(c echo.Context) error {
	out, err := h.uc.RefreshOrder(c.Request().Context(), c.Param("id"))
	return orderReply(c, out, err)
}

// @Summary Take back the goods of a marketplace order
// @Description For an order whose money went back to the buyer. Fit to sell, they are in stock again; otherwise they are written off.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Order ID"
// @Param body body model.MarketplaceReturnRequest true "Goods"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceOrderResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_NO_RETURN"
// @Router /v1/admin/marketplace/orders/{id}/returns [post]
func (h *MarketplaceHandler) Return(c echo.Context) error {
	var req model.MarketplaceReturnRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.ReturnGoods(c.Request().Context(), actor(c), c.Param("id"), req.ToEntity())
	return orderReply(c, out, err)
}

// --- Balance -----------------------------------------------------------------------

// @Summary Balance at the marketplace
// @Description What moved the sellers' balances: payouts of orders, ads, adjustments and withdrawals. What is clear books itself as a cash transaction; the rest waits for staff. Voiding that transaction opens the entry again.
// @Tags Admin Marketplace
// @Produce json
// @Param shop_id query string false "One shop"
// @Param state query string false "One state" Enums(open,booked,matched,ignored)
// @Param kind query string false "One kind" Enums(order,ads,affiliate,adjustment,withdrawal,withdrawal_cancelled,other)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceWalletResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/marketplace/wallet [get]
func (h *MarketplaceHandler) Wallet(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.Wallet(c.Request().Context(), entity.MarketplaceWalletFilter{ShopID: c.QueryParam("shop_id"), State: c.QueryParam("state"),
		Kind: c.QueryParam("kind"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceWalletResponse(out, page, limit))
}

func walletReply(c echo.Context, e *entity.MarketplaceWalletEntry, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToMarketplaceWalletEntryResponse(e))
}

// @Summary Book a change of the balance
// @Description For one that is open or ignored.
// @Tags Admin Marketplace
// @Accept json
// @Produce json
// @Param id path string true "Entry ID"
// @Param body body model.MarketplaceWalletBookRequest true "What it was"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceWalletEntryResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_ENTRY_BOOKED, or the period is closed"
// @Router /v1/admin/marketplace/wallet/{id}/book [post]
func (h *MarketplaceHandler) BookWallet(c echo.Context) error {
	var req model.MarketplaceWalletBookRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.BookWallet(c.Request().Context(), actor(c), c.Param("id"), entity.MarketplaceWalletBooking{Type: entity.CashTxType(req.Type),
		ExpenseCategoryID: req.ExpenseCategoryID, CashAccountID: req.CashAccountID})
	return walletReply(c, out, err)
}

// @Summary Leave a change of the balance out of the books
// @Tags Admin Marketplace
// @Produce json
// @Param id path string true "Entry ID"
// @Success 200 {object} response.SuccessResponse{data=model.MarketplaceWalletEntryResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "MARKETPLACE_ENTRY_BOOKED"
// @Router /v1/admin/marketplace/wallet/{id}/ignore [post]
func (h *MarketplaceHandler) IgnoreWallet(c echo.Context) error {
	out, err := h.uc.IgnoreWallet(c.Request().Context(), c.Param("id"))
	return walletReply(c, out, err)
}

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }
