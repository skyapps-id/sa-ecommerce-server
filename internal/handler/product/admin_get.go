package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Get product (admin)
// @Tags Admin Products
// @Produce json
// @Param id path string true "Product ID"
// @Success 200 {object} response.SuccessResponse{data=model.ProductResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/products/{id} [get]
func (h *ProductHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToProductResponse(out))
}
