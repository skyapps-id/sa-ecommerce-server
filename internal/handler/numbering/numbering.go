// Package numbering serves the document number settings (RFC 0010 §10).
package numbering

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type NumberingHandler struct {
	uc usecase.NumberingUsecase
}

func NewNumberingHandler(uc usecase.NumberingUsecase) *NumberingHandler {
	return &NumberingHandler{uc: uc}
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
