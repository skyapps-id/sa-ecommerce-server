// Package report serves the admin dashboard's figures.
package report

import (
	"strconv"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type ReportHandler struct {
	uc usecase.ReportUsecase
}

func NewReportHandler(uc usecase.ReportUsecase) *ReportHandler {
	return &ReportHandler{uc: uc}
}

// @Summary Sales report (admin dashboard)
// @Description Sales over the last days, today included. An order counts on the day it was paid (WIB) while it is paid and not cancelled; revenue is what shoppers paid, shipping included.
// @Tags Admin Reports
// @Produce json
// @Param days query int false "Period in days (default 7)" Enums(7,30,90)
// @Success 200 {object} response.SuccessResponse{data=model.SalesReportResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: days"
// @Router /v1/admin/reports/sales [get]
func (h *ReportHandler) Sales(c echo.Context) error {
	days := 7
	if v := c.QueryParam("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = -1
		}
		days = n
	}
	out, err := h.uc.Sales(c.Request().Context(), days)
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return response.OK(c, model.ToSalesReportResponse(out))
}
