package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Get category (admin)
// @Tags Admin Categories
// @Produce json
// @Param id path string true "Category ID"
// @Success 200 {object} response.SuccessResponse{data=model.CategoryResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/categories/{id} [get]
func (h *CategoryHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCategoryResponse(out))
}
