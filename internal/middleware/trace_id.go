package middleware

import (
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/logger"
)

const TraceIDHeader = "X-Trace-ID"

func TraceID(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		traceID := c.Request().Header.Get(TraceIDHeader)
		if traceID == "" {
			traceID = uuid.NewString()
		}
		c.Response().Header().Set(TraceIDHeader, traceID)

		ctx := logger.WithTraceID(c.Request().Context(), traceID)
		c.SetRequest(c.Request().WithContext(ctx))

		return next(c)
	}
}
