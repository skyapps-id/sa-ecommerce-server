// Package audit serves the log of changes made from the dashboard (RFC 0021).
package audit

import (
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type AuditHandler struct {
	uc usecase.AuditUsecase
}

func NewAuditHandler(uc usecase.AuditUsecase) *AuditHandler { return &AuditHandler{uc: uc} }

// @Summary Audit log
// @Description What was changed from the dashboard, newest first.
// @Tags Admin Users
// @Produce json
// @Param q query string false "Start of the document's number or name"
// @Param user query []string false "Any of these user ids, comma separated; empty for all" collectionFormat(csv)
// @Param entity query []string false "Any of these entities (product, order, …), comma separated; empty for all" collectionFormat(csv)
// @Param from query string false "First day (YYYY-MM-DD, WIB)"
// @Param to query string false "Last day (YYYY-MM-DD, WIB)"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.AuditLogListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 403 {object} response.ErrorResponse "FORBIDDEN"
// @Router /v1/admin/audit-logs [get]
func (h *AuditHandler) List(c echo.Context) error {
	page, limit := response.ParsePagination(c)
	f := entity.AuditFilter{Query: c.QueryParam("q"), Users: request.CSV[string](c, "user"), Entities: request.CSV[string](c, "entity"),
		Page: page, Limit: limit}
	var err error
	if f.From, err = day(c, "from", 0); err != nil {
		return err
	}
	if f.To, err = day(c, "to", 1); err != nil {
		return err
	}
	rows, more, err := h.uc.List(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAuditLogListResponse(rows, page, limit, more))
}

// day is the start of a day in Jakarta, plus some days; nil when not given.
func day(c echo.Context, field string, plus int) (*time.Time, error) {
	v := c.QueryParam(field)
	if v == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(time.DateOnly, v, clock.Jakarta)
	if err != nil {
		return nil, apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: "YYYY-MM-DD"})
	}
	t = t.AddDate(0, 0, plus)
	return &t, nil
}
