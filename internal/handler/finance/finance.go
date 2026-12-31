// Package finance serves cash transactions, gateway payouts and bank
// reconciliation (RFC 0012 §3–7).
package finance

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

type FinanceHandler struct {
	uc usecase.FinanceUsecase
}

func NewFinanceHandler(uc usecase.FinanceUsecase) *FinanceHandler { return &FinanceHandler{uc: uc} }

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// reply renders one entity, or the error.
func reply[E, R any](c echo.Context, status int, e *E, err error, f func(*E) R) error {
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: f(e)})
}

// @Summary Expense categories
// @Tags Admin Finance
// @Produce json
// @Param active query bool false "Only active categories"
// @Success 200 {object} response.SuccessResponse{data=[]model.ExpenseCategoryResponse}
// @Router /v1/admin/expense-categories [get]
func (h *FinanceHandler) Categories(c echo.Context) error {
	out, err := h.uc.Categories(c.Request().Context(), c.QueryParam("active") == "true")
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToExpenseCategoryResponse))
}

// @Summary Add an expense category
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param body body model.ExpenseCategoryRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.ExpenseCategoryResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "EXPENSE_CATEGORY_TAKEN"
// @Router /v1/admin/expense-categories [post]
func (h *FinanceHandler) CreateCategory(c echo.Context) error {
	var req model.ExpenseCategoryRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveCategory(c.Request().Context(), "", req.Name, req.IsActive)
	return reply(c, http.StatusCreated, out, err, model.ToExpenseCategoryResponse)
}

// @Summary Rename or switch off an expense category
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.ExpenseCategoryRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.ExpenseCategoryResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "EXPENSE_CATEGORY_TAKEN"
// @Router /v1/admin/expense-categories/{id} [put]
func (h *FinanceHandler) UpdateCategory(c echo.Context) error {
	var req model.ExpenseCategoryRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveCategory(c.Request().Context(), c.Param("id"), req.Name, req.IsActive)
	return reply(c, http.StatusOK, out, err, model.ToExpenseCategoryResponse)
}

// @Summary Cash transactions, newest first
// @Tags Admin Finance
// @Produce json
// @Param type query string false "Type" Enums(expense,other_income,transfer,capital_in,owner_draw,account_out,account_in,adjustment)
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(posted,voided) collectionFormat(csv)
// @Param cash_account_id query string false "Account, on either side of a transfer"
// @Param expense_category_id query string false "Expense category"
// @Param search query string false "Number, payee or description"
// @Param from query string false "From date (yyyy-mm-dd)"
// @Param to query string false "To date (yyyy-mm-dd)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.CashTransactionListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/cash-transactions [get]
func (h *FinanceHandler) ListTransactions(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	var dec model.DecimalFields
	from, to := c.QueryParam("from"), c.QueryParam("to")
	f := entity.CashTransactionFilter{Type: entity.CashTxType(c.QueryParam("type")),
		Statuses: request.CSV[entity.CashTxStatus](c, "status"), AccountID: c.QueryParam("cash_account_id"),
		CategoryID: c.QueryParam("expense_category_id"), Search: c.QueryParam("search"),
		From: dec.Date("from", &from), To: dec.Date("to", &to), Page: page, Limit: limit}
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.ListTransactions(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCashTransactionListResponse(out, page, limit))
}

// @Summary Asset and liability accounts money may go to or come from
// @Tags Admin Finance
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.CashTransactionAccountResponse}
// @Router /v1/admin/cash-transactions/accounts [get]
func (h *FinanceHandler) TransactionAccounts(c echo.Context) error {
	out, err := h.uc.TransactionAccounts(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToCashTransactionAccountResponse))
}

// @Summary A cash transaction
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.CashTransactionResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/cash-transactions/{id} [get]
func (h *FinanceHandler) GetTransaction(c echo.Context) error {
	out, err := h.uc.GetTransaction(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToCashTransactionResponse)
}

// @Summary Record a cash transaction
// @Description Posted at once and never edited; void it to correct. A cash account never goes below 0.
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param body body model.CashTransactionRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.CashTransactionResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "CASH_ACCOUNT_INSUFFICIENT, CASH_ACCOUNT_INACTIVE"
// @Router /v1/admin/cash-transactions [post]
func (h *FinanceHandler) CreateTransaction(c echo.Context) error {
	var req model.CashTransactionRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CreateTransaction(c.Request().Context(), actor(c), in)
	return reply(c, http.StatusCreated, out, err, model.ToCashTransactionResponse)
}

// @Summary Void a cash transaction
// @Description The money moves back with reversal entries.
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.VoidRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.CashTransactionResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_POSTED, ENTRY_RECONCILED, CASH_ACCOUNT_INSUFFICIENT"
// @Router /v1/admin/cash-transactions/{id}/void [post]
func (h *FinanceHandler) VoidTransaction(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.VoidTransaction(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	return reply(c, http.StatusOK, out, err, model.ToCashTransactionResponse)
}

// @Summary Payment channels
// @Description One per gateway method, added the first time a shopper pays with it.
// @Tags Admin Finance
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.PaymentChannelResponse}
// @Router /v1/admin/payment-channels [get]
func (h *FinanceHandler) Channels(c echo.Context) error {
	out, err := h.uc.Channels(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToPaymentChannelResponse))
}

// @Summary Set how a payment channel pays out
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.PaymentChannelRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.PaymentChannelResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/payment-channels/{id} [put]
func (h *FinanceHandler) UpdateChannel(c echo.Context) error {
	var req model.PaymentChannelRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveChannel(c.Request().Context(), c.Param("id"), in)
	return reply(c, http.StatusOK, out, err, model.ToPaymentChannelResponse)
}

// @Summary Money the gateways still have to pay out
// @Tags Admin Finance
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.ClearingOutstandingResponse}
// @Router /v1/admin/clearing/outstanding [get]
func (h *FinanceHandler) Outstanding(c echo.Context) error {
	out, err := h.uc.Outstanding(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToClearingOutstandingResponse))
}

// @Summary Payments and refunds waiting for a payout
// @Tags Admin Finance
// @Produce json
// @Param provider query string true "Gateway"
// @Param channel_id query string false "One channel"
// @Success 200 {object} response.SuccessResponse{data=model.ClearingPendingResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/clearing/pending [get]
func (h *FinanceHandler) Pending(c echo.Context) error {
	out, more, err := h.uc.PendingItems(c.Request().Context(), c.QueryParam("provider"), c.QueryParam("channel_id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ClearingPendingResponse{List: model.Each(out, model.ToClearingItemResponse), HasMore: more})
}

// @Summary Payouts, newest first
// @Tags Admin Finance
// @Produce json
// @Param provider query string false "Gateway"
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(posted,cancelled) collectionFormat(csv)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.ClearingSettlementListResponse}
// @Router /v1/admin/clearing-settlements [get]
func (h *FinanceHandler) ListSettlements(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListSettlements(c.Request().Context(), entity.ClearingFilter{
		Statuses: request.CSV[entity.ClearingStatus](c, "status"), Provider: c.QueryParam("provider"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ClearingSettlementListResponse{List: model.Each(out.Items, model.ToClearingSettlementResponse),
		Pagination: response.NewHasMorePaginationMeta(page, limit, out.HasMore)})
}

// @Summary A payout with its items
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.ClearingSettlementResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/clearing-settlements/{id} [get]
func (h *FinanceHandler) GetSettlement(c echo.Context) error {
	out, err := h.uc.GetSettlement(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToClearingSettlementResponse)
}

// @Summary Record a payout
// @Description The chosen items are paid out; their sum less the fee goes into the account.
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param body body model.ClearingSettlementRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.ClearingSettlementResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED, CLEARING_INVALID_AMOUNT"
// @Failure 409 {object} response.ErrorResponse "CLEARING_ITEM_TAKEN, CASH_ACCOUNT_INACTIVE"
// @Router /v1/admin/clearing-settlements [post]
func (h *FinanceHandler) CreateSettlement(c echo.Context) error {
	var req model.ClearingSettlementRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CreateSettlement(c.Request().Context(), actor(c), in)
	return reply(c, http.StatusCreated, out, err, model.ToClearingSettlementResponse)
}

// @Summary Cancel a payout
// @Description Its items wait for a payout again.
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.VoidRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.ClearingSettlementResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_POSTED, ENTRY_RECONCILED"
// @Router /v1/admin/clearing-settlements/{id}/cancel [post]
func (h *FinanceHandler) CancelSettlement(c echo.Context) error {
	var req model.VoidRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.CancelSettlement(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	return reply(c, http.StatusOK, out, err, model.ToClearingSettlementResponse)
}

// @Summary Bank reconciliations, latest statement first
// @Tags Admin Finance
// @Produce json
// @Param cash_account_id query string false "Account"
// @Param status query []string false "Any of these, comma separated; empty for all" Enums(draft,completed) collectionFormat(csv)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationListResponse}
// @Router /v1/admin/bank-reconciliations [get]
func (h *FinanceHandler) ListReconciliations(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	out, err := h.uc.ListReconciliations(c.Request().Context(), entity.ReconciliationFilter{
		Statuses: request.CSV[entity.ReconciliationStatus](c, "status"), AccountID: c.QueryParam("cash_account_id"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.BankReconciliationListResponse{List: model.Each(out.Items, model.ToBankReconciliationResponse),
		Pagination: response.NewHasMorePaginationMeta(page, limit, out.HasMore)})
}

// @Summary Start a bank reconciliation
// @Description One open draft per account. It opens at the last completed statement balance.
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param body body model.BankReconciliationRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "RECONCILIATION_DRAFT_EXISTS"
// @Router /v1/admin/bank-reconciliations [post]
func (h *FinanceHandler) CreateReconciliation(c echo.Context) error {
	var req model.BankReconciliationRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.CreateReconciliation(c.Request().Context(), actor(c), in)
	return reply(c, http.StatusCreated, out, err, model.ToBankReconciliationResponse)
}

// @Summary A bank reconciliation
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/bank-reconciliations/{id} [get]
func (h *FinanceHandler) GetReconciliation(c echo.Context) error {
	out, err := h.uc.GetReconciliation(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}

// @Summary Correct the statement date or balance
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.BankReconciliationRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_DRAFT"
// @Router /v1/admin/bank-reconciliations/{id} [put]
func (h *FinanceHandler) UpdateReconciliation(c echo.Context) error {
	var req model.BankReconciliationRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.UpdateReconciliation(c.Request().Context(), c.Param("id"), in)
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}

// @Summary Delete a draft reconciliation
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_DRAFT"
// @Router /v1/admin/bank-reconciliations/{id} [delete]
func (h *FinanceHandler) DeleteReconciliation(c echo.Context) error {
	if err := h.uc.DeleteReconciliation(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// @Summary Ledger entries to tick
// @Description A draft lists every unticked entry up to the statement date and its own ticks; a completed one lists what it ticked.
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 100, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.CashEntryListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/bank-reconciliations/{id}/entries [get]
func (h *FinanceHandler) ReconciliationEntries(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	if c.QueryParam("limit") == "" {
		limit = 100
	}
	out, err := h.uc.ReconciliationEntries(c.Request().Context(), c.Param("id"), page, limit)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCashEntryListResponse(out, page, limit))
}

// @Summary Tick or untick entries
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.ReconciliationTickRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_DRAFT"
// @Router /v1/admin/bank-reconciliations/{id}/tick [post]
func (h *FinanceHandler) Tick(c echo.Context) error {
	var req model.ReconciliationTickRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Tick(c.Request().Context(), c.Param("id"), entity.ReconciliationTickInput{EntryIDs: req.EntryIDs,
		All: req.All, Ticked: req.Ticked})
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}

// @Summary Record a bank charge or interest, ticked
// @Tags Admin Finance
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.ReconciliationAdjustRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "DOCUMENT_NOT_DRAFT"
// @Router /v1/admin/bank-reconciliations/{id}/adjust [post]
func (h *FinanceHandler) Adjust(c echo.Context) error {
	var req model.ReconciliationAdjustRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.Adjust(c.Request().Context(), actor(c), c.Param("id"), in)
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}

// @Summary Complete a reconciliation
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "RECONCILIATION_UNBALANCED, DOCUMENT_NOT_DRAFT"
// @Router /v1/admin/bank-reconciliations/{id}/complete [post]
func (h *FinanceHandler) Complete(c echo.Context) error {
	out, err := h.uc.Complete(c.Request().Context(), actor(c), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}

// @Summary Reopen the latest reconciliation of an account
// @Tags Admin Finance
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.BankReconciliationResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "RECONCILIATION_NOT_LATEST, RECONCILIATION_DRAFT_EXISTS"
// @Router /v1/admin/bank-reconciliations/{id}/reopen [post]
func (h *FinanceHandler) Reopen(c echo.Context) error {
	out, err := h.uc.Reopen(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToBankReconciliationResponse)
}
