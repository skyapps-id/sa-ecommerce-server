package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Delete category
// @Description Categories with sub-categories cannot be deleted.
// @Tags Admin Categories
// @Produce json
// @Param id path string true "Category ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/categories/{id} [delete]
func (h *CategoryHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "category deleted")
}
