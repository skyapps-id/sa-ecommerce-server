// Package cash serves cash & bank accounts (RFC 0012 §1–2).
package cash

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

type CashHandler struct {
	uc usecase.CashUsecase
}

func NewCashHandler(uc usecase.CashUsecase) *CashHandler { return &CashHandler{uc: uc} }

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// @Summary Cash & bank accounts
// @Tags Admin Cash
// @Produce json
// @Param active query bool false "Only active accounts, to pay from: also the ones every branch shares"
// @Success 200 {object} response.SuccessResponse{data=[]model.CashAccountResponse}
// @Router /v1/admin/cash-accounts [get]
func (h *CashHandler) List(c echo.Context) error {
	out, err := h.uc.Accounts(c.Request().Context(), c.QueryParam("active") == "true")
	if err != nil {
		return err
	}
	list := model.ToCashAccountsResponse(out)
	a := middleware.AdminFrom(c).Subject
	for i := range list {
		// They pick an account to pay from, no more (RFC 0021 R6). The same goes
		// for an account their branch only shares.
		if !a.Can(entity.PermCashView) || list[i].BranchID == "" && !a.AllBranches {
			list[i].Balance = ""
		}
	}
	return response.OK(c, list)
}

func (h *CashHandler) save(c echo.Context, id string, status int) error {
	var req model.CashAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	in, err := req.ToEntity()
	if err != nil {
		return err
	}
	out, err := h.uc.SaveAccount(c.Request().Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToCashAccountResponse(out)})
}

// @Summary Create a cash or bank account
// @Description The opening balance becomes the account's first entry.
// @Tags Admin Cash
// @Accept json
// @Produce json
// @Param body body model.CashAccountRequest true "Account"
// @Success 201 {object} response.SuccessResponse{data=model.CashAccountResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/cash-accounts [post]
func (h *CashHandler) Create(c echo.Context) error { return h.save(c, "", http.StatusCreated) }

// @Summary Edit a cash or bank account
// @Description The type cannot change once the account has entries; the balance never changes here.
// @Tags Admin Cash
// @Accept json
// @Produce json
// @Param id path string true "Account ID"
// @Param body body model.CashAccountRequest true "Account"
// @Success 200 {object} response.SuccessResponse{data=model.CashAccountResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/cash-accounts/{id} [put]
func (h *CashHandler) Update(c echo.Context) error { return h.save(c, c.Param("id"), http.StatusOK) }

// @Summary Switch an account on or off
// @Description Only an account holding 0 can be switched off.
// @Tags Admin Cash
// @Accept json
// @Produce json
// @Param id path string true "Account ID"
// @Param body body model.ActiveRequest true "Active"
// @Success 200 {object} response.SuccessResponse{data=model.CashAccountResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/cash-accounts/{id}/active [put]
func (h *CashHandler) SetActive(c echo.Context) error {
	var req model.ActiveRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.SetAccountActive(c.Request().Context(), c.Param("id"), req.IsActive)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCashAccountResponse(out))
}

// @Summary Cash book of an account
// @Description Entries newest first, each with the balance after it.
// @Tags Admin Cash
// @Produce json
// @Param id path string true "Account ID"
// @Param from query string false "From date (yyyy-mm-dd)"
// @Param to query string false "To date (yyyy-mm-dd)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 50, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.CashEntryListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/cash-accounts/{id}/entries [get]
func (h *CashHandler) Entries(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	if c.QueryParam("limit") == "" {
		limit = 50
	}
	var dec model.DecimalFields
	from, to := c.QueryParam("from"), c.QueryParam("to")
	f := entity.CashEntryFilter{AccountID: c.Param("id"), From: dec.Date("from", &from), To: dec.Date("to", &to),
		Page: page, Limit: limit}
	if err := dec.Err(); err != nil {
		return err
	}
	out, err := h.uc.Entries(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToCashEntryListResponse(out, f.Page, limit))
}
