package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Delete product
// @Description Products that were ordered cannot be deleted; archive them instead.
// @Tags Admin Products
// @Produce json
// @Param id path string true "Product ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/products/{id} [delete]
func (h *ProductHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "product deleted")
}
