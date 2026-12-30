// Package promotion serves promotions and vouchers (RFC 0018).
package promotion

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type PromotionHandler struct {
	uc usecase.PromotionUsecase
}

func NewPromotionHandler(uc usecase.PromotionUsecase) *PromotionHandler {
	return &PromotionHandler{uc: uc}
}

func customerID(c echo.Context) string {
	if a := middleware.CustomerFrom(c); a != nil {
		return a.Subject.ID
	}
	return ""
}

func private(c echo.Context) {
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
}

// @Summary Running promotions
// @Description Automatic promotions and the vouchers the store shows, for whoever asks: signed in, those that are not for this customer are left out. With product_id only those the product counts for.
// @Tags Promotions
// @Produce json
// @Security BearerAuth
// @Param product_id query string false "Product ID"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicPromotionListResponse}
// @Router /v1/promotions [get]
func (h *PromotionHandler) Public(c echo.Context) error {
	id := customerID(c)
	out, err := h.uc.Public(c.Request().Context(), id, c.QueryParam("product_id"))
	if err != nil {
		return err
	}
	if id != "" {
		private(c)
	}
	return response.OK(c, model.ToPublicPromotionListResponse(out, id == "", locale.Parse(c.QueryParam("locale"))))
}

// @Summary My vouchers
// @Description Automatic promotions (without a code) and vouchers the customer can use: given to them, shown by the store, or saved by code.
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicPromotionListResponse}
// @Router /v1/account/vouchers [get]
func (h *PromotionHandler) Mine(c echo.Context) error {
	out, err := h.uc.Mine(c.Request().Context(), customerID(c))
	if err != nil {
		return err
	}
	private(c)
	return response.OK(c, model.ToPublicPromotionListResponse(out, false, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Save a voucher
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body model.SaveVoucherRequest true "Voucher code"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse "VOUCHER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "VOUCHER_NOT_USABLE (details: reason)"
// @Router /v1/account/vouchers [post]
func (h *PromotionHandler) Save(c echo.Context) error {
	var req model.SaveVoucherRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SaveCode(c.Request().Context(), customerID(c), req.Code); err != nil {
		return err
	}
	return response.OKMessage(c, "voucher saved")
}

// @Summary List promotions (admin)
// @Description Newest first, without targets.
// @Tags Admin Promotions
// @Produce json
// @Param q query string false "Name or the start of a code"
// @Param state query string false "Comma separated: live, scheduled, draft, paused, ended"
// @Param kind query string false "Comma separated: auto, voucher"
// @Param page query int false "Page"
// @Param limit query int false "Page size"
// @Success 200 {object} response.SuccessResponse{data=model.AdminPromotionListResponse}
// @Router /v1/admin/promotions [get]
func (h *PromotionHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, more, err := h.uc.List(c.Request().Context(), entity.PromotionFilter{Query: c.QueryParam("q"),
		States: request.CSV[entity.PromotionState](c, "state"), Kinds: request.CSV[entity.PromotionKind](c, "kind"),
		Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminPromotionListResponse(out, page, limit, more))
}

// @Summary Get promotion (admin)
// @Tags Admin Promotions
// @Produce json
// @Param id path string true "Promotion ID"
// @Success 200 {object} response.SuccessResponse{data=model.AdminPromotionResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/promotions/{id} [get]
func (h *PromotionHandler) Get(c echo.Context) error {
	return reply(c)(h.uc.Get(c.Request().Context(), c.Param("id")))
}

func reply(c echo.Context) func(*entity.Promotion, error) error {
	return func(p *entity.Promotion, err error) error {
		if err != nil {
			return err
		}
		return response.OK(c, model.ToAdminPromotionResponse(p))
	}
}

// @Summary Create promotion
// @Description A draft unless activate is set. A voucher needs a code before it can start.
// @Tags Admin Promotions
// @Accept json
// @Produce json
// @Param body body model.PromotionRequest true "Promotion"
// @Success 201 {object} response.SuccessResponse{data=model.AdminPromotionResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "VOUCHER_CODE_TAKEN"
// @Router /v1/admin/promotions [post]
func (h *PromotionHandler) Create(c echo.Context) error {
	in, err := bind(c)
	if err != nil {
		return err
	}
	p, err := h.uc.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToAdminPromotionResponse(p))
}

func bind(c echo.Context) (usecase.PromotionInput, error) {
	var req model.PromotionRequest
	if err := request.Bind(c, &req); err != nil {
		return usecase.PromotionInput{}, err
	}
	return req.Input()
}

// @Summary Update promotion
// @Description A live promotion must be paused first (PROMOTION_INVALID_STATUS), and an ended one cannot change. Changes count for orders placed from now on. The kind is fixed once orders used it.
// @Tags Admin Promotions
// @Accept json
// @Produce json
// @Param id path string true "Promotion ID"
// @Param body body model.PromotionRequest true "Promotion"
// @Success 200 {object} response.SuccessResponse{data=model.AdminPromotionResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "PROMOTION_IN_USE or PROMOTION_INVALID_STATUS"
// @Router /v1/admin/promotions/{id} [put]
func (h *PromotionHandler) Update(c echo.Context) error {
	in, err := bind(c)
	if err != nil {
		return err
	}
	return reply(c)(h.uc.Update(c.Request().Context(), c.Param("id"), in))
}

// @Summary Start, pause or end a promotion
// @Tags Admin Promotions
// @Accept json
// @Produce json
// @Param id path string true "Promotion ID"
// @Param body body model.PromotionStatusRequest true "Action"
// @Success 200 {object} response.SuccessResponse{data=model.AdminPromotionResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "PROMOTION_INVALID_STATUS"
// @Router /v1/admin/promotions/{id}/status [post]
func (h *PromotionHandler) SetStatus(c echo.Context) error {
	var req model.PromotionStatusRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	return reply(c)(h.uc.SetStatus(c.Request().Context(), c.Param("id"), usecase.PromotionAction(req.Action)))
}

// @Summary Delete promotion
// @Description Only one no order used (PROMOTION_IN_USE); end it instead.
// @Tags Admin Promotions
// @Produce json
// @Param id path string true "Promotion ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/promotions/{id} [delete]
func (h *PromotionHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "promotion deleted")
}

// @Summary Orders that used a promotion
// @Tags Admin Promotions
// @Produce json
// @Param id path string true "Promotion ID"
// @Param page query int false "Page"
// @Param limit query int false "Page size"
// @Success 200 {object} response.SuccessResponse{data=model.PromotionOrderListResponse}
// @Router /v1/admin/promotions/{id}/orders [get]
func (h *PromotionHandler) Orders(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, more, err := h.uc.Orders(c.Request().Context(), c.Param("id"), page, limit)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPromotionOrderListResponse(out, page, limit, more))
}

// @Summary List voucher codes
// @Tags Admin Promotions
// @Produce json
// @Param id path string true "Promotion ID"
// @Param q query string false "Start of a code"
// @Param page query int false "Page"
// @Param limit query int false "Page size"
// @Success 200 {object} response.SuccessResponse{data=model.VoucherListResponse}
// @Router /v1/admin/promotions/{id}/vouchers [get]
func (h *PromotionHandler) Vouchers(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, more, err := h.uc.Vouchers(c.Request().Context(), c.Param("id"), c.QueryParam("q"), page, limit)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToVoucherListResponse(out, page, limit, more))
}

// @Summary Add voucher codes
// @Description One code, or count random ones.
// @Tags Admin Promotions
// @Accept json
// @Produce json
// @Param id path string true "Promotion ID"
// @Param body body model.AddVouchersRequest true "Codes"
// @Success 201 {object} response.SuccessResponse{data=model.AddVouchersResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "VOUCHER_CODE_TAKEN or PROMOTION_INVALID_STATUS"
// @Router /v1/admin/promotions/{id}/vouchers [post]
func (h *PromotionHandler) AddVouchers(c echo.Context) error {
	var req model.AddVouchersRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	n, err := h.uc.AddVouchers(c.Request().Context(), c.Param("id"),
		usecase.VoucherCodesInput{Code: req.Code, Count: req.Count, Prefix: req.Prefix, UsageLimit: req.UsageLimit})
	if err != nil {
		return err
	}
	return response.Created(c, model.AddVouchersResponse{Added: n})
}

// @Summary Update a voucher code
// @Tags Admin Promotions
// @Accept json
// @Produce json
// @Param id path string true "Promotion ID"
// @Param voucher_id path string true "Voucher ID"
// @Param body body model.UpdateVoucherRequest true "Limit and whether it works"
// @Success 200 {object} response.SuccessResponse{data=model.VoucherResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/promotions/{id}/vouchers/{voucher_id} [put]
func (h *PromotionHandler) UpdateVoucher(c echo.Context) error {
	var req model.UpdateVoucherRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	v, err := h.uc.UpdateVoucher(c.Request().Context(), c.Param("id"), c.Param("voucher_id"), req.UsageLimit, req.IsActive)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToVoucherResponse(v))
}

// @Summary Delete a voucher code
// @Description Only one no order used (VOUCHER_IN_USE); switch it off instead.
// @Tags Admin Promotions
// @Produce json
// @Param id path string true "Promotion ID"
// @Param voucher_id path string true "Voucher ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/promotions/{id}/vouchers/{voucher_id} [delete]
func (h *PromotionHandler) DeleteVoucher(c echo.Context) error {
	if err := h.uc.DeleteVoucher(c.Request().Context(), c.Param("id"), c.Param("voucher_id")); err != nil {
		return err
	}
	return response.OKMessage(c, "voucher deleted")
}
