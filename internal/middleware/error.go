package middleware

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/response"
)

// ErrorHandler writes every error as {"error":{code,message,details}}.
func ErrorHandler(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		err := next(c)
		if err == nil {
			return nil
		}

		var appErr *apperror.AppError
		if errors.As(err, &appErr) {
			logger.ErrorCtx(c.Request().Context(), "request error",
				"method", c.Request().Method,
				"path", c.Request().URL.Path,
				"code", appErr.BizCode,
				"message", appErr.Message,
			)
			if wait := appErr.Details["retry_after"]; wait != "" {
				c.Response().Header().Set("Retry-After", wait)
			}
			return writeError(c, appErr.HTTPCode, appErr.BizCode, appErr.Message, appErr.Details)
		}

		var httpErr *echo.HTTPError
		if errors.As(err, &httpErr) {
			code := apperror.InvalidRequest
			switch httpErr.Code {
			case http.StatusNotFound, http.StatusMethodNotAllowed:
				code = apperror.NotFound
			case http.StatusUnauthorized:
				code = apperror.Unauthorized
			case http.StatusForbidden:
				code = apperror.Forbidden
			}
			return writeError(c, httpErr.Code, code, fmt.Sprint(httpErr.Message), nil)
		}

		logger.ErrorCtx(c.Request().Context(), "unhandled error",
			"method", c.Request().Method,
			"path", c.Request().URL.Path,
			"error", err,
		)
		return writeError(c, http.StatusInternalServerError, apperror.InternalError, "internal server error", nil)
	}
}

func writeError(c echo.Context, status int, code, message string, details map[string]string) error {
	if c.Response().Committed {
		return nil
	}
	return c.JSON(status, response.ErrorResponse{
		Error: response.ErrorBody{Code: code, Message: message, Details: details},
	})
}
