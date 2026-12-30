package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List products
// @Description Active products of active categories with at least one active variant.
// @Tags Products
// @Produce json
// @Param category query string false "Category slug in any language, including its sub-categories"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Param q query string false "Name contains, in any language"
// @Param on_sale query bool false "Only products with a struck-through price"
// @Param sort query string false "newest (default), price_asc, price_desc or discount"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PublicProductListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/products [get]
func (h *ProductHandler) PublicList(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	filter := entity.ProductFilter{
		Search: c.QueryParam("q"),
		OnSale: c.QueryParam("on_sale") == "true" || c.QueryParam("on_sale") == "1",
		Sort:   entity.ProductSort(c.QueryParam("sort")),
		Page:   page,
		Limit:  limit,
	}
	out, err := h.uc.PublicList(c.Request().Context(), c.QueryParam("category"), filter)
	if err != nil {
		return err
	}
	s, err := h.reviews.Settings(c.Request().Context())
	if err != nil {
		return err
	}
	if !s.Enabled {
		for i := range out.Items {
			out.Items[i].Rating = nil
		}
	}
	return response.OK(c, model.ToPublicProductListResponse(out, page, limit, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Get product by slug
// @Tags Products
// @Produce json
// @Description The slug may be in any language; compare it with slugs to redirect.
// @Param slug path string true "Product slug"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicProductResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/products/slug/{slug} [get]
func (h *ProductHandler) PublicGetBySlug(c echo.Context) error {
	out, err := h.uc.GetPublicBySlug(c.Request().Context(), c.Param("slug"))
	if err != nil {
		return err
	}
	s, err := h.reviews.Settings(c.Request().Context())
	if err != nil {
		return err
	}
	switch {
	case !s.Enabled:
		out.Rating = nil
	case out.Rating == nil:
		// On, but nobody has reviewed it yet.
		out.Rating = &entity.RatingSummary{}
	}
	return response.OK(c, model.ToPublicProductResponse(out, locale.Parse(c.QueryParam("locale"))))
}
