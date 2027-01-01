package storesale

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

type ReceivableHandler struct {
	uc usecase.ReceivableUsecase
}

func NewReceivableHandler(uc usecase.ReceivableUsecase) *ReceivableHandler {
	return &ReceivableHandler{uc: uc}
}

// @Summary Buyers known in the stores
// @Tags Admin Receivables
// @Produce json
// @Param search query string false "Name or phone"
// @Param active query bool false "Only those who can still buy"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.StoreBuyerListResponse}
// @Router /v1/admin/store-buyers [get]
func (h *ReceivableHandler) Buyers(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.Buyers(c.Request().Context(), entity.StoreBuyerFilter{Search: c.QueryParam("search"),
		Active: c.QueryParam("active") == "true", Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreBuyerListResponse(out, page, limit))
}

func (h *ReceivableHandler) saveBuyer(c echo.Context, id string) (*entity.StoreBuyer, error) {
	var req model.StoreBuyerRequest
	if err := request.Bind(c, &req); err != nil {
		return nil, err
	}
	in, err := req.ToEntity()
	if err != nil {
		return nil, err
	}
	// Whoever sells may add a buyer, but not decide how much they may owe.
	if in.CreditLimit != nil && !middleware.AdminFrom(c).Subject.Can(entity.PermReceivableManage) {
		return nil, apperror.New(apperror.Forbidden, "only receivable.manage sets a limit")
	}
	return h.uc.SaveBuyer(c.Request().Context(), id, in)
}

// @Summary Add a store buyer
// @Tags Admin Receivables
// @Accept json
// @Produce json
// @Param body body model.StoreBuyerRequest true "Buyer"
// @Success 201 {object} response.SuccessResponse{data=model.StoreBuyerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-buyers [post]
func (h *ReceivableHandler) CreateBuyer(c echo.Context) error {
	out, err := h.saveBuyer(c, "")
	if err != nil {
		return err
	}
	return response.Created(c, model.ToStoreBuyerResponse(out))
}

// @Summary Change a store buyer
// @Tags Admin Receivables
// @Accept json
// @Produce json
// @Param id path string true "Buyer ID"
// @Param body body model.StoreBuyerRequest true "Buyer"
// @Success 200 {object} response.SuccessResponse{data=model.StoreBuyerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/store-buyers/{id} [put]
func (h *ReceivableHandler) UpdateBuyer(c echo.Context) error {
	out, err := h.saveBuyer(c, c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreBuyerResponse(out))
}

// @Summary What store buyers owe
// @Tags Admin Receivables
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ReceivablesResponse}
// @Router /v1/admin/receivables [get]
func (h *ReceivableHandler) List(c echo.Context) error {
	rows, totals, err := h.uc.Receivables(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToReceivablesResponse(rows, totals))
}

// @Summary A buyer with the sales they still owe
// @Tags Admin Receivables
// @Produce json
// @Param id path string true "Buyer ID"
// @Success 200 {object} response.SuccessResponse{data=model.BuyerDebtResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/receivables/{id} [get]
func (h *ReceivableHandler) Debt(c echo.Context) error {
	out, err := h.uc.Debt(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBuyerDebtResponse(out))
}

func replyPayment(c echo.Context, p *entity.ReceivablePayment, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToReceivablePaymentResponse(p))
}

// @Summary Payments of store buyers
// @Tags Admin Receivables
// @Produce json
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(posted,voided) collectionFormat(csv)
// @Param buyer_id query string false "One buyer"
// @Param search query string false "Number, number of a sale, buyer or reference"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.ReceivablePaymentListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/receivable-payments [get]
func (h *ReceivableHandler) Payments(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListPayments(c.Request().Context(), entity.ReceivablePaymentFilter{Statuses: request.CSV[entity.PaymentStatus](c, "status"),
		BuyerID: c.QueryParam("buyer_id"), Search: c.QueryParam("search"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToReceivablePaymentListResponse(out, page, limit))
}

// @Summary Payment of a store buyer
// @Tags Admin Receivables
// @Produce json
// @Param id path string true "Payment ID"
// @Success 200 {object} response.SuccessResponse{data=model.ReceivablePaymentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/receivable-payments/{id} [get]
func (h *ReceivableHandler) Payment(c echo.Context) error {
	out, err := h.uc.GetPayment(c.Request().Context(), c.Param("id"))
	return replyPayment(c, out, err)
}

// @Summary Take a payment from a store buyer
// @Description Posted at once (PP-YYYY-NNNNN), for sales of one branch. PAYMENT_EXCEEDS_DEBT above what is owed.
// @Tags Admin Receivables
// @Accept json
// @Produce json
// @Param body body model.ReceivablePaymentRequest true "Payment"
// @Success 201 {object} response.SuccessResponse{data=model.ReceivablePaymentResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/receivable-payments [post]
func (h *ReceivableHandler) Pay(c echo.Context) error {
	var req model.ReceivablePaymentRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.Pay(c.Request().Context(), actor(c), in)
	if err != nil {
		return err
	}
	return response.Created(c, model.ToReceivablePaymentResponse(out))
}

// @Summary Void a payment of a store buyer
// @Description The sales it paid are owed again and the money leaves the account. ENTRY_RECONCILED once it is in a bank reconciliation.
// @Tags Admin Receivables
// @Accept json
// @Produce json
// @Param id path string true "Payment ID"
// @Param body body model.VoidRequest true "Reason"
// @Success 200 {object} response.SuccessResponse{data=model.ReceivablePaymentResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/receivable-payments/{id}/void [post]
func (h *ReceivableHandler) VoidPayment(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.VoidPayment(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	return replyPayment(c, out, err)
}
