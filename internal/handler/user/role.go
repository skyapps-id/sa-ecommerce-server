package user

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary List roles
// @Description The built-in ones first.
// @Tags Admin Users
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.RoleResponse}
// @Router /v1/admin/roles [get]
func (h *UserHandler) Roles(c echo.Context) error {
	rows, err := h.uc.Roles(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToRoleResponses(rows))
}

// @Summary One role
// @Tags Admin Users
// @Produce json
// @Param id path string true "Role id"
// @Success 200 {object} response.SuccessResponse{data=model.RoleResponse}
// @Failure 404 {object} response.ErrorResponse "ROLE_NOT_FOUND"
// @Router /v1/admin/roles/{id} [get]
func (h *UserHandler) Role(c echo.Context) error {
	r, err := h.uc.Role(c.Request().Context(), c.Param("id"))
	return reply(c, http.StatusOK, r, err)
}

func reply(c echo.Context, status int, r *entity.Role, err error) error {
	if err != nil {
		return err
	}
	return c.JSON(status, response.SuccessResponse{Data: model.ToRoleResponse(r)})
}

// @Summary Add a role
// @Tags Admin Users
// @Accept json
// @Produce json
// @Param body body model.RoleRequest true "Role"
// @Success 201 {object} response.SuccessResponse{data=model.RoleResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 403 {object} response.ErrorResponse "PRIVILEGE_TOO_HIGH"
// @Failure 409 {object} response.ErrorResponse "ROLE_NAME_TAKEN"
// @Router /v1/admin/roles [post]
func (h *UserHandler) CreateRole(c echo.Context) error {
	var req model.RoleRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	r, err := h.uc.CreateRole(c.Request().Context(), actor(c), req.Name, req.Permissions)
	return reply(c, http.StatusCreated, r, err)
}

// @Summary Change a role
// @Description Applies at once, without signing in again.
// @Tags Admin Users
// @Accept json
// @Produce json
// @Param id path string true "Role id"
// @Param body body model.RoleRequest true "Role"
// @Success 200 {object} response.SuccessResponse{data=model.RoleResponse}
// @Failure 403 {object} response.ErrorResponse "PRIVILEGE_TOO_HIGH"
// @Failure 404 {object} response.ErrorResponse "ROLE_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ROLE_LOCKED, ROLE_NAME_TAKEN"
// @Router /v1/admin/roles/{id} [put]
func (h *UserHandler) UpdateRole(c echo.Context) error {
	var req model.RoleRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	r, err := h.uc.UpdateRole(c.Request().Context(), actor(c), c.Param("id"), req.Name, req.Permissions)
	return reply(c, http.StatusOK, r, err)
}

// @Summary Delete a role
// @Tags Admin Users
// @Produce json
// @Param id path string true "Role id"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse "ROLE_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "ROLE_LOCKED, ROLE_IN_USE"
// @Router /v1/admin/roles/{id} [delete]
func (h *UserHandler) DeleteRole(c echo.Context) error {
	if err := h.uc.DeleteRole(c.Request().Context(), actor(c), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "deleted")
}

// @Summary What a role can allow
// @Description In display order. A permission is saved together with what it needs.
// @Tags Admin Users
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.PermissionResponse}
// @Router /v1/admin/permissions [get]
func (h *UserHandler) Permissions(c echo.Context) error {
	return response.OK(c, model.ToPermissionResponses(entity.Permissions))
}
