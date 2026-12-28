package request

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/pkg/apperror"
	pkgValidator "sa-ecommerce/server/internal/pkg/validator"
)

// Bind decodes the request into req and validates it.
func Bind(c echo.Context, req any) error {
	if err := c.Bind(req); err != nil {
		return apperror.New(apperror.InvalidRequest, "invalid request body")
	}
	if err := pkgValidator.Validate(req); err != nil {
		return apperror.New(apperror.ValidationFailed, "validation failed").
			WithDetails(pkgValidator.FormatErrors(err))
	}
	return nil
}
