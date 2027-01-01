package product

import (
	"context"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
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
// @Param place query string false "Only products in stock in this place, one of the store's places"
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
		Place:  strings.TrimSpace(c.QueryParam("place")),
		Sort:   entity.ProductSort(c.QueryParam("sort")),
		Page:   page,
		Limit:  limit,
	}
	out, err := h.uc.PublicList(c.Request().Context(), c.QueryParam("category"), filter)
	if err != nil {
		return err
	}
	if err := h.hideRatings(c.Request().Context(), out.Items); err != nil {
		return err
	}
	return h.list(c, out, filter.Place, page, limit)
}

// list answers with the cards and where each product ships from, the place the
// shopper asked for first.
func (h *ProductHandler) list(c echo.Context, out *entity.ProductListResult, place string, page, limit int) error {
	ids := make([]string, len(out.Items))
	for i := range out.Items {
		ids[i] = out.Items[i].ID
	}
	places, err := h.places(c, ids...)
	if err != nil {
		return err
	}
	for _, ps := range places {
		if i := slices.Index(ps, place); i > 0 {
			copy(ps[1:i+1], ps[:i])
			ps[0] = place
		}
	}
	return response.OK(c, model.ToPublicProductListResponse(out, places, page, limit, locale.Parse(c.QueryParam("locale"))))
}

func (h *ProductHandler) places(c echo.Context, ids ...string) (map[string][]string, error) {
	customer := ""
	if a := middleware.CustomerFrom(c); a != nil {
		customer = a.Subject.ID
	}
	return h.branches.Places(c.Request().Context(), customer, ids)
}

// hideRatings drops the stars while the store shows no reviews.
func (h *ProductHandler) hideRatings(ctx context.Context, items []entity.ProductSummary) error {
	s, err := h.reviews.Settings(ctx)
	if err != nil || s.Enabled {
		return err
	}
	for i := range items {
		items[i].Rating = nil
	}
	return nil
}

// @Summary List related products
// @Description Up to ten products like this one: same category, then sibling categories, nearest price first. Fewer than five are filled up with others.
// @Tags Products
// @Produce json
// @Param id path string true "Product ID"
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicProductListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/products/{id}/related [get]
func (h *ProductHandler) PublicRelated(c echo.Context) error {
	items, err := h.uc.PublicRelated(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	if err := h.hideRatings(c.Request().Context(), items); err != nil {
		return err
	}
	out := &entity.ProductListResult{Items: items}
	return h.list(c, out, "", 1, max(len(items), 1))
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
	sf, err := h.store.Storefront(c.Request().Context())
	if err != nil {
		return err
	}
	if !sf.ShowShopLinks {
		out.ShopLinks = nil
	}
	places, err := h.places(c, out.ID)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicProductResponse(out, places, locale.Parse(c.QueryParam("locale"))))
}
