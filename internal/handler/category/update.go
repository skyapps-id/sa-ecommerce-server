package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Update category
// @Tags Admin Categories
// @Accept json
// @Produce json
// @Param id path string true "Category ID"
// @Param body body model.CategoryRequest true "Category"
// @Success 200 {object} response.SuccessResponse{data=model.CategoryResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/categories/{id} [put]
func (h *CategoryHandler) Update(c echo.Context) error {
	in, err := bindCategory(c, c.Param("id"))
	if err != nil {
		return err
	}
	out, err := h.uc.Update(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCategoryResponse(out))
}
