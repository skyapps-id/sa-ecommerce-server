package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List products (admin)
// @Tags Admin Products
// @Produce json
// @Param search query string false "Name contains"
// @Param category_id query string false "Category, including its sub-categories"
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,active,archived) collectionFormat(csv)
// @Param sort query string false "newest (default), price_asc, price_desc or discount"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.ProductListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/products [get]
func (h *ProductHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	filter := entity.ProductFilter{
		Search:     c.QueryParam("search"),
		CategoryID: c.QueryParam("category_id"),
		Statuses:   request.CSV[entity.ProductStatus](c, "status"),
		Sort:       entity.ProductSort(c.QueryParam("sort")),
		Page:       page,
		Limit:      limit,
	}
	out, err := h.uc.List(c.Request().Context(), filter)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToProductListResponse(out, page, limit))
}
