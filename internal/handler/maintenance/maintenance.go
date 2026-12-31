// Package maintenance serves backups and the deletion of data (RFC 0025).
package maintenance

import (
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type MaintenanceHandler struct{ uc usecase.MaintenanceUsecase }

func NewMaintenanceHandler(uc usecase.MaintenanceUsecase) *MaintenanceHandler {
	return &MaintenanceHandler{uc: uc}
}

func actor(c echo.Context) usecase.DataActor {
	a := middleware.AdminFrom(c)
	return usecase.DataActor{ID: a.Subject.ID, Name: a.Subject.Name, SessionID: a.Session.ID, IP: c.RealIP(),
		UserAgent: c.Request().UserAgent()}
}

func accepted(c echo.Context, j *entity.DataJob) error {
	return c.JSON(http.StatusAccepted, response.SuccessResponse{Data: model.ToDataJobResponse(j)})
}

// @Summary Backups, newest first, and the last job
// @Description Owner only. Ask again while job.status is running.
// @Tags Admin Data
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.BackupListResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/data/backups [get]
func (h *MaintenanceHandler) Backups(c echo.Context) error {
	list, err := h.uc.Backups(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBackupListResponse(list, h.uc.KeepDaily(), h.uc.Job(), h.uc.Copies()))
}

// @Summary Make a backup
// @Description Owner only. Goes on after the answer.
// @Tags Admin Data
// @Produce json
// @Success 202 {object} response.SuccessResponse{data=model.DataJobResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Failure 409 {object} response.ErrorResponse "DATA_BUSY"
// @Router /v1/admin/data/backups [post]
func (h *MaintenanceHandler) Backup(c echo.Context) error {
	j, err := h.uc.StartBackup(c.Request().Context(), actor(c))
	if err != nil {
		return err
	}
	return accepted(c, j)
}

// @Summary Download a backup
// @Description Owner only, and logged: the file holds all of the store's data.
// @Tags Admin Data
// @Produce octet-stream
// @Param name path string true "File name"
// @Success 200 {file} binary
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Failure 404 {object} response.ErrorResponse "BACKUP_NOT_FOUND"
// @Router /v1/admin/data/backups/{name}/file [get]
func (h *MaintenanceHandler) Download(c echo.Context) error {
	f, b, err := h.uc.OpenBackup(c.Request().Context(), actor(c), c.Param("name"))
	if err != nil {
		return err
	}
	defer f.Close()
	head := c.Response().Header()
	head.Set(echo.HeaderContentType, echo.MIMEOctetStream)
	head.Set(echo.HeaderContentDisposition, fmt.Sprintf("attachment; filename=%q", b.Name))
	head.Set(echo.HeaderCacheControl, "no-store")
	http.ServeContent(c.Response(), c.Request(), b.Name, b.CreatedAt, f)
	return nil
}

// @Summary Delete a backup
// @Description Owner only. Its copy in object storage goes too.
// @Tags Admin Data
// @Produce json
// @Param name path string true "File name"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Failure 404 {object} response.ErrorResponse "BACKUP_NOT_FOUND"
// @Router /v1/admin/data/backups/{name} [delete]
func (h *MaintenanceHandler) Delete(c echo.Context) error {
	if err := h.uc.DeleteBackup(c.Request().Context(), c.Param("name")); err != nil {
		return err
	}
	return response.OKMessage(c, "backup deleted")
}

// @Summary What a purge would delete
// @Description Owner only.
// @Tags Admin Data
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.PurgePreviewResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/data/purge [get]
func (h *MaintenanceHandler) Preview(c echo.Context) error {
	p, err := h.uc.PreviewPurge(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPurgePreviewResponse(p))
}

// @Summary Delete all transactions, or everything
// @Description Owner only. Goes on after the answer: a backup first, then all or nothing is deleted.
// @Tags Admin Data
// @Accept json
// @Produce json
// @Param body body model.PurgeRequest true "What to delete, confirmed"
// @Success 202 {object} response.SuccessResponse{data=model.DataJobResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: password or store_name"
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Failure 409 {object} response.ErrorResponse "DATA_BUSY"
// @Failure 429 {object} response.ErrorResponse "Too many wrong passwords"
// @Router /v1/admin/data/purge [post]
func (h *MaintenanceHandler) Purge(c echo.Context) error {
	var req model.PurgeRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	j, err := h.uc.StartPurge(c.Request().Context(), actor(c), usecase.PurgeInput{
		PurgeOptions: entity.PurgeOptions{Scope: entity.PurgeScope(req.Scope), KeepStock: req.KeepStock, KeepCash: req.KeepCash,
			ResetNumbers: req.ResetNumbers},
		Password: req.Password, StoreName: req.StoreName})
	if err != nil {
		return err
	}
	return accepted(c, j)
}

// @Summary Move images to where new ones go
// @Description Owner only. Goes on after the answer; the progress is in job.images of the list of backups. The old files stay.
// @Tags Admin Data
// @Produce json
// @Success 202 {object} response.SuccessResponse{data=model.DataJobResponse}
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Failure 409 {object} response.ErrorResponse "DATA_BUSY"
// @Router /v1/admin/data/images/move [post]
func (h *MaintenanceHandler) MoveImages(c echo.Context) error {
	j, err := h.uc.StartMoveImages(c.Request().Context(), actor(c))
	if err != nil {
		return err
	}
	return accepted(c, j)
}
