// Package ledger serves the chart of accounts, journals and financial
// statements (RFC 0017).
package ledger

import (
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type LedgerHandler struct {
	uc usecase.LedgerUsecase
}

func NewLedgerHandler(uc usecase.LedgerUsecase) *LedgerHandler { return &LedgerHandler{uc: uc} }

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// reply renders one entity, or the error.
func reply[E, R any](c echo.Context, status int, e *E, err error, f func(*E) R) error {
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: f(e)})
}

func dates(c echo.Context) (from, to *time.Time, err error) {
	var dec model.DecimalFields
	a, b := c.QueryParam("from"), c.QueryParam("to")
	from, to = dec.Date("from", &a), dec.Date("to", &b)
	return from, to, dec.Err()
}

// @Summary Bookkeeping: start date, closed months and failures
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.LedgerStateResponse}
// @Router /v1/admin/ledger/state [get]
func (h *LedgerHandler) State(c echo.Context) error {
	out, err := h.uc.State(c.Request().Context())
	return reply(c, http.StatusOK, out, err, model.ToLedgerStateResponse)
}

// @Summary Choose the day bookkeeping starts
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.LedgerStartRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerStateResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/start [put]
func (h *LedgerHandler) SetStart(c echo.Context) error {
	var req model.LedgerStartRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	var dec model.DecimalFields
	day := dec.Date("start_date", req.StartDate)
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.SetStart(c.Request().Context(), day)
	return reply(c, http.StatusOK, out, err, model.ToLedgerStateResponse)
}

// @Summary What stands between the next month and its closing
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.LedgerCloseCheckResponse}
// @Router /v1/admin/ledger/close-check [get]
func (h *LedgerHandler) CloseCheck(c echo.Context) error {
	out, err := h.uc.CheckClose(c.Request().Context())
	return reply(c, http.StatusOK, out, err, model.ToLedgerCloseCheckResponse)
}

// @Summary Close a month
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.LedgerCloseRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerStateResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/close [post]
func (h *LedgerHandler) Close(c echo.Context) error {
	var req model.LedgerCloseRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	var dec model.DecimalFields
	day := req.Day(&dec)
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.Close(c.Request().Context(), day)
	return reply(c, http.StatusOK, out, err, model.ToLedgerStateResponse)
}

// @Summary Reopen the last closed month
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.LedgerStateResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/reopen [post]
func (h *LedgerHandler) Reopen(c echo.Context) error {
	out, err := h.uc.Reopen(c.Request().Context())
	return reply(c, http.StatusOK, out, err, model.ToLedgerStateResponse)
}

// @Summary Choose the month the books' year starts in
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.LedgerFiscalYearRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerStateResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/fiscal-year [put]
func (h *LedgerHandler) SetFiscalYear(c echo.Context) error {
	var req model.LedgerFiscalYearRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetFiscalMonth(c.Request().Context(), req.StartMonth)
	return reply(c, http.StatusOK, out, err, model.ToLedgerStateResponse)
}

func years(c echo.Context, out []entity.LedgerYear, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToLedgerYearResponse))
}

// year is 0, which no usecase accepts, when the path is not a number.
func year(c echo.Context) int {
	y, _ := strconv.Atoi(c.Param("year"))
	return y
}

// @Summary Years of the books with their profit, newest first
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerYearResponse}
// @Router /v1/admin/ledger/years [get]
func (h *LedgerHandler) Years(c echo.Context) error {
	out, err := h.uc.Years(c.Request().Context())
	return years(c, out, err)
}

// @Summary Close a year: move its profit to retained earnings
// @Tags Admin Accounting
// @Produce json
// @Param year path int true "Year"
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerYearResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/years/{year}/close [post]
func (h *LedgerHandler) CloseYear(c echo.Context) error {
	out, err := h.uc.CloseYear(c.Request().Context(), actor(c), year(c))
	return years(c, out, err)
}

// @Summary Reopen the last closed year
// @Tags Admin Accounting
// @Produce json
// @Param year path int true "Year"
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerYearResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/years/{year}/reopen [post]
func (h *LedgerHandler) ReopenYear(c echo.Context) error {
	out, err := h.uc.ReopenYear(c.Request().Context(), actor(c), year(c))
	return years(c, out, err)
}

// @Summary Chart of accounts with balances
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerAccountResponse}
// @Router /v1/admin/ledger/accounts [get]
func (h *LedgerHandler) Accounts(c echo.Context) error {
	out, err := h.uc.Accounts(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToLedgerAccountResponse))
}

// @Summary Add an account
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.LedgerAccountRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.LedgerAccountResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/accounts [post]
func (h *LedgerHandler) CreateAccount(c echo.Context) error {
	var req model.LedgerAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveAccount(c.Request().Context(), "", req.ToInput())
	return reply(c, http.StatusCreated, out, err, model.ToLedgerAccountResponse)
}

// @Summary Edit an account
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.LedgerAccountRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerAccountResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/accounts/{id} [put]
func (h *LedgerHandler) UpdateAccount(c echo.Context) error {
	var req model.LedgerAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveAccount(c.Request().Context(), c.Param("id"), req.ToInput())
	return reply(c, http.StatusOK, out, err, model.ToLedgerAccountResponse)
}

// @Summary Delete an unused account
// @Tags Admin Accounting
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/accounts/{id} [delete]
func (h *LedgerHandler) DeleteAccount(c echo.Context) error {
	if err := h.uc.DeleteAccount(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "account deleted")
}

// @Summary General ledger of one account
// @Tags Admin Accounting
// @Produce json
// @Param id path string true "ID"
// @Param from query string false "From date (yyyy-mm-dd), default the first of the month"
// @Param to query string false "To date (yyyy-mm-dd), default today"
// @Param branch query string false "Only the lines of this branch"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.AccountLedgerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/ledger/accounts/{id}/entries [get]
func (h *LedgerHandler) AccountEntries(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	from, to, err := dates(c)
	if err != nil {
		return err
	}
	out, err := h.uc.AccountLedger(c.Request().Context(), c.Param("id"), from, to, page, limit)
	return reply(c, http.StatusOK, out, err, func(a *entity.AccountLedger) model.AccountLedgerResponse {
		return model.ToAccountLedgerResponse(a, page)
	})
}

// @Summary Accounts of the cash accounts and expense categories
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerLinkResponse}
// @Router /v1/admin/ledger/links [get]
func (h *LedgerHandler) Links(c echo.Context) error {
	out, err := h.uc.Links(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToLedgerLinkResponse))
}

// @Summary Move an expense category to another account
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.LedgerLinkRequest true "Body"
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerLinkResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/links [put]
func (h *LedgerHandler) SaveLink(c echo.Context) error {
	var req model.LedgerLinkRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SaveLink(c.Request().Context(), entity.LedgerLink{Kind: entity.LedgerLinkKind(req.Kind), RefID: req.RefID,
		AccountID: req.AccountID})
	if err != nil {
		return err
	}
	return response.OK(c, model.Each(out, model.ToLedgerLinkResponse))
}

// @Summary Journal entries, newest first
// @Tags Admin Accounting
// @Produce json
// @Param source query []string false "Any of these, comma separated; empty for all" collectionFormat(csv)
// @Param search query string false "Journal or document number, or description"
// @Param from query string false "From date (yyyy-mm-dd)"
// @Param to query string false "To date (yyyy-mm-dd)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.JournalListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/journals [get]
func (h *LedgerHandler) Journals(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	from, to, err := dates(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Journals(c.Request().Context(), entity.JournalFilter{From: from, To: to,
		Sources: request.CSV[string](c, "source"), Search: c.QueryParam("search"), Page: page, Limit: limit})
	return reply(c, http.StatusOK, out, err, func(l *entity.JournalList) model.JournalListResponse {
		return model.JournalListResponse{List: model.Each(l.Items, model.ToJournalResponse), Page: page, Limit: limit, HasMore: l.HasMore}
	})
}

// @Summary A journal entry
// @Tags Admin Accounting
// @Produce json
// @Param id path string true "ID"
// @Success 200 {object} response.SuccessResponse{data=model.JournalResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/ledger/journals/{id} [get]
func (h *LedgerHandler) Journal(c echo.Context) error {
	out, err := h.uc.Journal(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, out, err, model.ToJournalResponse)
}

// @Summary Post a manual journal
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param body body model.JournalRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.JournalResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/journals [post]
func (h *LedgerHandler) CreateJournal(c echo.Context) error {
	var req model.JournalRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	var dec model.DecimalFields
	in := req.ToInput(&dec)
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.CreateJournal(c.Request().Context(), actor(c), in)
	return reply(c, http.StatusCreated, out, err, model.ToJournalResponse)
}

// @Summary Undo a manual journal with an opposite one dated today
// @Tags Admin Accounting
// @Accept json
// @Produce json
// @Param id path string true "ID"
// @Param body body model.JournalReverseRequest true "Body"
// @Success 201 {object} response.SuccessResponse{data=model.JournalResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/ledger/journals/{id}/reverse [post]
func (h *LedgerHandler) ReverseJournal(c echo.Context) error {
	var req model.JournalReverseRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.ReverseJournal(c.Request().Context(), actor(c), c.Param("id"), req.Reason)
	return reply(c, http.StatusCreated, out, err, model.ToJournalResponse)
}

// @Summary Trial balance
// @Tags Admin Accounting
// @Produce json
// @Param from query string false "From date (yyyy-mm-dd), default the first of the month"
// @Param to query string false "To date (yyyy-mm-dd), default today"
// @Success 200 {object} response.SuccessResponse{data=model.TrialBalanceResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/trial-balance [get]
func (h *LedgerHandler) TrialBalance(c echo.Context) error {
	from, to, err := dates(c)
	if err != nil {
		return err
	}
	out, err := h.uc.TrialBalance(c.Request().Context(), from, to)
	return reply(c, http.StatusOK, out, err, model.ToTrialBalanceResponse)
}

// @Summary Income statement
// @Tags Admin Accounting
// @Produce json
// @Param from query string false "From date (yyyy-mm-dd), default the first of the month"
// @Param to query string false "To date (yyyy-mm-dd), default today"
// @Param of query string false "A branch id, or company for what belongs to no branch; empty for everyone"
// @Success 200 {object} response.SuccessResponse{data=model.IncomeStatementResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/income-statement [get]
func (h *LedgerHandler) IncomeStatement(c echo.Context) error {
	from, to, err := dates(c)
	if err != nil {
		return err
	}
	out, err := h.uc.IncomeStatement(c.Request().Context(), from, to, entity.ProfitOf(c.QueryParam("of")))
	return reply(c, http.StatusOK, out, err, model.ToIncomeStatementResponse)
}

// @Summary Income and cost by month
// @Description The last twelve months, or those since the books began; oldest first.
// @Tags Admin Accounting
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.LedgerMonthResponse}
// @Router /v1/admin/ledger/months [get]
func (h *LedgerHandler) Months(c echo.Context) error {
	out, err := h.uc.Months(c.Request().Context())
	return reply(c, http.StatusOK, &out, err, func(ms *[]entity.LedgerMonth) []model.LedgerMonthResponse {
		return model.ToLedgerMonths(*ms)
	})
}

// @Summary Cash flow statement
// @Tags Admin Accounting
// @Produce json
// @Param from query string false "From date (yyyy-mm-dd), default the first of the month"
// @Param to query string false "To date (yyyy-mm-dd), default today"
// @Success 200 {object} response.SuccessResponse{data=model.LedgerCashFlowResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/cash-flow [get]
func (h *LedgerHandler) CashFlow(c echo.Context) error {
	from, to, err := dates(c)
	if err != nil {
		return err
	}
	out, err := h.uc.CashFlow(c.Request().Context(), from, to)
	return reply(c, http.StatusOK, out, err, model.ToLedgerCashFlowResponse)
}

// @Summary Balance sheet
// @Tags Admin Accounting
// @Produce json
// @Param date query string false "As of (yyyy-mm-dd), default today"
// @Success 200 {object} response.SuccessResponse{data=model.BalanceSheetResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/ledger/balance-sheet [get]
func (h *LedgerHandler) BalanceSheet(c echo.Context) error {
	var dec model.DecimalFields
	date := c.QueryParam("date")
	day := dec.Date("date", &date)
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.BalanceSheet(c.Request().Context(), day)
	return reply(c, http.StatusOK, out, err, model.ToBalanceSheetResponse)
}
