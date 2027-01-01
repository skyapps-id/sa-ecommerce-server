package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Choose where products are sold
// @Description Sells products only in the online shops they link to, or on the website again. Products without a link stay as they are.
// @Tags Admin Products
// @Accept json
// @Produce json
// @Param body body model.ProductShopOnlyRequest true "Products"
// @Success 200 {object} response.SuccessResponse{data=model.ProductShopOnlyResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/products/shop-only [put]
func (h *ProductHandler) SetShopOnly(c echo.Context) error {
	var req model.ProductShopOnlyRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	skipped, err := h.uc.SetShopOnly(c.Request().Context(), req.IDs, req.ShopOnly)
	if err != nil {
		return err
	}
	return response.OK(c, model.ProductShopOnlyResponse{WithoutLink: skipped})
}
