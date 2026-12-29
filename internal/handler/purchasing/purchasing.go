// Package purchasing serves RFC 0011: suppliers, purchases, payables,
// supplier payments, purchase returns and the store's tax status.
package purchasing

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type PurchasingHandler struct {
	uc usecase.PurchasingUsecase
}

func NewPurchasingHandler(uc usecase.PurchasingUsecase) *PurchasingHandler {
	return &PurchasingHandler{uc: uc}
}

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// --- Tax settings -----------------------------------------------------------------

// @Summary Store tax status
// @Tags Admin Purchasing
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.TaxSettingsResponse}
// @Router /v1/admin/settings/tax [get]
func (h *PurchasingHandler) GetTax(c echo.Context) error {
	out, err := h.uc.TaxSettings(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTaxSettingsResponse(out))
}

// @Summary Save the store tax status
// @Description PKP stores credit input VAT, so it stays out of the cost of purchased stock.
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.TaxSettingsRequest true "Tax status"
// @Success 200 {object} response.SuccessResponse{data=model.TaxSettingsResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/settings/tax [put]
func (h *PurchasingHandler) PutTax(c echo.Context) error {
	var req model.TaxSettingsRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveTaxSettings(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToTaxSettingsResponse(out))
}

// --- Suppliers --------------------------------------------------------------------

// @Summary Suppliers
// @Tags Admin Purchasing
// @Produce json
// @Param search query string false "Name, code, phone or contact"
// @Param active query string false "true or false; empty lists all"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierListResponse}
// @Router /v1/admin/suppliers [get]
func (h *PurchasingHandler) ListSuppliers(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	f := entity.SupplierFilter{Search: c.QueryParam("search"), Page: page, Limit: limit}
	switch c.QueryParam("active") {
	case "true":
		t := true
		f.Active = &t
	case "false":
		v := false
		f.Active = &v
	}
	out, err := h.uc.ListSuppliers(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierListResponse(out, page, limit))
}

// @Summary Supplier
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Supplier ID"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/{id} [get]
func (h *PurchasingHandler) GetSupplier(c echo.Context) error {
	out, err := h.uc.GetSupplier(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierResponse(out))
}

func (h *PurchasingHandler) saveSupplier(c echo.Context, id string, status int) error {
	var req model.SupplierRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveSupplier(c.Request().Context(), id, req.ToEntity())
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToSupplierResponse(out)})
}

// @Summary Create a supplier
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.SupplierRequest true "Supplier"
// @Success 201 {object} response.SuccessResponse{data=model.SupplierResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/suppliers [post]
func (h *PurchasingHandler) CreateSupplier(c echo.Context) error {
	return h.saveSupplier(c, "", http.StatusCreated)
}

// @Summary Edit a supplier
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Supplier ID"
// @Param body body model.SupplierRequest true "Supplier"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/{id} [put]
func (h *PurchasingHandler) UpdateSupplier(c echo.Context) error {
	return h.saveSupplier(c, c.Param("id"), http.StatusOK)
}

// @Summary Switch a supplier on or off
// @Description A supplier switched off is not offered on new documents.
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Supplier ID"
// @Param body body model.ActiveRequest true "Active"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/{id}/active [put]
func (h *PurchasingHandler) SetSupplierActive(c echo.Context) error {
	var req model.ActiveRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetSupplierActive(c.Request().Context(), c.Param("id"), req.IsActive)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierResponse(out))
}

// @Summary Delete a supplier
// @Description Only a supplier without documents; otherwise SUPPLIER_IN_USE.
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Supplier ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/{id} [delete]
func (h *PurchasingHandler) DeleteSupplier(c echo.Context) error {
	if err := h.uc.DeleteSupplier(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// --- Purchases --------------------------------------------------------------------

// @Summary Purchases
// @Tags Admin Purchasing
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled,voided) collectionFormat(csv)
// @Param supplier_id query string false "Supplier"
// @Param pay_status query []string false "Any of these, comma separated; empty for all" Enums(unpaid,partial,paid) collectionFormat(csv)
// @Param open query bool false "Posted purchases still owed, oldest due first"
// @Param search query string false "Number, supplier invoice, supplier or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/purchases [get]
func (h *PurchasingHandler) ListPurchases(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListPurchases(c.Request().Context(), entity.PurchaseFilter{
		Statuses: request.CSV[entity.PurchaseStatus](c, "status"), SupplierID: c.QueryParam("supplier_id"),
		PayStatuses: request.CSV[entity.PayStatus](c, "pay_status"), Open: c.QueryParam("open") == "true",
		Search: c.QueryParam("search"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseListResponse(out, page, limit))
}

// @Summary Purchase
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Purchase ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id} [get]
func (h *PurchasingHandler) GetPurchase(c echo.Context) error {
	out, err := h.uc.GetPurchase(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseResponse(out))
}

func bindPurchase(c echo.Context) (entity.PurchaseInput, error) {
	var req model.PurchaseRequest
	if err := request.Bind(c, &req); err != nil {
		return entity.PurchaseInput{}, err
	}
	return req.ToEntity()
}

// @Summary Price a purchase
// @Description Computes every amount and cost exactly as posting would, without saving (RFC 0011 §3).
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.PurchaseRequest true "Purchase"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/purchases/calculate [post]
func (h *PurchasingHandler) CalculatePurchase(c echo.Context) error {
	in, err := bindPurchase(c)
	if err != nil {
		return err
	}
	out, err := h.uc.CalculatePurchase(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseResponse(out))
}

func (h *PurchasingHandler) savePurchase(c echo.Context, id string, status int) error {
	in, err := bindPurchase(c)
	if err != nil {
		return err
	}
	out, err := h.uc.SavePurchase(c.Request().Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToPurchaseResponse(out)})
}

// @Summary Create a draft purchase
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.PurchaseRequest true "Purchase"
// @Success 201 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/purchases [post]
func (h *PurchasingHandler) CreatePurchase(c echo.Context) error {
	return h.savePurchase(c, "", http.StatusCreated)
}

// @Summary Replace a draft purchase
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Purchase ID"
// @Param body body model.PurchaseRequest true "Purchase"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id} [put]
func (h *PurchasingHandler) UpdatePurchase(c echo.Context) error {
	return h.savePurchase(c, c.Param("id"), http.StatusOK)
}

// @Summary Post a purchase
// @Description Numbers it (PB-YYYY-NNNNN), receives the stock at its computed cost, and pays a cash purchase at once. price_alerts lists items now sold below cost.
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Purchase ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id}/post [post]
func (h *PurchasingHandler) PostPurchase(c echo.Context) error {
	out, err := h.uc.PostPurchase(c.Request().Context(), actor(c), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseResponse(out))
}

// @Summary Cancel a draft purchase
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Purchase ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id}/cancel [post]
func (h *PurchasingHandler) CancelPurchase(c echo.Context) error {
	out, err := h.uc.CancelPurchase(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseResponse(out))
}

// @Summary Delete a draft purchase
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Purchase ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id} [delete]
func (h *PurchasingHandler) DeletePurchase(c echo.Context) error {
	if err := h.uc.DeletePurchase(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// @Summary Void a posted purchase
// @Description Takes the stock back out at its cost and returns a cash purchase's money. Refused once other payments exist (PURCHASE_HAS_PAYMENTS) or the stock was used (PURCHASE_STOCK_USED).
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Purchase ID"
// @Param body body model.VoidRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchases/{id}/void [post]
func (h *PurchasingHandler) VoidPurchase(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.VoidPurchase(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseResponse(out))
}

// --- Payables & payments ----------------------------------------------------------

// @Summary Payables
// @Description What the store owes per supplier: total, overdue and due within 7 days.
// @Tags Admin Purchasing
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.PayablesResponse}
// @Router /v1/admin/payables [get]
func (h *PurchasingHandler) Payables(c echo.Context) error {
	rows, t, err := h.uc.Payables(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPayablesResponse(rows, t))
}

// @Summary Supplier payments
// @Tags Admin Purchasing
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(posted,voided) collectionFormat(csv)
// @Param supplier_id query string false "Supplier"
// @Param search query string false "Number, reference or supplier"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierPaymentListResponse}
// @Router /v1/admin/supplier-payments [get]
func (h *PurchasingHandler) ListPayments(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListPayments(c.Request().Context(), entity.SupplierPaymentFilter{
		Statuses:   request.CSV[entity.PaymentStatus](c, "status"),
		SupplierID: c.QueryParam("supplier_id"), Search: c.QueryParam("search"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierPaymentListResponse(out, page, limit))
}

// @Summary Supplier payment
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Payment ID"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierPaymentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/supplier-payments/{id} [get]
func (h *PurchasingHandler) GetPayment(c echo.Context) error {
	out, err := h.uc.GetPayment(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierPaymentResponse(out))
}

// @Summary Pay a supplier
// @Description Posted at once (BH-YYYY-NNNNN): money leaves the cash account and the allocated purchases are paid. Never more than is owed.
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.SupplierPaymentRequest true "Payment"
// @Success 201 {object} response.SuccessResponse{data=model.SupplierPaymentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/supplier-payments [post]
func (h *PurchasingHandler) CreatePayment(c echo.Context) error {
	var req model.SupplierPaymentRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CreatePayment(c.Request().Context(), actor(c), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToSupplierPaymentResponse(out))
}

// @Summary Void a supplier payment
// @Description Releases its allocations and returns the money to its account.
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Payment ID"
// @Param body body model.VoidRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.SupplierPaymentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/supplier-payments/{id}/void [post]
func (h *PurchasingHandler) VoidPayment(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.VoidPayment(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToSupplierPaymentResponse(out))
}

// --- Purchase returns -------------------------------------------------------------

// @Summary Purchase returns
// @Tags Admin Purchasing
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,posted,cancelled) collectionFormat(csv)
// @Param warehouse_id query string false "Warehouse"
// @Param search query string false "Number, supplier or notes"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReturnListResponse}
// @Router /v1/admin/purchase-returns [get]
func (h *PurchasingHandler) ListReturns(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListReturns(c.Request().Context(), entity.StockDocFilter{
		Statuses: request.CSV[entity.DocStatus](c, "status"), WarehouseID: c.QueryParam("warehouse_id"),
		Search: c.QueryParam("search"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseReturnListResponse(out, page, limit))
}

// @Summary Purchase return
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Return ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReturnResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns/{id} [get]
func (h *PurchasingHandler) GetReturn(c echo.Context) error {
	out, err := h.uc.GetReturn(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseReturnResponse(out))
}

func (h *PurchasingHandler) saveReturn(c echo.Context, id string, status int) error {
	var req model.PurchaseReturnRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveReturn(c.Request().Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToPurchaseReturnResponse(out)})
}

// @Summary Create a draft purchase return
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param body body model.PurchaseReturnRequest true "Return"
// @Success 201 {object} response.SuccessResponse{data=model.PurchaseReturnResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns [post]
func (h *PurchasingHandler) CreateReturn(c echo.Context) error {
	return h.saveReturn(c, "", http.StatusCreated)
}

// @Summary Replace a draft purchase return
// @Tags Admin Purchasing
// @Accept json
// @Produce json
// @Param id path string true "Return ID"
// @Param body body model.PurchaseReturnRequest true "Return"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReturnResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns/{id} [put]
func (h *PurchasingHandler) UpdateReturn(c echo.Context) error {
	return h.saveReturn(c, c.Param("id"), http.StatusOK)
}

// @Summary Post a purchase return
// @Description Numbers it (RB-YYYY-NNNNN), sends the stock out at its cost, then cuts the debt or records the refund.
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Return ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReturnResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns/{id}/post [post]
func (h *PurchasingHandler) PostReturn(c echo.Context) error {
	out, err := h.uc.PostReturn(c.Request().Context(), actor(c), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseReturnResponse(out))
}

// @Summary Cancel a draft purchase return
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Return ID"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReturnResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns/{id}/cancel [post]
func (h *PurchasingHandler) CancelReturn(c echo.Context) error {
	out, err := h.uc.CancelReturn(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurchaseReturnResponse(out))
}

// @Summary Delete a draft purchase return
// @Tags Admin Purchasing
// @Produce json
// @Param id path string true "Return ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/purchase-returns/{id} [delete]
func (h *PurchasingHandler) DeleteReturn(c echo.Context) error {
	if err := h.uc.DeleteReturn(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}
