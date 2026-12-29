// Package customer serves the admin's customer pages (RFC 0015).
package customer

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type CustomerHandler struct {
	uc usecase.CustomerUsecase
}

func NewCustomerHandler(uc usecase.CustomerUsecase) *CustomerHandler { return &CustomerHandler{uc: uc} }

// @Summary List customers (admin)
// @Description Shoppers with an account, newest first. Guests are only on their orders.
// @Tags Admin Customers
// @Produce json
// @Param q query string false "Name, email or phone"
// @Param tier query []string false "Any of these loyalty tier ids, comma separated; empty for all" collectionFormat(csv)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.AdminCustomerListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/customers [get]
func (h *CustomerHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	rows, more, err := h.uc.List(c.Request().Context(), entity.CustomerFilter{
		Query: c.QueryParam("q"), Tiers: request.CSV[string](c, "tier"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminCustomerListResponse(rows, page, limit, more))
}

// @Summary Get a customer (admin)
// @Description Profile, addresses, order totals and loyalty. Their orders: /v1/admin/orders?customer_id=.
// @Tags Admin Customers
// @Produce json
// @Param id path string true "Customer id"
// @Success 200 {object} response.SuccessResponse{data=model.AdminCustomerResponse}
// @Failure 404 {object} response.ErrorResponse "CUSTOMER_NOT_FOUND"
// @Router /v1/admin/customers/{id} [get]
func (h *CustomerHandler) Get(c echo.Context) error {
	d, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminCustomerResponse(d))
}
