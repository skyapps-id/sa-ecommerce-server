// Package user serves dashboard users and roles (RFC 0021).
package user

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type UserHandler struct {
	uc usecase.UserUsecase
}

func NewUserHandler(uc usecase.UserUsecase) *UserHandler { return &UserHandler{uc: uc} }

func actor(c echo.Context) string { return middleware.AdminFrom(c).Subject.ID }

// @Summary List dashboard users
// @Description Active ones first, by name.
// @Tags Admin Users
// @Produce json
// @Param q query string false "Name or email"
// @Param role query []string false "Any of these role ids, comma separated; empty for all" collectionFormat(csv)
// @Param active query string false "true or false; empty for both" Enums(true, false)
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.UserListResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/users [get]
func (h *UserHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	f := entity.AdminFilter{Query: c.QueryParam("q"), Roles: request.CSV[string](c, "role"), Page: page, Limit: limit}
	if v := c.QueryParam("active"); v == "true" || v == "false" {
		on := v == "true"
		f.Active = &on
	}
	rows, more, err := h.uc.List(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToUserListResponse(rows, page, limit, more))
}

// @Summary One dashboard user
// @Tags Admin Users
// @Produce json
// @Param id path string true "User id"
// @Success 200 {object} response.SuccessResponse{data=model.UserResponse}
// @Failure 404 {object} response.ErrorResponse "USER_NOT_FOUND"
// @Router /v1/admin/users/{id} [get]
func (h *UserHandler) Get(c echo.Context) error {
	a, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToUserResponse(a))
}

// @Summary Add a dashboard user
// @Tags Admin Users
// @Accept json
// @Produce json
// @Param body body model.CreateUserRequest true "User"
// @Success 201 {object} response.SuccessResponse{data=model.UserResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 403 {object} response.ErrorResponse "PRIVILEGE_TOO_HIGH"
// @Failure 404 {object} response.ErrorResponse "ROLE_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "EMAIL_TAKEN"
// @Router /v1/admin/users [post]
func (h *UserHandler) Create(c echo.Context) error {
	var req model.CreateUserRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	a, err := h.uc.Create(c.Request().Context(), actor(c), usecase.UserInput{Name: req.Name, Email: req.Email, RoleID: req.RoleID,
		IsActive: req.IsActive, Password: req.Password, AllBranches: req.AllBranches, BranchIDs: req.BranchIDs})
	if err != nil {
		return err
	}
	return response.Created(c, model.ToUserResponse(a))
}

// @Summary Change a dashboard user
// @Description Switching one off signs them out everywhere. Nobody changes their own role or branches, or switches themselves off.
// @Tags Admin Users
// @Accept json
// @Produce json
// @Param id path string true "User id"
// @Param body body model.UserRequest true "User"
// @Success 200 {object} response.SuccessResponse{data=model.UserResponse}
// @Failure 403 {object} response.ErrorResponse "PRIVILEGE_TOO_HIGH"
// @Failure 404 {object} response.ErrorResponse "USER_NOT_FOUND, ROLE_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "EMAIL_TAKEN, OWN_ACCOUNT"
// @Router /v1/admin/users/{id} [put]
func (h *UserHandler) Update(c echo.Context) error {
	var req model.UserRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	a, err := h.uc.Update(c.Request().Context(), actor(c), c.Param("id"),
		usecase.UserInput{Name: req.Name, Email: req.Email, RoleID: req.RoleID, IsActive: req.IsActive,
			AllBranches: req.AllBranches, BranchIDs: req.BranchIDs})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToUserResponse(a))
}

// @Summary Give a user a new password
// @Description Signs them out everywhere. Change your own at /v1/admin/auth/password.
// @Tags Admin Users
// @Accept json
// @Produce json
// @Param id path string true "User id"
// @Param body body model.SetPasswordRequest true "Password"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 403 {object} response.ErrorResponse "PRIVILEGE_TOO_HIGH"
// @Failure 404 {object} response.ErrorResponse "USER_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "OWN_ACCOUNT"
// @Router /v1/admin/users/{id}/password [put]
func (h *UserHandler) SetPassword(c echo.Context) error {
	var req model.SetPasswordRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SetPassword(c.Request().Context(), actor(c), c.Param("id"), req.Password); err != nil {
		return err
	}
	return response.OKMessage(c, "saved")
}
