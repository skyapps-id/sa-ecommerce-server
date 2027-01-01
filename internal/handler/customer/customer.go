// Package customer serves the admin's customer pages (RFC 0015).
package customer

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type CustomerHandler struct {
	uc usecase.CustomerUsecase
}

func NewCustomerHandler(uc usecase.CustomerUsecase) *CustomerHandler { return &CustomerHandler{uc: uc} }

// @Summary List customers (admin)
// @Description Customers of the online store and of the stores, newest first. Guests are only on their orders.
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

// @Summary Customers for a store sale
// @Description By name, with what they owe and may owe.
// @Tags Admin Store Sales
// @Produce json
// @Param search query string false "Name, phone or email"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PickCustomerListResponse}
// @Router /v1/admin/store-sales/customers [get]
func (h *CustomerHandler) Pick(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	rows, more, err := h.uc.Pick(c.Request().Context(), c.QueryParam("search"), page, limit)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPickCustomerListResponse(rows, page, limit, more))
}

func (h *CustomerHandler) save(c echo.Context, id string) (*entity.CustomerBalance, error) {
	var req model.CustomerRequest
	if err := request.Bind(c, &req); err != nil {
		return nil, err
	}
	in, err := req.ToEntity()
	if err != nil {
		return nil, err
	}
	// Whoever sells may add a customer, but not decide about their credit.
	if (in.CreditLimit != nil || !in.CreditAllowed) && !middleware.AdminFrom(c).Subject.Can(entity.PermReceivableManage) {
		return nil, apperror.New(apperror.Forbidden, "only receivable.manage decides about credit")
	}
	return h.uc.Save(c.Request().Context(), id, in)
}

// @Summary Add a customer (admin)
// @Description Someone who buys in a store; an email is optional. They finish the account by signing up online with the same email or phone.
// @Tags Admin Customers
// @Accept json
// @Produce json
// @Param body body model.CustomerRequest true "Customer"
// @Success 201 {object} response.SuccessResponse{data=model.StoreCustomerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "CUSTOMER_EXISTS, with the id and name of the one that has this phone or email"
// @Router /v1/admin/customers [post]
func (h *CustomerHandler) Create(c echo.Context) error {
	out, err := h.save(c, "")
	if err != nil {
		return err
	}
	return response.Created(c, model.ToStoreCustomerResponse(out))
}

// @Summary Change a customer (admin)
// @Description The name, email and phone of someone with an account stay as they are: those are theirs to change.
// @Tags Admin Customers
// @Accept json
// @Produce json
// @Param id path string true "Customer id"
// @Param body body model.CustomerRequest true "Customer"
// @Success 200 {object} response.SuccessResponse{data=model.StoreCustomerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "CUSTOMER_EXISTS"
// @Router /v1/admin/customers/{id} [put]
func (h *CustomerHandler) Update(c echo.Context) error {
	out, err := h.save(c, c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreCustomerResponse(out))
}
