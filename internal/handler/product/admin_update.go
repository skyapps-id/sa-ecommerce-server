package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Update product
// @Description Variants with an id are updated, new ones created, missing ones deleted.
// @Description Stock is not changed here: use stock adjustments.
// @Tags Admin Products
// @Accept json
// @Produce json
// @Param id path string true "Product ID"
// @Param body body model.ProductRequest true "Product"
// @Success 200 {object} response.SuccessResponse{data=model.ProductResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/products/{id} [put]
func (h *ProductHandler) Update(c echo.Context) error {
	var req model.ProductRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	p, err := req.ToEntity(c.Param("id"))
	if err != nil {
		return err
	}
	out, err := h.uc.Update(c.Request().Context(), middleware.AdminFrom(c).Subject.ID, p)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToProductResponse(out))
}
