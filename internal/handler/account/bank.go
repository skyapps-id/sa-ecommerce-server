package account

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Banks a refund can go to
// @Tags Catalog
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.BankResponse}
// @Router /v1/banks [get]
func (h *AccountHandler) Banks(c echo.Context) error {
	out := make([]model.BankResponse, len(entity.Banks))
	for i, b := range entity.Banks {
		out[i] = model.BankResponse{Code: b.Code, Name: b.Name}
	}
	return response.OK(c, out)
}

// @Summary My bank accounts
// @Description Where refunds go; the default first.
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.SuccessResponse{data=[]model.BankAccountResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/account/bank-accounts [get]
func (h *AccountHandler) ListBankAccounts(c echo.Context) error {
	list, err := h.uc.ListBankAccounts(c.Request().Context(), middleware.CustomerFrom(c).Subject.ID)
	if err != nil {
		return err
	}
	out := make([]model.BankAccountResponse, len(list))
	for i := range list {
		out[i] = model.ToBankAccountResponse(&list[i])
	}
	return response.OK(c, out)
}

// @Summary Add a bank account
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body model.SaveBankAccountRequest true "The account"
// @Success 201 {object} response.SuccessResponse{data=model.BankAccountResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 409 {object} response.ErrorResponse "BANK_ACCOUNT_EXISTS or BANK_ACCOUNT_LIMIT_REACHED"
// @Router /v1/account/bank-accounts [post]
func (h *AccountHandler) CreateBankAccount(c echo.Context) error {
	a, err := h.saveBankAccount(c, "")
	if err != nil {
		return err
	}
	return response.Created(c, model.ToBankAccountResponse(a))
}

// @Summary Change a bank account
// @Description Orders that already use it keep what it was.
// @Tags Account
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Bank account ID"
// @Param body body model.SaveBankAccountRequest true "The account"
// @Success 200 {object} response.SuccessResponse{data=model.BankAccountResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "BANK_ACCOUNT_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "BANK_ACCOUNT_EXISTS"
// @Router /v1/account/bank-accounts/{id} [put]
func (h *AccountHandler) UpdateBankAccount(c echo.Context) error {
	a, err := h.saveBankAccount(c, c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBankAccountResponse(a))
}

func (h *AccountHandler) saveBankAccount(c echo.Context, id string) (*entity.BankAccount, error) {
	var req model.SaveBankAccountRequest
	if err := request.Bind(c, &req); err != nil {
		return nil, err
	}
	return h.uc.SaveBankAccount(c.Request().Context(), middleware.CustomerFrom(c).Subject.ID, entity.BankAccount{ID: id,
		BankCode: req.BankCode, AccountNumber: req.AccountNumber, AccountHolder: req.AccountHolder, IsDefault: req.IsDefault})
}

// @Summary Delete a bank account
// @Tags Account
// @Produce json
// @Security BearerAuth
// @Param id path string true "Bank account ID"
// @Success 200 {object} response.SuccessResponse
// @Failure 404 {object} response.ErrorResponse "BANK_ACCOUNT_NOT_FOUND"
// @Router /v1/account/bank-accounts/{id} [delete]
func (h *AccountHandler) DeleteBankAccount(c echo.Context) error {
	if err := h.uc.DeleteBankAccount(c.Request().Context(), middleware.CustomerFrom(c).Subject.ID, c.Param("id")); err != nil {
		return err
	}
	return response.OK(c, nil)
}
