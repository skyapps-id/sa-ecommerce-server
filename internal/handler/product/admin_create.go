package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Create product
// @Description Saves the product with its variants and images in one request.
// @Tags Admin Products
// @Accept json
// @Produce json
// @Param body body model.ProductRequest true "Product"
// @Success 201 {object} response.SuccessResponse{data=model.ProductResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/products [post]
func (h *ProductHandler) Create(c echo.Context) error {
	var req model.ProductRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	p, err := req.ToEntity("")
	if err != nil {
		return err
	}
	out, err := h.uc.Create(c.Request().Context(), middleware.AdminFrom(c).Subject.ID, p)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToProductResponse(out))
}
