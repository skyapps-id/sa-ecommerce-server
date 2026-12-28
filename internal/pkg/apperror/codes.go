package apperror

import "net/http"

// The UI translates these codes, so never rename one that has shipped.
const (
	InvalidRequest   = "INVALID_REQUEST"
	ValidationFailed = "VALIDATION_FAILED"
	InternalError    = "INTERNAL_ERROR"
	Unauthorized     = "UNAUTHORIZED"
	Forbidden        = "FORBIDDEN"
	NotFound         = "NOT_FOUND"

	// Category
	CategoryNotFound  = "CATEGORY_NOT_FOUND"
	CategorySlugTaken = "CATEGORY_SLUG_TAKEN"
	CategoryInUse     = "CATEGORY_IN_USE"
)

var codeMap = map[string]int{
	InvalidRequest:   http.StatusBadRequest,
	ValidationFailed: http.StatusBadRequest,
	InternalError:    http.StatusInternalServerError,
	Unauthorized:     http.StatusUnauthorized,
	Forbidden:        http.StatusForbidden,
	NotFound:         http.StatusNotFound,

	CategoryNotFound:  http.StatusNotFound,
	CategorySlugTaken: http.StatusConflict,
	CategoryInUse:     http.StatusConflict,
}

// HTTPStatus maps a business code to its HTTP status; unknown codes are 500.
func HTTPStatus(bizCode string) int {
	if code, ok := codeMap[bizCode]; ok {
		return code
	}
	return http.StatusInternalServerError
}
