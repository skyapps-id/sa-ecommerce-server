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
	// AddressPinRequired: a saved address has no map pin and cannot be shipped to yet.
	AddressPinRequired = "ADDRESS_PIN_REQUIRED"

	// Regions (RFC 0007)
	RegionNotFound = "REGION_NOT_FOUND"

	// Cart (RFC 0004 §3)
	OutOfStock = "OUT_OF_STOCK"
	CartFull   = "CART_FULL"

	// Banners (RFC 0008)
	BannerNotFound     = "BANNER_NOT_FOUND"
	BannerLimitReached = "BANNER_LIMIT_REACHED"

	// Checkout & orders (RFC 0004 §4–5)
	CartEmpty               = "CART_EMPTY"
	CartNotReady            = "CART_NOT_READY"
	PriceChanged            = "PRICE_CHANGED"
	ShippingUnavailable     = "SHIPPING_UNAVAILABLE"
	OrderNotFound           = "ORDER_NOT_FOUND"
	OrderInvalidTransition  = "ORDER_INVALID_TRANSITION"
	OrderExpired            = "ORDER_EXPIRED"
	IdempotencyConflict     = "IDEMPOTENCY_CONFLICT"
	PaymentUnavailable      = "PAYMENT_UNAVAILABLE"
	PaymentSignatureInvalid = "PAYMENT_SIGNATURE_INVALID"
	PaymentAmountMismatch   = "PAYMENT_AMOUNT_MISMATCH"

	// Flash sales (RFC 0009)
	FlashSaleNotFound = "FLASH_SALE_NOT_FOUND"
	// FlashSaleOverlap: another active session shares part of the schedule.
	FlashSaleOverlap = "FLASH_SALE_OVERLAP"
	// FlashSaleLocked: the change touches what a started session fixes.
	FlashSaleLocked = "FLASH_SALE_LOCKED"
	// FlashSaleInUse: the session has orders; switch it off instead.
	FlashSaleInUse = "FLASH_SALE_IN_USE"
	// FlashSaleSoldOut: the quota ran out while the order was being placed.
	FlashSaleSoldOut = "FLASH_SALE_SOLD_OUT"
	// FlashSaleLimitExceeded: more than the quota left or the per-customer limit.
	FlashSaleLimitExceeded = "FLASH_SALE_LIMIT_EXCEEDED"
	// FlashSaleLoginRequired: an item with a per-customer limit needs a signed-in shopper.
	FlashSaleLoginRequired = "FLASH_SALE_LOGIN_REQUIRED"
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
	AddressPinRequired:  http.StatusUnprocessableEntity,

	RegionNotFound: http.StatusNotFound,

	OutOfStock: http.StatusConflict,
	CartFull:   http.StatusConflict,

	BannerNotFound:     http.StatusNotFound,
	BannerLimitReached: http.StatusConflict,

	CartEmpty:               http.StatusConflict,
	CartNotReady:            http.StatusConflict,
	PriceChanged:            http.StatusConflict,
	ShippingUnavailable:     http.StatusConflict,
	OrderNotFound:           http.StatusNotFound,
	OrderInvalidTransition:  http.StatusConflict,
	OrderExpired:            http.StatusConflict,
	IdempotencyConflict:     http.StatusConflict,
	PaymentUnavailable:      http.StatusServiceUnavailable,
	PaymentSignatureInvalid: http.StatusUnauthorized,
	PaymentAmountMismatch:   http.StatusBadRequest,

	FlashSaleNotFound:      http.StatusNotFound,
	FlashSaleOverlap:       http.StatusConflict,
	FlashSaleLocked:        http.StatusConflict,
	FlashSaleInUse:         http.StatusConflict,
	FlashSaleSoldOut:       http.StatusConflict,
	FlashSaleLimitExceeded: http.StatusConflict,
	FlashSaleLoginRequired: http.StatusUnprocessableEntity,
}

// HTTPStatus maps a business code to its HTTP status; unknown codes are 500.
func HTTPStatus(bizCode string) int {
	if code, ok := codeMap[bizCode]; ok {
		return code
	}
	return http.StatusInternalServerError
}
