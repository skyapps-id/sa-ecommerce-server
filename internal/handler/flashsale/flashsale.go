// Package flashsale serves flash sale sessions (RFC 0009).
package flashsale

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type FlashSaleHandler struct {
	uc usecase.FlashSaleUsecase
}

func NewFlashSaleHandler(uc usecase.FlashSaleUsecase) *FlashSaleHandler {
	return &FlashSaleHandler{uc: uc}
}

// @Summary Current flash sale
// @Description The running session, else the next one starting within 24 hours; flash_sale is null when neither. Sold amounts are percentages only.
// @Tags Flash Sales
// @Produce json
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicFlashSaleEnvelope}
// @Router /v1/flash-sales/current [get]
func (h *FlashSaleHandler) Current(c echo.Context) error {
	s, err := h.uc.Current(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicFlashSaleEnvelope(s, locale.Parse(c.QueryParam("locale"))))
}

// @Summary List flash sales (admin)
// @Description Recent sessions, latest start first, with items and status.
// @Tags Admin Flash Sales
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.FlashSaleListResponse}
// @Router /v1/admin/flash-sales [get]
func (h *FlashSaleHandler) List(c echo.Context) error {
	out, err := h.uc.List(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToFlashSaleListResponse(out))
}

// @Summary Get flash sale (admin)
// @Tags Admin Flash Sales
// @Produce json
// @Param id path string true "Flash sale ID"
// @Success 200 {object} response.SuccessResponse{data=model.FlashSaleResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/flash-sales/{id} [get]
func (h *FlashSaleHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToFlashSaleResponse(out))
}

// @Summary Create flash sale
// @Description Saves the session with its items. Active sessions may not overlap (FLASH_SALE_OVERLAP).
// @Tags Admin Flash Sales
// @Accept json
// @Produce json
// @Param body body model.FlashSaleRequest true "Flash sale"
// @Success 201 {object} response.SuccessResponse{data=model.FlashSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/flash-sales [post]
func (h *FlashSaleHandler) Create(c echo.Context) error {
	var req model.FlashSaleRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Input()
	if err != nil {
		return err
	}
	out, err := h.uc.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToFlashSaleResponse(out))
}

// @Summary Update flash sale
// @Description Once started, the start, item prices and sold items are fixed and quota cannot drop below sold (FLASH_SALE_LOCKED); an ended session cannot change.
// @Tags Admin Flash Sales
// @Accept json
// @Produce json
// @Param id path string true "Flash sale ID"
// @Param body body model.FlashSaleRequest true "Flash sale"
// @Success 200 {object} response.SuccessResponse{data=model.FlashSaleResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/flash-sales/{id} [put]
func (h *FlashSaleHandler) Update(c echo.Context) error {
	var req model.FlashSaleRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.Input()
	if err != nil {
		return err
	}
	out, err := h.uc.Update(c.Request().Context(), c.Param("id"), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToFlashSaleResponse(out))
}

// @Summary Delete flash sale
// @Description Only a session without orders (FLASH_SALE_IN_USE); switch it off instead.
// @Tags Admin Flash Sales
// @Produce json
// @Param id path string true "Flash sale ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/flash-sales/{id} [delete]
func (h *FlashSaleHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "flash sale deleted")
}

// @Summary Search variants (admin)
// @Description Variants of products that are not archived, by product name or SKU, at most 20: for the flash sale form.
// @Tags Admin Flash Sales
// @Produce json
// @Param q query string false "Product name or SKU"
// @Success 200 {object} response.SuccessResponse{data=model.FlashVariantListResponse}
// @Router /v1/admin/variants [get]
func (h *FlashSaleHandler) SearchVariants(c echo.Context) error {
	out, err := h.uc.SearchVariants(c.Request().Context(), c.QueryParam("q"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToFlashVariantListResponse(out))
}
