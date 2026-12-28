package health

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary Liveness probe
// @Description Does not touch the database.
// @Tags Health
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Router /health [get]
func (h *HealthHandler) Check(c echo.Context) error {
	return response.OKMessage(c, "ok")
}
