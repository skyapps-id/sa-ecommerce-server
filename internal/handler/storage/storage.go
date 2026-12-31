// Package storage serves the dashboard's object storage settings (RFC 0026).
package storage

import (
	"context"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type StorageHandler struct {
	uc usecase.StorageUsecase
	// data is nil without a backup folder.
	data usecase.MaintenanceUsecase
}

func NewStorageHandler(uc usecase.StorageUsecase, data usecase.MaintenanceUsecase) *StorageHandler {
	return &StorageHandler{uc: uc, data: data}
}

// changed brings the copies of backups up to date with new settings.
func (h *StorageHandler) changed(c echo.Context) {
	if h.data != nil {
		go h.data.CopyBackups(context.WithoutCancel(c.Request().Context()))
	}
}

func (h *StorageHandler) list(c echo.Context) error {
	return response.OK(c, model.ToProviderListResponse(h.uc.CanStoreKeys(), h.uc.States()))
}

// @Summary Object storage accounts
// @Description Owner only. What each needs, whether it is connected and what it holds. Secrets are never returned, only a hint of them.
// @Tags Admin Storage
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/storage/providers [get]
func (h *StorageHandler) List(c echo.Context) error { return h.list(c) }

// @Summary Connect an object storage account or change it
// @Description Owner only. The account is checked first, with a small file in each bucket. details.connection of STORAGE_REFUSED says what was wrong; empty when there was no answer.
// @Tags Admin Storage
// @Accept json
// @Produce json
// @Param provider path string true "Provider" Enums(s3, gcs, wasabi, r2, s3compatible)
// @Param body body model.ProviderRequest true "Fields"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "SETTINGS_SECRET_MISSING"
// @Failure 422 {object} response.ErrorResponse "STORAGE_REFUSED"
// @Router /v1/admin/storage/providers/{provider} [put]
func (h *StorageHandler) Save(c echo.Context) error {
	var req model.ProviderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.Save(c.Request().Context(), c.Param("provider"), req.Entity()); err != nil {
		return err
	}
	h.changed(c)
	return h.list(c)
}

// @Summary Disconnect an object storage account
// @Description Owner only. Forgets its keys; the files stay there. Refused while it is in use.
// @Tags Admin Storage
// @Produce json
// @Param provider path string true "Provider"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderListResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse "PROVIDER_IN_USE"
// @Router /v1/admin/storage/providers/{provider} [delete]
func (h *StorageHandler) Disconnect(c echo.Context) error {
	if err := h.uc.Disconnect(c.Request().Context(), c.Param("provider")); err != nil {
		return err
	}
	return h.list(c)
}

// @Summary Test an object storage account
// @Description Owner only. Writes, reads and deletes a small file in each bucket. Saves nothing.
// @Tags Admin Storage
// @Accept json
// @Produce json
// @Param provider path string true "Provider"
// @Param body body model.ProviderRequest true "Fields"
// @Success 200 {object} response.SuccessResponse{data=model.ProviderTestResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/storage/providers/{provider}/test [post]
func (h *StorageHandler) Test(c echo.Context) error {
	var req model.ProviderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	t, err := h.uc.Test(c.Request().Context(), c.Param("provider"), req.Entity())
	if err != nil {
		return err
	}
	return response.OK(c, model.ProviderTestResponse{OK: t.OK, Reason: t.Reason})
}

// @Summary Where images and copies of backups go
// @Description Owner only.
// @Tags Admin Storage
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.StorageRoutes}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/storage/routes [get]
func (h *StorageHandler) Routes(c echo.Context) error {
	return response.OK(c, model.StorageRoutes(h.uc.StorageRoutes()))
}

// @Summary Choose where images and copies of backups go
// @Description Owner only. Applies to new images at once; older ones stay where they are until they are moved. Backups are copied right away.
// @Tags Admin Storage
// @Accept json
// @Produce json
// @Param body body model.StorageRoutes true "Routes"
// @Success 200 {object} response.SuccessResponse{data=model.StorageRoutes}
// @Failure 400 {object} response.ErrorResponse
// @Failure 422 {object} response.ErrorResponse "STORAGE_REFUSED"
// @Router /v1/admin/storage/routes [put]
func (h *StorageHandler) SaveRoutes(c echo.Context) error {
	var req model.StorageRoutes
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SaveStorageRoutes(c.Request().Context(), entity.StorageRoutes(req)); err != nil {
		return err
	}
	h.changed(c)
	return h.Routes(c)
}
