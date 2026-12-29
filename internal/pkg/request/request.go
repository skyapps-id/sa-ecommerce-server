package request

import (
	"strings"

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

// CSV reads a list query parameter: ?field=a,b. Blank parts are dropped, so an
// empty or missing parameter is an empty list.
func CSV[T ~string](c echo.Context, field string) []T {
	var out []T
	for part := range strings.SplitSeq(c.QueryParam(field), ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, T(part))
		}
	}
	return out
}
