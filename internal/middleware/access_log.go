package middleware

import (
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/logger"
)

func AccessLog(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		start := time.Now()

		err := next(c)

		logger.InfoCtx(c.Request().Context(), "request",
			"method", c.Request().Method,
			"path", c.Request().URL.Path,
			"status", c.Response().Status,
			"duration_ms", time.Since(start).Milliseconds(),
		)

		return err
	}
}
