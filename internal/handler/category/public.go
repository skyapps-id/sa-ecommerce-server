package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List active categories
// @Tags Categories
// @Produce json
// @Param search query string false "Name contains"
// @Param parent_id query string false "Children of this category"
// @Param top_level query bool false "Only categories without a parent"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.CategoryListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/categories [get]
func (h *CategoryHandler) PublicList(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	active := true
	filter := entity.CategoryFilter{
		Search:   c.QueryParam("search"),
		TopLevel: c.QueryParam("top_level") == "true",
		IsActive: &active,
		Page:     page,
		Limit:    limit,
	}
	if v := c.QueryParam("parent_id"); v != "" {
		filter.ParentID = &v
	}
	out, err := h.uc.List(c.Request().Context(), filter)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCategoryListResponse(out, page, limit))
}

// @Summary Get active category by slug
// @Tags Categories
// @Produce json
// @Param slug path string true "Category slug"
// @Success 200 {object} response.SuccessResponse{data=model.CategoryResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/categories/slug/{slug} [get]
func (h *CategoryHandler) GetBySlug(c echo.Context) error {
	out, err := h.uc.GetActiveBySlug(c.Request().Context(), c.Param("slug"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCategoryResponse(out))
}
