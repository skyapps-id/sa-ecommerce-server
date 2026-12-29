package report

import (
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

func period(c echo.Context) (from, to *time.Time, err error) {
	var dec model.DecimalFields
	f, t := c.QueryParam("from"), c.QueryParam("to")
	from, to = dec.Date("from", &f), dec.Date("to", &t)
	return from, to, dec.Err()
}

func reply[E, R any](c echo.Context, e *E, err error, f func(*E) R) error {
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return response.OK(c, f(e))
}

// @Summary Profit and loss
// @Description Orders paid in the period (WIB) and not cancelled, their cost, other income and expenses, next to the period of the same length before (RFC 0014 §1).
// @Tags Admin Reports
// @Produce json
// @Param from query string false "First date, yyyy-mm-dd (default: the 1st of this month)"
// @Param to query string false "Last date, yyyy-mm-dd (default today); at most 366 days"
// @Success 200 {object} response.SuccessResponse{data=model.ProfitReportResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: from, to"
// @Router /v1/admin/reports/profit [get]
func (h *ReportHandler) Profit(c echo.Context) error {
	from, to, err := period(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Profit(c.Request().Context(), from, to)
	return reply(c, out, err, model.ToProfitReportResponse)
}

// @Summary Purchases per supplier
// @Description Posted purchases and returns by document date.
// @Tags Admin Reports
// @Produce json
// @Param from query string false "First date, yyyy-mm-dd (default: the 1st of this month)"
// @Param to query string false "Last date, yyyy-mm-dd (default today); at most 366 days"
// @Success 200 {object} response.SuccessResponse{data=model.PurchaseReportResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: from, to"
// @Router /v1/admin/reports/purchases [get]
func (h *ReportHandler) Purchases(c echo.Context) error {
	from, to, err := period(c)
	if err != nil {
		return err
	}
	out, err := h.uc.Purchases(c.Request().Context(), from, to)
	return reply(c, out, err, model.ToPurchaseReportResponse)
}

// @Summary Payment gateway fees per method
// @Description Fees of the payouts received in the period; a payout with several methods shares its fee by amount.
// @Tags Admin Reports
// @Produce json
// @Param from query string false "First date, yyyy-mm-dd (default: the 1st of this month)"
// @Param to query string false "Last date, yyyy-mm-dd (default today); at most 366 days"
// @Success 200 {object} response.SuccessResponse{data=model.GatewayFeeReportResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED: from, to"
// @Router /v1/admin/reports/gateway-fees [get]
func (h *ReportHandler) GatewayFees(c echo.Context) error {
	from, to, err := period(c)
	if err != nil {
		return err
	}
	out, err := h.uc.GatewayFees(c.Request().Context(), from, to)
	return reply(c, out, err, model.ToGatewayFeeReportResponse)
}

// @Summary Stock value now
// @Description Stock on hand at cost, per warehouse and per category.
// @Tags Admin Reports
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.StockValueReportResponse}
// @Router /v1/admin/reports/stock-value [get]
func (h *ReportHandler) StockValue(c echo.Context) error {
	out, err := h.uc.StockValue(c.Request().Context())
	return reply(c, out, err, model.ToStockValueReportResponse)
}

// @Summary Supplier debt by age
// @Description Unpaid purchases today, by days overdue.
// @Tags Admin Reports
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.PayableAgingReportResponse}
// @Router /v1/admin/reports/payable-aging [get]
func (h *ReportHandler) PayableAging(c echo.Context) error {
	out, err := h.uc.PayableAging(c.Request().Context())
	return reply(c, out, err, model.ToPayableAgingReportResponse)
}
