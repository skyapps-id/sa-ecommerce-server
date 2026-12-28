package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Create category
// @Tags Admin Categories
// @Accept json
// @Produce json
// @Param body body model.CategoryRequest true "Category"
// @Success 201 {object} response.SuccessResponse{data=model.CategoryResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/categories [post]
func (h *CategoryHandler) Create(c echo.Context) error {
	in, err := bindCategory(c, "")
	if err != nil {
		return err
	}
	out, err := h.uc.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToCategoryResponse(out))
}
