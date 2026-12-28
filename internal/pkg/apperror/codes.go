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

	// Product
	ProductNotFound    = "PRODUCT_NOT_FOUND"
	ProductSlugTaken   = "PRODUCT_SLUG_TAKEN"
	ProductInUse       = "PRODUCT_IN_USE"
	VariantNotFound    = "VARIANT_NOT_FOUND"
	VariantSKUTaken    = "VARIANT_SKU_TAKEN"
	VariantInUse       = "VARIANT_IN_USE"
	StockBelowReserved = "STOCK_BELOW_RESERVED"

	// Media
	ImageInvalid = "IMAGE_INVALID"

	// Auth & account (RFC 0006)
	InvalidCredentials  = "INVALID_CREDENTIALS"
	EmailTaken          = "EMAIL_TAKEN"
	TooManyAttempts     = "TOO_MANY_ATTEMPTS"
	AddressNotFound     = "ADDRESS_NOT_FOUND"
	AddressLimitReached = "ADDRESS_LIMIT_REACHED"

	// Regions (RFC 0007)
	RegionNotFound = "REGION_NOT_FOUND"

	// Cart (RFC 0004 §3)
	OutOfStock = "OUT_OF_STOCK"
	CartFull   = "CART_FULL"

	// Banners (RFC 0008)
	BannerNotFound     = "BANNER_NOT_FOUND"
	BannerLimitReached = "BANNER_LIMIT_REACHED"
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

	ProductNotFound:    http.StatusNotFound,
	ProductSlugTaken:   http.StatusConflict,
	ProductInUse:       http.StatusConflict,
	VariantNotFound:    http.StatusNotFound,
	VariantSKUTaken:    http.StatusConflict,
	VariantInUse:       http.StatusConflict,
	StockBelowReserved: http.StatusConflict,

	ImageInvalid: http.StatusBadRequest,

	InvalidCredentials:  http.StatusUnauthorized,
	EmailTaken:          http.StatusConflict,
	TooManyAttempts:     http.StatusTooManyRequests,
	AddressNotFound:     http.StatusNotFound,
	AddressLimitReached: http.StatusConflict,

	RegionNotFound: http.StatusNotFound,

	OutOfStock: http.StatusConflict,
	CartFull:   http.StatusConflict,

	BannerNotFound:     http.StatusNotFound,
	BannerLimitReached: http.StatusConflict,
}

// HTTPStatus maps a business code to its HTTP status; unknown codes are 500.
func HTTPStatus(bizCode string) int {
	if code, ok := codeMap[bizCode]; ok {
		return code
	}
	return http.StatusInternalServerError
}
