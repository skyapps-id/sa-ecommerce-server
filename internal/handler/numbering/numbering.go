// Package numbering serves the document number settings (RFC 0010 §10).
package numbering

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type NumberingHandler struct {
	uc     usecase.NumberingUsecase
	orders usecase.OrderNumberUsecase
}

func NewNumberingHandler(uc usecase.NumberingUsecase, orders usecase.OrderNumberUsecase) *NumberingHandler {
	return &NumberingHandler{uc: uc, orders: orders}
}

// @Summary Document number formats
// @Description Every document type with its format and the number the next document would get today.
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.NumberConfigResponse}
// @Router /v1/admin/settings/numbering [get]
func (h *NumberingHandler) List(c echo.Context) error {
	list, err := h.uc.List(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToNumberConfigResponses(list))
}

// @Summary Change a document number format
// @Description Documents keep the number they have and the counter carries on. A change that would give out a used number is refused with START_NUMBER_USED; details.last_used is the number to start above.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param doc_type path string true "Document type, e.g. PURCHASE"
// @Param body body model.NumberConfigRequest true "Format"
// @Success 200 {object} response.SuccessResponse{data=model.NumberConfigResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "START_NUMBER_USED"
// @Router /v1/admin/settings/numbering/{doc_type} [put]
func (h *NumberingHandler) Update(c echo.Context) error {
	var req model.NumberConfigRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	v, err := h.uc.Update(c.Request().Context(), req.Entity(c.Param("doc_type")))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToNumberConfigResponse(v))
}

// @Summary Order number format
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.OrderNumberFormat}
// @Router /v1/admin/settings/order-number [get]
func (h *NumberingHandler) OrderFormat(c echo.Context) error {
	f, err := h.orders.OrderFormat(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.OrderNumberFormat(*f))
}

// @Summary Change the order number format
// @Description Orders keep the number they have. The number always has a random part, in capitals, and is at most 30 characters.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.OrderNumberFormat true "Format"
// @Success 200 {object} response.SuccessResponse{data=model.OrderNumberFormat}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/settings/order-number [put]
func (h *NumberingHandler) SaveOrderFormat(c echo.Context) error {
	var req model.OrderNumberFormat
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	f, err := h.orders.SaveOrderFormat(c.Request().Context(), entity.OrderNumberFormat(req))
	if err != nil {
		return err
	}
	return response.OK(c, model.OrderNumberFormat(*f))
}
