package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List active categories
// @Tags Categories
// @Produce json
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param search query string false "Name contains, in any language"
// @Param parent_id query string false "Children of this category"
// @Param top_level query bool false "Only categories without a parent"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PublicCategoryListResponse}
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
	return response.OK(c, model.ToPublicCategoryListResponse(out, page, limit, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Get active category by slug
// @Tags Categories
// @Produce json
// @Description The slug may be in any language; compare it with slugs to redirect.
// @Param slug path string true "Category slug"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicCategoryResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/categories/slug/{slug} [get]
func (h *CategoryHandler) GetBySlug(c echo.Context) error {
	out, err := h.uc.GetActiveBySlug(c.Request().Context(), c.Param("slug"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicCategoryResponse(out, locale.Parse(c.QueryParam("locale"))))
}
