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
	ProductNotFound     = "PRODUCT_NOT_FOUND"
	ProductSlugTaken    = "PRODUCT_SLUG_TAKEN"
	ProductInUse        = "PRODUCT_IN_USE"
	VariantNotFound     = "VARIANT_NOT_FOUND"
	VariantSKUTaken     = "VARIANT_SKU_TAKEN"
	VariantBarcodeTaken = "VARIANT_BARCODE_TAKEN"
	VariantInUse        = "VARIANT_IN_USE"
	StockBelowReserved  = "STOCK_BELOW_RESERVED"

	// Media
	ImageInvalid = "IMAGE_INVALID"

	// ImportInvalid: the CSV file as a whole cannot be used; details.reason says why (RFC 0024).
	ImportInvalid = "IMPORT_INVALID"

	// Reviews (RFC 0016). ReviewNotAllowed: the order is not completed, or the store takes none.
	ReviewNotFound   = "REVIEW_NOT_FOUND"
	ReviewNotAllowed = "REVIEW_NOT_ALLOWED"

	// Auth & account (RFC 0006)
	InvalidCredentials = "INVALID_CREDENTIALS"
	EmailTaken         = "EMAIL_TAKEN"
	// AccountSetupSent: a store already added this email; a link to finish the
	// account was sent to it.
	AccountSetupSent = "ACCOUNT_SETUP_SENT"
	TooManyAttempts  = "TOO_MANY_ATTEMPTS"
	// LinkInvalid: a link from an email was used, has expired or is not ours.
	LinkInvalid = "LINK_INVALID"

	// Users & roles (RFC 0021)
	UserNotFound  = "USER_NOT_FOUND"
	RoleNotFound  = "ROLE_NOT_FOUND"
	RoleNameTaken = "ROLE_NAME_TAKEN"
	RoleInUse     = "ROLE_IN_USE"
	// RoleLocked: a built-in role keeps its name, and Owner its permissions.
	RoleLocked = "ROLE_LOCKED"
	// OwnAccount: nobody changes their own role or switches themselves off.
	OwnAccount = "OWN_ACCOUNT"
	// PrivilegeTooHigh: it takes a permission the user does not hold.
	PrivilegeTooHigh = "PRIVILEGE_TOO_HIGH"
	// DemoAccount: a demo account looks at everything but changes little.
	DemoAccount = "DEMO_ACCOUNT"

	// Email (RFC 0020)
	// MailFailed: details.reason is what the provider said.
	MailFailed     = "MAIL_FAILED"
	EmailNotFailed = "EMAIL_NOT_FAILED"

	AddressNotFound     = "ADDRESS_NOT_FOUND"
	AddressLimitReached = "ADDRESS_LIMIT_REACHED"

	BankAccountNotFound     = "BANK_ACCOUNT_NOT_FOUND"
	BankAccountLimitReached = "BANK_ACCOUNT_LIMIT_REACHED"
	BankAccountExists       = "BANK_ACCOUNT_EXISTS"
	// RefundAccountRequired: the money of a cancelled order needs somewhere to go.
	RefundAccountRequired = "REFUND_ACCOUNT_REQUIRED"

	// AddressPinRequired: a saved address has no map pin and cannot be shipped to yet.
	AddressPinRequired = "ADDRESS_PIN_REQUIRED"

	// Regions (RFC 0007)
	RegionNotFound = "REGION_NOT_FOUND"

	// Cart (RFC 0004 §3)
	OutOfStock = "OUT_OF_STOCK"
	CartFull   = "CART_FULL"
	// CatalogMode: the website shows products but takes no orders (RFC 0013).
	CatalogMode = "CATALOG_MODE"

	// Banners (RFC 0008)
	BannerNotFound     = "BANNER_NOT_FOUND"
	BannerLimitReached = "BANNER_LIMIT_REACHED"

	// Checkout & orders (RFC 0004 §4–5)
	CartEmpty                = "CART_EMPTY"
	CartNotReady             = "CART_NOT_READY"
	PriceChanged             = "PRICE_CHANGED"
	ShippingUnavailable      = "SHIPPING_UNAVAILABLE"
	OrderNotFound            = "ORDER_NOT_FOUND"
	OrderInvalidTransition   = "ORDER_INVALID_TRANSITION"
	CancelRequestPending     = "CANCEL_REQUEST_PENDING"
	CancelRequestRejected    = "CANCEL_REQUEST_REJECTED"
	OrderExpired             = "ORDER_EXPIRED"
	IdempotencyConflict      = "IDEMPOTENCY_CONFLICT"
	PaymentUnavailable       = "PAYMENT_UNAVAILABLE"
	PaymentSignatureInvalid  = "PAYMENT_SIGNATURE_INVALID"
	ShippingSignatureInvalid = "SHIPPING_SIGNATURE_INVALID"
	// CourierUnavailable: the shipping provider did not answer; try again.
	CourierUnavailable = "COURIER_UNAVAILABLE"
	// CourierRefused: the provider said no; details.reason is its own text.
	CourierRefused = "COURIER_REFUSED"
	// CourierBooked: a courier is on its way for the order: cancel it first.
	CourierBooked = "COURIER_BOOKED"
	// CourierNotBookable: this courier cannot be called from here.
	CourierNotBookable = "COURIER_NOT_BOOKABLE"

	// Store delivery & COD (RFC 0023)
	CODUnavailable = "COD_UNAVAILABLE"
	// TransferUnderReview: staff are checking the order's bank transfer (RFC 0030).
	TransferUnderReview = "TRANSFER_UNDER_REVIEW"
	// CODUnpaid: the money comes before the parcel.
	CODUnpaid = "COD_UNPAID"
	// CODPaid: with the code, while the driver was taking cash.
	CODPaid = "COD_PAID"
	// OrderInTrip and OrderNotDeliverable name the order in details.order_no.
	OrderInTrip         = "ORDER_IN_TRIP"
	OrderNotDeliverable = "ORDER_NOT_DELIVERABLE"
	TripNotFound        = "TRIP_NOT_FOUND"
	TripInvalidState    = "TRIP_INVALID_STATE"
	DriverNotFound      = "DRIVER_NOT_FOUND"
	DriverExists        = "DRIVER_EXISTS"
	DriverInactive      = "DRIVER_INACTIVE"
	// SettingsSecretMissing: the server cannot encrypt keys yet.
	SettingsSecretMissing = "SETTINGS_SECRET_MISSING"
	// ProviderInUse: payments or parcels still go to this provider.
	ProviderInUse = "PROVIDER_IN_USE"
	// StorageRefused: the storage account did not pass its check (RFC 0026).
	// details.connection says why, empty when there was no answer.
	StorageRefused = "STORAGE_REFUSED"
	// StorageFailed: the storage account did not do what was asked.
	StorageFailed         = "STORAGE_FAILED"
	PaymentAmountMismatch = "PAYMENT_AMOUNT_MISMATCH"

	// Flash sales (RFC 0009)
	FlashSaleNotFound = "FLASH_SALE_NOT_FOUND"
	CustomerNotFound  = "CUSTOMER_NOT_FOUND"
	// CustomerExists: another customer has this phone or email.
	CustomerExists = "CUSTOMER_EXISTS"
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

	// Promotions & vouchers (RFC 0018)
	PromotionNotFound = "PROMOTION_NOT_FOUND"
	// PromotionInUse: orders used it; end it instead of deleting.
	PromotionInUse         = "PROMOTION_IN_USE"
	PromotionInvalidStatus = "PROMOTION_INVALID_STATUS"
	// PromotionUsedUp: a limit was reached while the order was being placed.
	PromotionUsedUp  = "PROMOTION_USED_UP"
	VoucherNotFound  = "VOUCHER_NOT_FOUND"
	VoucherCodeTaken = "VOUCHER_CODE_TAKEN"
	VoucherInUse     = "VOUCHER_IN_USE"
	// VoucherNotUsable: details.reason says why, as at checkout.
	VoucherNotUsable = "VOUCHER_NOT_USABLE"

	// Inventory (RFC 0010)
	// InsufficientStock: details.lines lists each short variant with what was asked and what is there.
	InsufficientStock   = "INSUFFICIENT_STOCK"
	BatchRequired       = "BATCH_REQUIRED"
	BatchExpired        = "BATCH_EXPIRED"
	BatchExpiryMismatch = "BATCH_EXPIRY_MISMATCH"
	// CostRequired: incoming stock with no cost into a cell that never had one.
	CostRequired       = "COST_REQUIRED"
	CostMethodLocked   = "COST_METHOD_LOCKED"
	DocumentNotFound   = "DOCUMENT_NOT_FOUND"
	DocumentNotDraft   = "DOCUMENT_NOT_DRAFT"
	WarehouseNotFound  = "WAREHOUSE_NOT_FOUND"
	WarehouseCodeTaken = "WAREHOUSE_CODE_TAKEN"
	WarehouseInactive  = "WAREHOUSE_INACTIVE"
	// WarehouseNotEmpty: a warehouse with stock cannot be switched off.
	WarehouseNotEmpty = "WAREHOUSE_NOT_EMPTY"
	// WarehouseHasReservations: unpaid orders still hold stock in the online warehouse.
	WarehouseHasReservations = "WAREHOUSE_HAS_RESERVATIONS"
	UnitNotFound             = "UNIT_NOT_FOUND"
	UnitCodeTaken            = "UNIT_CODE_TAKEN"
	UnitInUse                = "UNIT_IN_USE"

	// Branches (RFC 0027).
	BranchNotFound  = "BRANCH_NOT_FOUND"
	BranchCodeTaken = "BRANCH_CODE_TAKEN"
	// BranchNotReady: no address with a pin, or no online warehouse yet.
	BranchNotReady = "BRANCH_NOT_READY"
	// BranchInUse: it still holds stock, or has open orders or trips.
	BranchInUse = "BRANCH_IN_USE"
	// BranchMismatch: a driver, trip and order belong to different branches.
	BranchMismatch = "BRANCH_MISMATCH"
	// BranchChanged: the cart now ships from other branches than was quoted.
	BranchChanged = "BRANCH_CHANGED"

	// Purchasing & cash accounts (RFC 0011, RFC 0012 §1).
	DocumentNotPosted    = "DOCUMENT_NOT_POSTED"
	CashAccountNotFound  = "CASH_ACCOUNT_NOT_FOUND"
	CashAccountCodeTaken = "CASH_ACCOUNT_CODE_TAKEN"
	CashAccountInactive  = "CASH_ACCOUNT_INACTIVE"
	CashAccountInUse     = "CASH_ACCOUNT_IN_USE"
	// CashAccountInsufficient: a cash account (physical money) cannot go below zero.
	CashAccountInsufficient = "CASH_ACCOUNT_INSUFFICIENT"
	SupplierNotFound        = "SUPPLIER_NOT_FOUND"
	SupplierCodeTaken       = "SUPPLIER_CODE_TAKEN"
	SupplierInactive        = "SUPPLIER_INACTIVE"
	SupplierInUse           = "SUPPLIER_IN_USE"
	// PurchaseStockUsed: the stock a purchase brought in has moved on, so it cannot be voided.
	PurchaseStockUsed   = "PURCHASE_STOCK_USED"
	PurchaseHasPayments = "PURCHASE_HAS_PAYMENTS"
	StoreSaleHasReturns = "STORE_SALE_HAS_RETURNS"
	// StoreSaleHasPayments: a credit sale was paid on; void those payments first.
	StoreSaleHasPayments = "STORE_SALE_HAS_PAYMENTS"
	// CreditNotAllowed: the customer may not buy on credit.
	CreditNotAllowed = "CREDIT_NOT_ALLOWED"
	// CreditLimitExceeded: the customer would owe more than they may.
	CreditLimitExceeded = "CREDIT_LIMIT_EXCEEDED"
	ReturnQtyExceeded   = "RETURN_QTY_EXCEEDED"
	PaymentNotFound     = "PAYMENT_NOT_FOUND"
	// PaymentExceedsDebt: more than the supplier is owed, or than an invoice still owes.
	PaymentExceedsDebt = "PAYMENT_EXCEEDS_DEBT"

	// Finance (RFC 0012 §3–7).
	ExpenseCategoryNotFound = "EXPENSE_CATEGORY_NOT_FOUND"
	ExpenseCategoryTaken    = "EXPENSE_CATEGORY_TAKEN"
	PaymentChannelNotFound  = "PAYMENT_CHANNEL_NOT_FOUND"
	// ClearingItemTaken: an item is already in another payout.
	ClearingItemTaken = "CLEARING_ITEM_TAKEN"
	// ClearingInvalidAmount: the payout is not above 0, or the fee is more than it.
	ClearingInvalidAmount = "CLEARING_INVALID_AMOUNT"
	// RefundExceedsPaid: more than the order received and still holds.
	RefundExceedsPaid = "REFUND_EXCEEDS_PAID"
	// ReconciliationDraftExists: an account has one open reconciliation at a time.
	ReconciliationDraftExists = "RECONCILIATION_DRAFT_EXISTS"
	ReconciliationUnbalanced  = "RECONCILIATION_UNBALANCED"
	ReconciliationNotLatest   = "RECONCILIATION_NOT_LATEST"
	// EntryReconciled: the document's money is ticked in a bank reconciliation.
	EntryReconciled = "ENTRY_RECONCILED"
	// StartNumberUsed: a number format would give out a used number.
	StartNumberUsed = "START_NUMBER_USED"

	// General ledger (RFC 0017).
	LedgerAccountNotFound = "LEDGER_ACCOUNT_NOT_FOUND"
	LedgerCodeTaken       = "LEDGER_CODE_TAKEN"
	// LedgerAccountInUse: it has entries or links, so it cannot be deleted or change type.
	LedgerAccountInUse = "LEDGER_ACCOUNT_IN_USE"
	// LedgerAccountControlled: only documents post to it.
	LedgerAccountControlled = "LEDGER_ACCOUNT_CONTROLLED"
	LedgerNotStarted        = "LEDGER_NOT_STARTED"
	LedgerStarted           = "LEDGER_STARTED"
	LedgerUnbalanced        = "LEDGER_UNBALANCED"
	// LedgerPeriodClosed: the date is in a closed month.
	LedgerPeriodClosed = "LEDGER_PERIOD_CLOSED"

	// Marketplace (RFC 0031). MarketplaceRefused: the platform said no, its
	// reason is in the details; MarketplaceUnreachable: it did not answer.
	MarketplaceNotConnected = "MARKETPLACE_NOT_CONNECTED"
	MarketplaceRefused      = "MARKETPLACE_REFUSED"
	MarketplaceUnreachable  = "MARKETPLACE_UNREACHABLE"
	// MarketplaceNoReturn: no goods of this order are on their way back.
	MarketplaceNoReturn = "MARKETPLACE_NO_RETURN"
	// MarketplaceEntryBooked: this change of the balance is in the books already.
	MarketplaceEntryBooked = "MARKETPLACE_ENTRY_BOOKED"
	// MarketplacePartlyMapped: some variations are products of the store already.
	MarketplacePartlyMapped = "MARKETPLACE_PARTLY_MAPPED"
	// MarketplaceListed: the shop sells this product already, or it is on its way there.
	MarketplaceListed = "MARKETPLACE_LISTED"

	// Backups and deleting data (RFC 0025). DataBusy: another job runs, or the
	// tables could not be held.
	DataBusy       = "DATA_BUSY"
	BackupFailed   = "BACKUP_FAILED"
	BackupNotFound = "BACKUP_NOT_FOUND"

	// LedgerCloseBlocked: see the closing check.
	LedgerCloseBlocked = "LEDGER_CLOSE_BLOCKED"
	// LedgerYearBlocked: a month of the year is still open.
	LedgerYearBlocked = "LEDGER_YEAR_BLOCKED"
	// LedgerYearClosed: reopen the year before its months.
	LedgerYearClosed       = "LEDGER_YEAR_CLOSED"
	LedgerAlreadyReversed  = "LEDGER_ALREADY_REVERSED"
	LedgerJournalAutomatic = "LEDGER_JOURNAL_AUTOMATIC"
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

	ProductNotFound:     http.StatusNotFound,
	ProductSlugTaken:    http.StatusConflict,
	ProductInUse:        http.StatusConflict,
	VariantNotFound:     http.StatusNotFound,
	VariantSKUTaken:     http.StatusConflict,
	VariantBarcodeTaken: http.StatusConflict,
	VariantInUse:        http.StatusConflict,
	StockBelowReserved:  http.StatusConflict,

	ImageInvalid:  http.StatusBadRequest,
	ImportInvalid: http.StatusBadRequest,

	ReviewNotFound:   http.StatusNotFound,
	ReviewNotAllowed: http.StatusConflict,

	InvalidCredentials:  http.StatusUnauthorized,
	EmailTaken:          http.StatusConflict,
	AccountSetupSent:    http.StatusConflict,
	UserNotFound:        http.StatusNotFound,
	RoleNotFound:        http.StatusNotFound,
	RoleNameTaken:       http.StatusConflict,
	RoleInUse:           http.StatusConflict,
	RoleLocked:          http.StatusConflict,
	OwnAccount:          http.StatusConflict,
	PrivilegeTooHigh:    http.StatusForbidden,
	DemoAccount:         http.StatusForbidden,
	TooManyAttempts:     http.StatusTooManyRequests,
	LinkInvalid:         http.StatusUnprocessableEntity,
	MailFailed:          http.StatusBadGateway,
	EmailNotFailed:      http.StatusConflict,
	AddressNotFound:     http.StatusNotFound,
	AddressLimitReached: http.StatusConflict,

	BankAccountNotFound:     http.StatusNotFound,
	BankAccountLimitReached: http.StatusConflict,
	BankAccountExists:       http.StatusConflict,
	RefundAccountRequired:   http.StatusConflict,

	AddressPinRequired: http.StatusUnprocessableEntity,

	RegionNotFound: http.StatusNotFound,

	OutOfStock:  http.StatusConflict,
	CartFull:    http.StatusConflict,
	CatalogMode: http.StatusConflict,

	BannerNotFound:     http.StatusNotFound,
	BannerLimitReached: http.StatusConflict,

	CartEmpty:                http.StatusConflict,
	CartNotReady:             http.StatusConflict,
	PriceChanged:             http.StatusConflict,
	ShippingUnavailable:      http.StatusConflict,
	OrderNotFound:            http.StatusNotFound,
	OrderInvalidTransition:   http.StatusConflict,
	CancelRequestPending:     http.StatusConflict,
	CancelRequestRejected:    http.StatusConflict,
	OrderExpired:             http.StatusConflict,
	IdempotencyConflict:      http.StatusConflict,
	PaymentUnavailable:       http.StatusServiceUnavailable,
	PaymentSignatureInvalid:  http.StatusUnauthorized,
	ShippingSignatureInvalid: http.StatusUnauthorized,
	CourierUnavailable:       http.StatusServiceUnavailable,
	CourierRefused:           http.StatusConflict,
	CourierBooked:            http.StatusConflict,
	CourierNotBookable:       http.StatusConflict,
	CODUnavailable:           http.StatusConflict,
	TransferUnderReview:      http.StatusConflict,
	CODUnpaid:                http.StatusConflict,
	CODPaid:                  http.StatusConflict,
	OrderInTrip:              http.StatusConflict,
	OrderNotDeliverable:      http.StatusConflict,
	TripNotFound:             http.StatusNotFound,
	TripInvalidState:         http.StatusConflict,
	DriverNotFound:           http.StatusNotFound,
	DriverExists:             http.StatusConflict,
	DriverInactive:           http.StatusConflict,
	SettingsSecretMissing:    http.StatusConflict,
	ProviderInUse:            http.StatusConflict,
	StorageRefused:           http.StatusUnprocessableEntity,
	StorageFailed:            http.StatusBadGateway,
	PaymentAmountMismatch:    http.StatusBadRequest,

	FlashSaleNotFound:      http.StatusNotFound,
	CustomerNotFound:       http.StatusNotFound,
	CustomerExists:         http.StatusConflict,
	FlashSaleOverlap:       http.StatusConflict,
	FlashSaleLocked:        http.StatusConflict,
	FlashSaleInUse:         http.StatusConflict,
	FlashSaleSoldOut:       http.StatusConflict,
	FlashSaleLimitExceeded: http.StatusConflict,
	FlashSaleLoginRequired: http.StatusUnprocessableEntity,

	PromotionNotFound:      http.StatusNotFound,
	PromotionInUse:         http.StatusConflict,
	PromotionInvalidStatus: http.StatusConflict,
	PromotionUsedUp:        http.StatusConflict,
	VoucherNotFound:        http.StatusNotFound,
	VoucherCodeTaken:       http.StatusConflict,
	VoucherInUse:           http.StatusConflict,
	VoucherNotUsable:       http.StatusConflict,

	InsufficientStock:        http.StatusConflict,
	BatchRequired:            http.StatusBadRequest,
	BatchExpired:             http.StatusConflict,
	BatchExpiryMismatch:      http.StatusConflict,
	CostRequired:             http.StatusBadRequest,
	CostMethodLocked:         http.StatusConflict,
	DocumentNotFound:         http.StatusNotFound,
	DocumentNotDraft:         http.StatusConflict,
	WarehouseNotFound:        http.StatusNotFound,
	BranchNotFound:           http.StatusNotFound,
	BranchCodeTaken:          http.StatusConflict,
	BranchNotReady:           http.StatusConflict,
	BranchInUse:              http.StatusConflict,
	BranchMismatch:           http.StatusConflict,
	BranchChanged:            http.StatusConflict,
	WarehouseCodeTaken:       http.StatusConflict,
	WarehouseInactive:        http.StatusConflict,
	WarehouseNotEmpty:        http.StatusConflict,
	WarehouseHasReservations: http.StatusConflict,
	UnitNotFound:             http.StatusNotFound,
	UnitCodeTaken:            http.StatusConflict,
	UnitInUse:                http.StatusConflict,

	DocumentNotPosted:       http.StatusConflict,
	CashAccountNotFound:     http.StatusNotFound,
	CashAccountCodeTaken:    http.StatusConflict,
	CashAccountInactive:     http.StatusConflict,
	CashAccountInUse:        http.StatusConflict,
	CashAccountInsufficient: http.StatusConflict,
	SupplierNotFound:        http.StatusNotFound,
	SupplierCodeTaken:       http.StatusConflict,
	SupplierInactive:        http.StatusConflict,
	SupplierInUse:           http.StatusConflict,
	PurchaseStockUsed:       http.StatusConflict,
	PurchaseHasPayments:     http.StatusConflict,
	StoreSaleHasReturns:     http.StatusConflict,
	StoreSaleHasPayments:    http.StatusConflict,
	CreditNotAllowed:        http.StatusConflict,
	CreditLimitExceeded:     http.StatusConflict,
	ReturnQtyExceeded:       http.StatusConflict,
	PaymentNotFound:         http.StatusNotFound,
	PaymentExceedsDebt:      http.StatusBadRequest,

	ExpenseCategoryNotFound:   http.StatusNotFound,
	ExpenseCategoryTaken:      http.StatusConflict,
	PaymentChannelNotFound:    http.StatusNotFound,
	ClearingItemTaken:         http.StatusConflict,
	ClearingInvalidAmount:     http.StatusBadRequest,
	RefundExceedsPaid:         http.StatusBadRequest,
	ReconciliationDraftExists: http.StatusConflict,
	ReconciliationUnbalanced:  http.StatusConflict,
	ReconciliationNotLatest:   http.StatusConflict,
	EntryReconciled:           http.StatusConflict,
	StartNumberUsed:           http.StatusConflict,
	LedgerAccountNotFound:     http.StatusNotFound,
	LedgerCodeTaken:           http.StatusConflict,
	LedgerAccountInUse:        http.StatusConflict,
	LedgerAccountControlled:   http.StatusConflict,
	LedgerNotStarted:          http.StatusConflict,
	LedgerStarted:             http.StatusConflict,
	LedgerUnbalanced:          http.StatusBadRequest,
	LedgerPeriodClosed:        http.StatusConflict,
	LedgerYearBlocked:         http.StatusConflict,
	LedgerYearClosed:          http.StatusConflict,
	LedgerCloseBlocked:        http.StatusConflict,
	LedgerAlreadyReversed:     http.StatusConflict,
	LedgerJournalAutomatic:    http.StatusConflict,

	MarketplaceNotConnected: http.StatusConflict,
	MarketplaceRefused:      http.StatusBadGateway,
	MarketplaceUnreachable:  http.StatusBadGateway,
	MarketplaceNoReturn:     http.StatusConflict,
	MarketplaceEntryBooked:  http.StatusConflict,
	MarketplacePartlyMapped: http.StatusConflict,
	MarketplaceListed:       http.StatusConflict,

	DataBusy:       http.StatusConflict,
	BackupFailed:   http.StatusInternalServerError,
	BackupNotFound: http.StatusNotFound,
}

// HTTPStatus maps a business code to its HTTP status; unknown codes are 500.
func HTTPStatus(bizCode string) int {
	if code, ok := codeMap[bizCode]; ok {
		return code
	}
	return http.StatusInternalServerError
}
