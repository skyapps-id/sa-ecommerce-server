package router

import (
	"net/http"
	"slices"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/middleware"
)

const adminPath = "/v1/admin"

type accessTable map[string]middleware.Access

// read opens a GET to anyone holding one of perms.
func (t accessTable) read(path string, perms ...string) {
	t[middleware.AccessKey(http.MethodGet, adminPath+path)] = middleware.Access{Perms: perms}
}

// lookup opens a GET to every signed-in admin: choices forms everywhere need.
func (t accessTable) lookup(path string) {
	t[middleware.AccessKey(http.MethodGet, adminPath+path)] = middleware.Access{Anyone: true}
}

// write opens a change and names it for the audit log.
func (t accessTable) write(method, path, action string, perms ...string) {
	t[middleware.AccessKey(method, adminPath+path)] = middleware.Access{Perms: perms, Action: action}
}

// unlogged is for writes that decide nothing (RFC 0021 A6).
func (t accessTable) unlogged(method, path string, perms ...string) {
	t[middleware.AccessKey(method, adminPath+path)] = middleware.Access{Perms: perms}
}

// owner is for the Owner alone.
func (t accessTable) owner(method, path, action string) {
	t[middleware.AccessKey(method, adminPath+path)] = middleware.Access{Owner: true, Action: action}
}

// adminAccess is who may use each admin route, and what the audit log calls it
// (RFC 0021). A route that is not here answers FORBIDDEN; a test compares this
// with the router.
func adminAccess() map[string]middleware.Access {
	const post, put, del = http.MethodPost, http.MethodPut, http.MethodDelete
	t := accessTable{}

	t.lookup("/auth/me")
	t[middleware.AccessKey(put, adminPath+"/auth/password")] = middleware.Access{Anyone: true, Action: "user.change_password"}

	// Users & roles
	t.read("/users", entity.PermUserManage, entity.PermAuditView)
	t.read("/users/:id", entity.PermUserManage)
	t.write(post, "/users", "user.create", entity.PermUserManage)
	t.write(put, "/users/:id", "user.update", entity.PermUserManage)
	t.write(put, "/users/:id/password", "user.set_password", entity.PermUserManage)
	t.read("/roles", entity.PermRoleManage, entity.PermUserManage)
	t.read("/roles/:id", entity.PermRoleManage, entity.PermUserManage)
	t.write(post, "/roles", "role.create", entity.PermRoleManage)
	t.write(put, "/roles/:id", "role.update", entity.PermRoleManage)
	t.write(del, "/roles/:id", "role.delete", entity.PermRoleManage)
	t.read("/permissions", entity.PermRoleManage)
	t.read("/audit-logs", entity.PermAuditView)

	// Backups & deleting data. Jobs write their own line in the log, once they
	// are done.
	t.owner(http.MethodGet, "/data/backups", "")
	t.owner(post, "/data/backups", "")
	t.owner(http.MethodGet, "/data/backups/:name/file", "")
	t.owner(del, "/data/backups/:name", "data.delete_backup")
	t.owner(http.MethodGet, "/data/purge", "")
	t.owner(post, "/data/purge", "")
	t.owner(post, "/data/images/move", "")

	// Where images and backups go: backups hold every customer.
	t.owner(http.MethodGet, "/storage/providers", "")
	t.owner(put, "/storage/providers/:provider", "storage.update_provider")
	t.owner(del, "/storage/providers/:provider", "storage.disconnect_provider")
	t.owner(post, "/storage/providers/:provider/test", "storage.test_provider")
	t.owner(del, "/storage/active", "storage.use_server")

	// Catalog
	t.lookup("/categories")
	t.lookup("/categories/:id")
	t.write(post, "/categories", "category.create", entity.PermProductManage)
	t.write(put, "/categories/:id", "category.update", entity.PermProductManage)
	t.write(del, "/categories/:id", "category.delete", entity.PermProductManage)
	imports(t, "/categories", "category", entity.PermProductManage)
	products := []string{entity.PermProductView, entity.PermPromotionView, entity.PermStockView, entity.PermPurchaseView}
	t.read("/products", products...)
	t.read("/products/:id", products...)
	t.write(post, "/products", "product.create", entity.PermProductManage)
	t.write(put, "/products/shop-only", "product.set_shop_only", entity.PermProductManage)
	t.write(put, "/products/:id", "product.update", entity.PermProductManage)
	t.write(del, "/products/:id", "product.delete", entity.PermProductManage)
	imports(t, "/products", "product", entity.PermProductManage)
	t.read("/variants", products...)
	t.lookup("/units")
	t.write(post, "/units", "unit.create", entity.PermProductManage)
	t.write(put, "/units/:id", "unit.update", entity.PermProductManage)
	t.unlogged(post, "/uploads/images", entity.PermProductManage, entity.PermBannerManage, entity.PermSettingsManage,
		entity.PermDeliveryManage, entity.PermDeliveryDrive)

	// Storefront
	t.read("/banners", entity.PermBannerManage)
	t.read("/banners/:id", entity.PermBannerManage)
	t.write(post, "/banners", "banner.create", entity.PermBannerManage)
	t.write(put, "/banners/reorder", "banner.reorder", entity.PermBannerManage)
	t.write(put, "/banners/:id", "banner.update", entity.PermBannerManage)
	t.write(del, "/banners/:id", "banner.delete", entity.PermBannerManage)
	t.read("/flash-sales", entity.PermPromotionView)
	t.read("/flash-sales/:id", entity.PermPromotionView)
	t.write(post, "/flash-sales", "flash_sale.create", entity.PermPromotionManage)
	t.write(put, "/flash-sales/:id", "flash_sale.update", entity.PermPromotionManage)
	t.write(del, "/flash-sales/:id", "flash_sale.delete", entity.PermPromotionManage)
	t.read("/promotions", entity.PermPromotionView)
	t.read("/promotions/:id", entity.PermPromotionView)
	t.read("/promotions/:id/orders", entity.PermPromotionView)
	t.read("/promotions/:id/vouchers", entity.PermPromotionView)
	t.write(post, "/promotions", "promotion.create", entity.PermPromotionManage)
	t.write(put, "/promotions/:id", "promotion.update", entity.PermPromotionManage)
	t.write(del, "/promotions/:id", "promotion.delete", entity.PermPromotionManage)
	t.write(post, "/promotions/:id/status", "promotion.set_status", entity.PermPromotionManage)
	t.write(post, "/promotions/:id/vouchers", "promotion.add_vouchers", entity.PermPromotionManage)
	t.write(put, "/promotions/:id/vouchers/:voucher_id", "promotion.update_voucher", entity.PermPromotionManage)
	t.write(del, "/promotions/:id/vouchers/:voucher_id", "promotion.delete_voucher", entity.PermPromotionManage)
	t.read("/reviews", entity.PermReviewManage)
	t.write(put, "/reviews/:id/visibility", "review.set_visibility", entity.PermReviewManage)
	t.write(put, "/reviews/:id/reply", "review.reply", entity.PermReviewManage)

	// Orders & customers
	t.read("/orders", entity.PermOrderView)
	t.read("/orders/events", entity.PermOrderView)
	t.read("/orders/:order_no", entity.PermOrderView)
	t.write(post, "/orders/:order_no/process", "order.process", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/ship", "order.ship", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/courier", "order.book_courier", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/courier/cancel", "order.cancel_courier", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/courier/refresh", "order.refresh_courier", entity.PermOrderProcess)
	t.write(put, "/orders/:order_no/shipment", "order.update_tracking", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/shipment/events", "order.track", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/deliver", "order.deliver", entity.PermOrderProcess)
	t.write(post, "/orders/:order_no/cancel", "order.cancel", entity.PermOrderCancel)
	t.write(post, "/orders/:order_no/cancel-request/approve", "order.approve_cancel", entity.PermOrderCancel)
	t.write(post, "/orders/:order_no/cancel-request/reject", "order.reject_cancel", entity.PermOrderCancel)
	t.read("/orders/:order_no/transfer/proof", entity.PermOrderPayment)
	t.write(post, "/orders/:order_no/transfer/receive", "order.receive_transfer", entity.PermOrderPayment)
	t.write(post, "/orders/:order_no/transfer/reject", "order.reject_transfer", entity.PermOrderPayment)
	t.write(post, "/orders/:order_no/refund-done", "order.refund", entity.PermOrderRefund)
	t.write(put, "/orders/:order_no/refund-account", "order.set_refund_account", entity.PermOrderRefund)
	t.write(post, "/orders/:order_no/refund-account/reject", "order.reject_refund_account", entity.PermOrderRefund)
	t.read("/refunds", entity.PermOrderView)

	// Store delivery. Whoever may do something to a trip only reaches their own
	// unless they manage deliveries: the usecase checks that.
	t.read("/drivers", entity.PermDeliveryManage)
	t.read("/drivers/candidates", entity.PermDeliveryManage)
	t.write(post, "/drivers", "driver.create", entity.PermDeliveryManage)
	t.write(put, "/drivers/:id", "driver.update", entity.PermDeliveryManage)
	t.read("/delivery-trips", entity.PermDeliveryManage, entity.PermDeliveryDeposit)
	t.read("/delivery-trips/ready-orders", entity.PermDeliveryManage)
	t.read("/delivery-trips/:id", entity.PermDeliveryManage, entity.PermDeliveryDeposit, entity.PermDeliveryDrive)
	t.read("/delivery-trips/:id/route", entity.PermDeliveryManage, entity.PermDeliveryDeposit, entity.PermDeliveryDrive)
	t.read("/my-trips", entity.PermDeliveryDrive)
	t.read("/my-trips/summary", entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips", "delivery_trip.create", entity.PermDeliveryManage)
	t.write(put, "/delivery-trips/:id", "delivery_trip.update", entity.PermDeliveryManage)
	t.write(post, "/delivery-trips/:id/orders", "delivery_trip.add_order", entity.PermDeliveryManage)
	t.write(post, "/delivery-trips/:id/cancel", "delivery_trip.cancel", entity.PermDeliveryManage)
	t.write(post, "/delivery-trips/:id/start", "delivery_trip.start", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/finish", "delivery_trip.finish", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(put, "/delivery-trips/:id/stops/:stop_id/pin", "delivery_trip.pin", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/stops/:stop_id/heading", "delivery_trip.head", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/stops/:stop_id/arrive", "delivery_trip.arrive", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/stops/:stop_id/fail", "delivery_trip.fail", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/stops/:stop_id/qris", "delivery_trip.qris", entity.PermDeliveryManage, entity.PermDeliveryDrive)
	t.unlogged(put, "/delivery-trips/:id/position", entity.PermDeliveryDrive)
	t.write(post, "/delivery-trips/:id/deposit", "delivery_trip.deposit", entity.PermDeliveryDeposit)
	t.read("/customers", entity.PermCustomerView, entity.PermPromotionManage)
	t.read("/customers/:id", entity.PermCustomerView)

	// Stock
	t.read("/stock", entity.PermStockView, entity.PermPurchaseView)
	t.read("/stock-movements", entity.PermStockView)
	t.read("/variants/:id/batches", entity.PermStockView, entity.PermPurchaseView)
	t.write(post, "/variants/:id/stock-adjustments", "stock_adjustment.create", entity.PermStockAdjust)
	t.lookup("/warehouses")
	t.write(post, "/warehouses", "warehouse.create", entity.PermWarehouseManage)
	t.write(put, "/warehouses/:id", "warehouse.update", entity.PermWarehouseManage)
	t.write(put, "/warehouses/:id/active", "warehouse.set_active", entity.PermWarehouseManage)
	t.write(post, "/warehouses/:id/online", "warehouse.set_online", entity.PermWarehouseManage)
	documents(t, "/stock-adjustments", "stock_adjustment", entity.PermStockView, entity.PermStockAdjust)
	imports(t, "/stock-adjustments", "stock_adjustment", entity.PermStockAdjust)
	documents(t, "/stock-transfers", "stock_transfer", entity.PermStockView, entity.PermStockTransfer)
	documents(t, "/stock-opnames", "stock_opname", entity.PermStockView, entity.PermStockOpname)
	delete(t, middleware.AccessKey(put, adminPath+"/stock-opnames/:id"))
	t.read("/stock-opnames/:id/items", entity.PermStockView)
	t.unlogged(post, "/stock-opnames/:id/counts", entity.PermStockOpname)
	imports(t, "/stock-opnames", "stock_opname", entity.PermStockOpname)
	imports(t, "/stock-opnames/:id", "stock_opname", entity.PermStockOpname)

	// Purchasing
	t.read("/suppliers", entity.PermPurchaseView, entity.PermSupplierManage)
	t.read("/suppliers/:id", entity.PermPurchaseView, entity.PermSupplierManage)
	t.write(post, "/suppliers", "supplier.create", entity.PermSupplierManage)
	t.write(put, "/suppliers/:id", "supplier.update", entity.PermSupplierManage)
	t.write(put, "/suppliers/:id/active", "supplier.set_active", entity.PermSupplierManage)
	t.write(del, "/suppliers/:id", "supplier.delete", entity.PermSupplierManage)
	imports(t, "/suppliers", "supplier", entity.PermSupplierManage)
	documents(t, "/purchases", "purchase", entity.PermPurchaseView, entity.PermPurchaseManage)
	t.unlogged(post, "/purchases/calculate", entity.PermPurchaseManage)
	t.write(post, "/purchases/:id/void", "purchase.void", entity.PermPurchaseVoid)
	documents(t, "/purchase-returns", "purchase_return", entity.PermPurchaseView, entity.PermPurchaseManage)
	t.read("/payables", entity.PermPurchaseView)
	t.read("/supplier-payments", entity.PermPurchaseView)
	t.read("/supplier-payments/:id", entity.PermPurchaseView)
	t.write(post, "/supplier-payments", "supplier_payment.create", entity.PermPurchasePay)
	t.write(post, "/supplier-payments/:id/void", "supplier_payment.void", entity.PermPurchaseVoid)

	// Sales in a store. Money leaves again with a void or a return.
	documents(t, "/store-sales", "store_sale", entity.PermStoreSaleView, entity.PermStoreSaleManage)
	t.read("/store-sales/items", entity.PermStoreSaleManage)
	t.unlogged(post, "/store-sales/calculate", entity.PermStoreSaleManage)
	t.write(post, "/store-sales/:id/void", "store_sale.void", entity.PermStoreSaleVoid)
	t.write(post, "/store-sales/:id/returns", "store_sale.return", entity.PermStoreSaleVoid)

	// Whoever sells may add a customer.
	t.read("/store-sales/customers", entity.PermStoreSaleManage)
	t.write(post, "/customers", "customer.create", entity.PermStoreSaleManage, entity.PermReceivableManage)
	t.write(put, "/customers/:id", "customer.update", entity.PermReceivableManage)
	t.read("/receivables", entity.PermReceivableView)
	t.read("/receivables/:id", entity.PermReceivableView)
	t.read("/receivable-payments", entity.PermReceivableView)
	t.read("/receivable-payments/:id", entity.PermReceivableView)
	t.write(post, "/receivable-payments", "receivable_payment.create", entity.PermReceivablePay)
	t.write(post, "/receivable-payments/:id/void", "receivable_payment.void", entity.PermReceivableManage)

	// Shops on a marketplace. Who may see them is not who may connect them.
	t.read("/marketplace/app", entity.PermIntegration)
	t.write(put, "/marketplace/app", "marketplace.update_app", entity.PermIntegration)
	t.unlogged(post, "/marketplace/connect", entity.PermIntegration)
	t.read("/marketplace/shops", entity.PermMarketplaceView, entity.PermIntegration)
	t.write(put, "/marketplace/shops/:id", "marketplace.update_shop", entity.PermIntegration)
	t.write(post, "/marketplace/shops/:id/disconnect", "marketplace.disconnect_shop", entity.PermIntegration)
	t.unlogged(post, "/marketplace/shops/:id/sync", entity.PermMarketplaceManage, entity.PermIntegration)
	t.write(post, "/marketplace/shops/:id/links", "marketplace.fill_links", entity.PermProductManage)
	t.read("/marketplace/listings", entity.PermMarketplaceView)
	t.write(put, "/marketplace/listings/:id/variant", "marketplace.map_product", entity.PermMarketplaceManage)
	// Importing adds a product, publishing only shows one elsewhere.
	t.write(post, "/marketplace/listings/:id/import", "marketplace.import_product", entity.PermProductManage)
	for _, p := range []string{"/draft", "/categories", "/categories/:category_id", "/categories/:category_id/brands"} {
		t.read("/marketplace/shops/:id"+p, entity.PermMarketplaceManage)
	}
	t.write(post, "/marketplace/shops/:id/publish", "marketplace.publish_product", entity.PermMarketplaceManage)
	t.read("/marketplace/orders", entity.PermMarketplaceView)
	t.read("/marketplace/orders/:id", entity.PermMarketplaceView)
	t.unlogged(post, "/marketplace/orders/:id/refresh", entity.PermMarketplaceManage)
	t.write(post, "/marketplace/orders/:id/returns", "marketplace.return_goods", entity.PermMarketplaceManage)
	// The balance there is money like any other account's.
	t.read("/marketplace/wallet", entity.PermCashView)
	t.write(post, "/marketplace/wallet/:id/book", "marketplace.book_wallet", entity.PermCashManage)
	t.write(post, "/marketplace/wallet/:id/ignore", "marketplace.ignore_wallet", entity.PermCashManage)

	// Cash & bank. Whoever pays or refunds picks an account; the balance is
	// left out for them.
	t.read("/cash-accounts", entity.PermCashView, entity.PermPurchaseManage, entity.PermPurchasePay, entity.PermOrderRefund,
		entity.PermDeliveryDeposit, entity.PermStoreSaleManage, entity.PermStoreSaleVoid, entity.PermReceivablePay, entity.PermIntegration)
	t.read("/cash-accounts/:id/entries", entity.PermCashView)
	t.write(post, "/cash-accounts", "cash_account.create", entity.PermCashAccount)
	t.write(put, "/cash-accounts/:id", "cash_account.update", entity.PermCashAccount)
	t.write(put, "/cash-accounts/:id/active", "cash_account.set_active", entity.PermCashAccount)
	t.read("/expense-categories", entity.PermCashView)
	t.write(post, "/expense-categories", "expense_category.create", entity.PermCashAccount)
	t.write(put, "/expense-categories/:id", "expense_category.update", entity.PermCashAccount)
	t.read("/cash-transactions", entity.PermCashView)
	t.read("/cash-transactions/accounts", entity.PermCashView)
	t.read("/cash-transactions/:id", entity.PermCashView)
	t.write(post, "/cash-transactions", "cash_transaction.create", entity.PermCashManage)
	t.write(post, "/cash-transactions/:id/void", "cash_transaction.void", entity.PermCashVoid)
	t.read("/payment-channels", entity.PermCashView, entity.PermSettingsManage)
	t.write(put, "/payment-channels/:id", "payment_channel.update", entity.PermCashAccount, entity.PermSettingsManage)
	t.read("/clearing/outstanding", entity.PermCashView)
	t.read("/clearing/pending", entity.PermCashView)
	t.read("/clearing-settlements", entity.PermCashView)
	t.read("/clearing-settlements/:id", entity.PermCashView)
	t.write(post, "/clearing-settlements", "payout.create", entity.PermCashManage)
	t.write(post, "/clearing-settlements/:id/cancel", "payout.cancel", entity.PermCashVoid)
	t.read("/bank-reconciliations", entity.PermCashView)
	t.read("/bank-reconciliations/:id", entity.PermCashView)
	t.read("/bank-reconciliations/:id/entries", entity.PermCashView)
	t.write(post, "/bank-reconciliations", "reconciliation.create", entity.PermCashManage)
	t.write(put, "/bank-reconciliations/:id", "reconciliation.update", entity.PermCashManage)
	t.write(del, "/bank-reconciliations/:id", "reconciliation.delete", entity.PermCashManage)
	t.unlogged(post, "/bank-reconciliations/:id/tick", entity.PermCashManage)
	t.write(post, "/bank-reconciliations/:id/adjust", "reconciliation.adjust", entity.PermCashManage)
	t.write(post, "/bank-reconciliations/:id/complete", "reconciliation.complete", entity.PermCashManage)
	t.write(post, "/bank-reconciliations/:id/reopen", "reconciliation.reopen", entity.PermCashVoid)

	// Accounting. The state only says which months are closed.
	t.lookup("/ledger/state")
	for _, p := range []string{"/close-check", "/years", "/accounts", "/accounts/:id/entries", "/links", "/journals", "/journals/:id",
		"/trial-balance", "/income-statement", "/months", "/balance-sheet", "/cash-flow"} {
		t.read("/ledger"+p, entity.PermLedgerView)
	}
	t.write(post, "/ledger/accounts", "ledger_account.create", entity.PermLedgerManage)
	t.write(put, "/ledger/accounts/:id", "ledger_account.update", entity.PermLedgerManage)
	t.write(del, "/ledger/accounts/:id", "ledger_account.delete", entity.PermLedgerManage)
	t.write(put, "/ledger/links", "ledger_link.update", entity.PermLedgerManage)
	t.write(post, "/ledger/journals", "journal.create", entity.PermLedgerManage)
	t.write(post, "/ledger/journals/:id/reverse", "journal.reverse", entity.PermLedgerManage)
	t.write(put, "/ledger/start", "books.set_start", entity.PermLedgerClose)
	t.write(put, "/ledger/fiscal-year", "books.set_fiscal_year", entity.PermLedgerClose)
	t.write(post, "/ledger/close", "books.close_month", entity.PermLedgerClose)
	t.write(post, "/ledger/reopen", "books.reopen_month", entity.PermLedgerClose)
	t.write(post, "/ledger/years/:year/close", "books.close_year", entity.PermLedgerClose)
	t.write(post, "/ledger/years/:year/reopen", "books.reopen_year", entity.PermLedgerClose)

	// Reports
	t.read("/reports/sales", entity.PermReportSales)
	t.read("/reports/profit", entity.PermReportFinance)
	t.read("/reports/gateway-fees", entity.PermReportFinance)
	t.read("/reports/stock-value", entity.PermReportStock)
	t.read("/reports/purchases", entity.PermReportPurchase)
	t.read("/reports/payable-aging", entity.PermReportPurchase)
	t[middleware.AccessKey(http.MethodGet, adminPath+"/reports/tables/:code")] = middleware.Access{Report: true}

	// Branches. Which ones an admin reaches is checked with the documents.
	t.lookup("/branches")
	t.lookup("/branches/:id")
	t.write(post, "/branches", "branch.create", entity.PermBranchManage)
	t.write(put, "/branches/:id", "branch.update", entity.PermBranchManage)
	t.write(put, "/branches/:id/active", "branch.set_active", entity.PermBranchManage)
	t.read("/branches/:id/shipping", entity.PermSettingsManage, entity.PermBranchManage, entity.PermOrderView, entity.PermStoreSaleView)
	t.write(put, "/branches/:id/shipping", "branch.update_shipping", entity.PermSettingsManage, entity.PermBranchManage)

	// Settings. Tiers, tax, reviews and the storefront are read by other pages too.
	t.lookup("/settings/loyalty")
	t.lookup("/settings/tax")
	t.lookup("/settings/reviews")
	t.lookup("/settings/storefront")
	t.read("/settings/store", entity.PermSettingsManage, entity.PermOrderView, entity.PermStoreSaleView)
	t.read("/settings/seo", entity.PermSettingsManage)
	t.read("/settings/numbering", entity.PermSettingsManage)
	t.read("/settings/order-number", entity.PermSettingsManage)
	t.read("/settings/email", entity.PermSettingsManage)
	t.read("/emails", entity.PermSettingsManage)
	for _, s := range []string{"loyalty", "tax", "reviews", "store", "storefront", "seo"} {
		t.write(put, "/settings/"+s, "settings.update_"+s, entity.PermSettingsManage)
	}
	t.write(put, "/settings/order-number", "settings.update_order_number", entity.PermSettingsManage)
	t.write(put, "/settings/numbering/:doc_type", "settings.update_numbering", entity.PermSettingsManage)
	t.read("/settings/couriers", entity.PermSettingsManage)
	t.write(put, "/settings/couriers", "settings.update_couriers", entity.PermSettingsManage)
	t.write(post, "/settings/email/test", "settings.test_email", entity.PermSettingsManage)
	t.write(post, "/emails/:id/retry", "email.retry", entity.PermSettingsManage)

	// Payment gateways and carriers: whoever holds these can redirect the money.
	t.read("/settings/providers", entity.PermIntegration)
	t.write(put, "/settings/providers/:provider", "settings.update_provider", entity.PermIntegration)
	t.write(del, "/settings/providers/:provider", "settings.disconnect_provider", entity.PermIntegration)
	t.write(post, "/settings/providers/:provider/test", "settings.test_provider", entity.PermIntegration)
	t.read("/settings/bank-transfer", entity.PermIntegration)
	t.write(put, "/settings/bank-transfer", "settings.update_bank_transfer", entity.PermIntegration)
	t.read("/settings/payment-routes", entity.PermIntegration)
	t.write(put, "/settings/payment-routes", "settings.update_payment_routes", entity.PermIntegration)
	t.read("/settings/shipping-routes", entity.PermIntegration)
	t.write(put, "/settings/shipping-routes", "settings.update_shipping_routes", entity.PermIntegration)

	for key, a := range t {
		a.Company = companyOnly(key, a)
		a.Demo = slices.Contains(demoWrites, key)
		t[key] = a
	}
	return t
}

// demoWrites are all a demo account may change: adding daily work and moving it
// along. Nothing that undoes what is there, costs money, lets others in or
// shows on the website. A new route stays shut for it until it is listed.
var demoWrites = func() []string {
	var out []string
	add := func(method string, paths ...string) {
		for _, p := range paths {
			out = append(out, middleware.AccessKey(method, adminPath+p))
		}
	}
	for _, d := range []string{"/store-sales", "/purchases", "/purchase-returns", "/stock-adjustments", "/stock-transfers", "/stock-opnames"} {
		add(http.MethodPost, d, d+"/:id/post")
	}
	add(http.MethodPut, "/store-sales/:id", "/purchases/:id", "/purchase-returns/:id", "/stock-adjustments/:id", "/stock-transfers/:id")
	add(http.MethodPost, "/store-sales/calculate", "/purchases/calculate", "/stock-opnames/:id/counts", "/variants/:id/stock-adjustments",
		"/customers", "/receivable-payments", "/supplier-payments", "/cash-transactions",
		"/orders/:order_no/process", "/orders/:order_no/ship", "/orders/:order_no/deliver", "/orders/:order_no/transfer/receive",
		"/delivery-trips", "/delivery-trips/:id/orders", "/delivery-trips/:id/start", "/delivery-trips/:id/finish", "/delivery-trips/:id/deposit",
		"/delivery-trips/:id/stops/:stop_id/heading", "/delivery-trips/:id/stops/:stop_id/arrive")
	return out
}()

// shared are the parts of the dashboard every branch has in common: catalog
// changes, promotions, the books. Only admins of all branches use them.
var shared = []string{"/users", "/roles", "/permissions", "/audit-logs", "/data", "/storage", "/banners", "/flash-sales",
	"/promotions", "/reviews", "/emails", "/settings", "/ledger", "/payment-channels", "/clearing", "/clearing-settlements",
	"/bank-reconciliations", "/reports/gateway-fees", "/marketplace/listings/:id/import"}

// readable may be read by every branch, but not changed.
var readable = []string{"/categories", "/products", "/units", "/expense-categories", "/branches", "/settings/store"}

func companyOnly(key string, a middleware.Access) bool {
	method, path, _ := strings.Cut(key, " "+adminPath)
	in := func(list []string) bool {
		return slices.ContainsFunc(list, func(p string) bool { return path == p || strings.HasPrefix(path, p+"/") })
	}
	read := method == http.MethodGet
	if read && (a.Anyone || in(readable) && !strings.HasSuffix(path, "/import")) {
		return false
	}
	return in(shared) || in(readable)
}

// imports are the routes of a CSV import (RFC 0024): the template, a preview
// that saves nothing, and the import.
func imports(t accessTable, path, name, manage string) {
	t.read(path+"/import", manage)
	t.unlogged(http.MethodPost, path+"/import/preview", manage)
	t.write(http.MethodPost, path+"/import", name+".import", manage)
}

// documents lists the routes every stock and purchase document has; only a
// draft can be cancelled.
func documents(t accessTable, path, name, view, manage string) {
	t.read(path, view)
	t.read(path+"/:id", view)
	t.write(http.MethodPost, path, name+".create", manage)
	t.write(http.MethodPut, path+"/:id", name+".update", manage)
	t.write(http.MethodDelete, path+"/:id", name+".delete", manage)
	t.write(http.MethodPost, path+"/:id/post", name+".post", manage)
	t.write(http.MethodPost, path+"/:id/cancel", name+".cancel", manage)
}
