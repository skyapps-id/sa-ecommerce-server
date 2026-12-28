package category

import (
	"strconv"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List categories (admin)
// @Tags Admin Categories
// @Produce json
// @Param search query string false "Name contains"
// @Param parent_id query string false "Children of this category"
// @Param top_level query bool false "Only categories without a parent"
// @Param is_active query bool false "Filter by active flag"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.CategoryListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/categories [get]
func (h *CategoryHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	filter := entity.CategoryFilter{
		Search:   c.QueryParam("search"),
		TopLevel: c.QueryParam("top_level") == "true",
		Page:     page,
		Limit:    limit,
	}
	if v := c.QueryParam("parent_id"); v != "" {
		filter.ParentID = &v
	}
	if v, err := strconv.ParseBool(c.QueryParam("is_active")); err == nil {
		filter.IsActive = &v
	}

	out, err := h.uc.List(c.Request().Context(), filter)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCategoryListResponse(out, page, limit))
}
