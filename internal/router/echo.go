package router

import (
	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	echoSwagger "github.com/swaggo/echo-swagger"
	"os"

	_ "sa-ecommerce/server/docs"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	handleraccount "sa-ecommerce/server/internal/handler/account"
	handleraudit "sa-ecommerce/server/internal/handler/audit"
	handlerauth "sa-ecommerce/server/internal/handler/auth"
	handlerbanner "sa-ecommerce/server/internal/handler/banner"
	handlerbranch "sa-ecommerce/server/internal/handler/branch"
	handlercart "sa-ecommerce/server/internal/handler/cart"
	handlercash "sa-ecommerce/server/internal/handler/cash"
	handlercategory "sa-ecommerce/server/internal/handler/category"
	handlercheckout "sa-ecommerce/server/internal/handler/checkout"
	handlercustomer "sa-ecommerce/server/internal/handler/customer"
	handlerdelivery "sa-ecommerce/server/internal/handler/delivery"
	handlerfinance "sa-ecommerce/server/internal/handler/finance"
	handlerflashsale "sa-ecommerce/server/internal/handler/flashsale"
	handlerhealth "sa-ecommerce/server/internal/handler/health"
	handlerinventory "sa-ecommerce/server/internal/handler/inventory"
	handlerledger "sa-ecommerce/server/internal/handler/ledger"
	handlerloyalty "sa-ecommerce/server/internal/handler/loyalty"
	handlermail "sa-ecommerce/server/internal/handler/mail"
	handlermaintenance "sa-ecommerce/server/internal/handler/maintenance"
	handlermarketplace "sa-ecommerce/server/internal/handler/marketplace"
	handlermedia "sa-ecommerce/server/internal/handler/media"
	handlernumbering "sa-ecommerce/server/internal/handler/numbering"
	handlerorder "sa-ecommerce/server/internal/handler/order"
	handlerpayment "sa-ecommerce/server/internal/handler/payment"
	handlerproduct "sa-ecommerce/server/internal/handler/product"
	handlerpromotion "sa-ecommerce/server/internal/handler/promotion"
	handlerprovider "sa-ecommerce/server/internal/handler/provider"
	handlerpurchasing "sa-ecommerce/server/internal/handler/purchasing"
	handlerregion "sa-ecommerce/server/internal/handler/region"
	handlerreport "sa-ecommerce/server/internal/handler/report"
	handlerreview "sa-ecommerce/server/internal/handler/review"
	handlershipping "sa-ecommerce/server/internal/handler/shipping"
	handlerstockdoc "sa-ecommerce/server/internal/handler/stockdoc"
	handlerstorage "sa-ecommerce/server/internal/handler/storage"
	handlerstore "sa-ecommerce/server/internal/handler/store"
	handlerstoresale "sa-ecommerce/server/internal/handler/storesale"
	handlertransfer "sa-ecommerce/server/internal/handler/transfer"
	handleruser "sa-ecommerce/server/internal/handler/user"
	"sa-ecommerce/server/internal/middleware"
)

// @title SA E-commerce API
// @version 1.0
// @description SA E-commerce server API (storefront & admin).
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Customer session: "Bearer <token>" from /v1/auth/login. Admin endpoints use the sa_admin_session cookie instead.
func NewWithEcho(cfg *config.Config, ctn *container.Container) *echo.Echo {
	healthH := handlerhealth.NewHealthHandler()
	categoryH := handlercategory.NewCategoryHandler(ctn.CategoryUsecase)
	productH := handlerproduct.NewProductHandler(ctn.ProductUsecase, ctn.ReviewUsecase, ctn.BranchUsecase, ctn.StoreUsecase)
	mediaH := handlermedia.NewMediaHandler(ctn.MediaUsecase)
	authH := handlerauth.NewAuthHandler(ctn.AuthUsecase, ctn.AuditUsecase, cfg.CookieSecure)
	userH := handleruser.NewUserHandler(ctn.UserUsecase)
	auditH := handleraudit.NewAuditHandler(ctn.AuditUsecase)
	accountH := handleraccount.NewAccountHandler(ctn.AccountUsecase)
	regionH := handlerregion.NewRegionHandler(ctn.RegionUsecase)
	cartH := handlercart.NewCartHandler(ctn.CartUsecase)
	bannerH := handlerbanner.NewBannerHandler(ctn.BannerUsecase)
	flashH := handlerflashsale.NewFlashSaleHandler(ctn.FlashSaleUsecase)
	reportH := handlerreport.NewReportHandler(ctn.ReportUsecase)
	inventoryH := handlerinventory.NewInventoryHandler(ctn.InventoryUsecase)
	stockDocH := handlerstockdoc.NewStockDocHandler(ctn.StockDocUsecase)
	cashH := handlercash.NewCashHandler(ctn.CashUsecase)
	purchH := handlerpurchasing.NewPurchasingHandler(ctn.PurchasingUsecase)
	storeSaleH := handlerstoresale.NewStoreSaleHandler(ctn.StoreSaleUsecase)
	receivableH := handlerstoresale.NewReceivableHandler(ctn.ReceivableUsecase)
	promotionH := handlerpromotion.NewPromotionHandler(ctn.PromotionUsecase)
	financeH := handlerfinance.NewFinanceHandler(ctn.FinanceUsecase)
	ledgerH := handlerledger.NewLedgerHandler(ctn.LedgerUsecase)
	checkoutH := handlercheckout.NewCheckoutHandler(ctn.OrderUsecase)
	orderH := handlerorder.NewOrderHandler(ctn.OrderUsecase, ctn.ShippingUsecase, ctn.ReviewUsecase)
	paymentH := handlerpayment.NewPaymentHandler(ctn.OrderUsecase, ctn.PaymentSandbox, cfg.FrontURL)
	customerH := handlercustomer.NewCustomerHandler(ctn.CustomerUsecase)
	numberingH := handlernumbering.NewNumberingHandler(ctn.NumberingUsecase, ctn.OrderNumberUsecase)
	loyaltyH := handlerloyalty.NewLoyaltyHandler(ctn.LoyaltyUsecase)
	reviewH := handlerreview.NewReviewHandler(ctn.ReviewUsecase)
	storeH := handlerstore.NewStoreHandler(ctn.StoreUsecase, ctn.BranchUsecase)
	courierH := handlershipping.NewCourierHandler(ctn.OrderUsecase, ctn.ShippingSandbox, cfg.FrontURL)
	mailH := handlermail.NewMailHandler(ctn.MailUsecase, ctn.MailSandbox, cfg.PublicURL)
	shippingH := handlershipping.NewShippingHandler(ctn.ShippingUsecase)
	branchH := handlerbranch.NewBranchHandler(ctn.BranchUsecase)
	deliveryH := handlerdelivery.NewDeliveryHandler(ctn.DeliveryUsecase)
	dataH := handlermaintenance.NewMaintenanceHandler(ctn.MaintenanceUsecase)
	storageH := handlerstorage.NewStorageHandler(ctn.StorageUsecase, ctn.MaintenanceUsecase)
	marketH := handlermarketplace.NewMarketplaceHandler(ctn.MarketplaceUsecase, adminURL(cfg))
	providerH := handlerprovider.NewProviderHandler(ctn.ProviderUsecase)

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	// Trust X-Forwarded-For only from loopback and private networks: a proxy
	// or the front server relaying the shopper's address (RFC 0006).
	e.IPExtractor = echo.ExtractIPFromXFFHeader()

	if cfg.EnableCORS {
		e.Use(echomw.CORSWithConfig(echomw.CORSConfig{
			AllowOrigins:     cfg.CORSOrigins,
			AllowCredentials: cfg.CORSCredentials(),
			ExposeHeaders:    []string{middleware.TraceIDHeader, "Retry-After"},
		}))
	}
	// Recover sits inside ErrorHandler so a panic still gets a JSON error body.
	e.Use(middleware.TraceID)
	e.Use(middleware.AccessLog)
	e.Use(middleware.ErrorHandler)
	e.Use(middleware.Recover)

	e.GET("/health", healthH.Check)
	if cfg.EnableSwagger {
		e.GET("/swagger/*", echoSwagger.WrapHandler)
	}

	// Images, unless visitors read them from object storage (RFC 0026).
	// The browser must keep to the image type and never run a file as a page.
	e.GET("/uploads/*", mediaH.Serve(echo.StaticDirectoryHandler(os.DirFS(cfg.Upload.Dir), false)), echomw.SecureWithConfig(echomw.SecureConfig{
		ContentTypeNosniff:    "nosniff",
		ContentSecurityPolicy: "default-src 'none'; sandbox",
	}))

	v1 := e.Group("/v1")

	// Storefront (public, read only)
	v1.GET("/store", storeH.Public)
	v1.GET("/categories", categoryH.PublicList)
	v1.GET("/categories/slug/:slug", categoryH.GetBySlug)
	// Signed in, the branches of a product are sorted by the shopper's address.
	shopper := middleware.OptionalCustomer(ctn.AuthUsecase)
	v1.GET("/products", productH.PublicList, shopper)
	v1.GET("/products/slug/:slug", productH.PublicGetBySlug, shopper)
	v1.GET("/products/:id/related", productH.PublicRelated, shopper)
	v1.GET("/products/:id/reviews", reviewH.PublicList)
	v1.GET("/banners", bannerH.PublicList)
	v1.GET("/flash-sales/current", flashH.Current)
	v1.GET("/promotions", promotionH.Public, middleware.OptionalCustomer(ctn.AuthUsecase))
	v1.GET("/banks", accountH.Banks)
	v1.GET("/regions", regionH.Provinces)
	v1.GET("/regions/:code/children", regionH.Children)

	// Customer auth & account (bearer token from the front server)
	auth := v1.Group("/auth")
	auth.POST("/register", authH.Register)
	auth.POST("/login", authH.Login)
	auth.POST("/logout", authH.Logout)
	auth.POST("/forgot-password", authH.ForgotPassword)
	auth.POST("/reset-password", authH.ResetPassword)
	auth.POST("/verify-email", authH.VerifyEmail)

	account := v1.Group("/account", middleware.RequireCustomer(ctn.AuthUsecase))
	account.GET("", accountH.Get)
	account.PUT("", accountH.Update)
	account.PUT("/password", accountH.ChangePassword)
	account.POST("/verify-email", authH.SendVerification)
	account.GET("/addresses", accountH.ListAddresses)
	account.POST("/addresses", accountH.CreateAddress)
	account.PUT("/addresses/:id", accountH.UpdateAddress)
	account.DELETE("/addresses/:id", accountH.DeleteAddress)
	account.GET("/bank-accounts", accountH.ListBankAccounts)
	account.POST("/bank-accounts", accountH.CreateBankAccount)
	account.PUT("/bank-accounts/:id", accountH.UpdateBankAccount)
	account.DELETE("/bank-accounts/:id", accountH.DeleteBankAccount)
	account.GET("/orders", orderH.ListMine)
	account.GET("/loyalty", loyaltyH.Mine)
	account.GET("/vouchers", promotionH.Mine)
	account.POST("/vouchers", promotionH.Save)

	// Cart: guest token (X-Cart-Token) and/or customer bearer token, both
	// from the front server (RFC 0004 §3)
	cart := v1.Group("/carts/current", middleware.OptionalCustomer(ctn.AuthUsecase))
	cart.GET("", cartH.Get)
	cart.POST("/items", cartH.AddItem)
	cart.PUT("/items/:variant_id", cartH.SetItem)
	cart.DELETE("/items/:variant_id", cartH.RemoveItem)

	// Checkout & orders (RFC 0004 §4). A guest opens an order with
	// X-Order-Token, a customer with the bearer token.
	checkout := v1.Group("/checkout", middleware.OptionalCustomer(ctn.AuthUsecase))
	checkout.POST("/quote", checkoutH.Quote)
	checkout.GET("/payment-methods", checkoutH.PaymentMethods)
	checkout.POST("/orders", checkoutH.Place)

	orders := v1.Group("/orders", middleware.OptionalCustomer(ctn.AuthUsecase))
	orders.GET("/:order_no", orderH.Get)
	orders.GET("/:order_no/items/:variant_id", orderH.Item)
	orders.PUT("/:order_no/items/:variant_id/review", orderH.Review)
	orders.GET("/:order_no/events", orderH.Events)
	orders.POST("/:order_no/cancel", orderH.Cancel)
	orders.PUT("/:order_no/refund-account", orderH.SetRefundAccount)
	orders.POST("/:order_no/pay", orderH.Pay)
	orders.POST("/:order_no/transfer", orderH.SubmitTransfer)
	orders.POST("/:order_no/complete", orderH.Complete)
	orders.GET("/:order_no/driver", deliveryH.OrderDriver)

	// Payment gateway callbacks: no session, the adapter checks the signature.
	v1.POST("/webhooks/payments/:provider", paymentH.Webhook)
	if ctn.PaymentSandbox != nil {
		// The sandbox gateway's simulator and payment page (development only).
		v1.GET("/sandbox/payments", paymentH.SandboxSimulator)
		v1.GET("/sandbox/payments/:invoice", paymentH.SandboxPage)
		v1.POST("/sandbox/payments/:invoice", paymentH.SandboxAct)
	}

	// Courier callbacks, likewise.
	v1.POST("/webhooks/shipping/:provider", courierH.Webhook)
	if ctn.ShippingSandbox != nil {
		// The sandbox courier's simulator (development only).
		v1.GET("/sandbox/shipments", courierH.Simulator)
		v1.POST("/sandbox/shipments", courierH.Act)
	}

	// Shopee: where the owner comes back to, and its messages.
	v1.GET("/marketplace/shopee/callback", marketH.Callback)
	v1.POST("/webhooks/shopee", marketH.Push)
	if ctn.MarketplaceSimulator != nil {
		// The simulated Shopee (development only).
		simH := handlermarketplace.NewSimulatorHandler(ctn.MarketplaceSimulator)
		v1.GET("/sandbox/shopee", simH.Page)
		v1.POST("/sandbox/shopee", simH.Act)
		v1.GET("/sandbox/shopee/auth", simH.Auth)
		v1.POST("/sandbox/shopee/auth", simH.Authorize)
		v1.Any("/sandbox/shopee/api/*", simH.API)
		v1.GET("/sandbox/shopee/images/:id", simH.Image)
	}

	if ctn.MailSandbox != nil {
		// Where a store that sends nothing keeps its emails (development only).
		v1.GET("/sandbox/emails", mailH.SandboxList)
		v1.GET("/sandbox/emails/:id", mailH.SandboxShow)
	}

	// Admin: session cookie, plus an Origin check against CSRF (RFC 0006)
	admin := v1.Group("/admin", middleware.CheckOrigin(cfg.AdminOrigins))
	admin.POST("/auth/login", authH.AdminLogin)
	admin.POST("/auth/logout", authH.AdminLogout)

	// Every admin route below also needs a line in access.go (RFC 0021).
	signedIn := middleware.Admin(adminAccess(), ctn.AuthUsecase, ctn.AuditUsecase, cfg.CookieSecure)
	admin.GET("/auth/me", authH.AdminMe, signedIn)
	admin.PUT("/auth/password", authH.AdminChangePassword, signedIn)

	users := admin.Group("/users", signedIn)
	users.GET("", userH.List)
	users.POST("", userH.Create)
	users.GET("/:id", userH.Get)
	users.PUT("/:id", userH.Update)
	users.PUT("/:id/password", userH.SetPassword)
	roles := admin.Group("/roles", signedIn)
	roles.GET("", userH.Roles)
	roles.POST("", userH.CreateRole)
	roles.GET("/:id", userH.Role)
	roles.PUT("/:id", userH.UpdateRole)
	roles.DELETE("/:id", userH.DeleteRole)
	admin.GET("/permissions", userH.Permissions, signedIn)
	admin.GET("/audit-logs", auditH.List, signedIn)

	data := admin.Group("/data", signedIn)
	data.GET("/backups", dataH.Backups)
	data.POST("/backups", dataH.Backup)
	data.GET("/backups/:name/file", dataH.Download)
	data.DELETE("/backups/:name", dataH.Delete)
	data.GET("/purge", dataH.Preview)
	data.POST("/purge", dataH.Purge)
	data.POST("/images/move", dataH.MoveImages)

	files := admin.Group("/storage", signedIn)
	files.GET("/providers", storageH.List)
	files.PUT("/providers/:provider", storageH.Save)
	files.DELETE("/providers/:provider", storageH.Disconnect)
	files.POST("/providers/:provider/test", storageH.Test)
	files.DELETE("/active", storageH.UseServer)

	categories := admin.Group("/categories", signedIn)
	categories.GET("", categoryH.List)
	categories.GET("/import", categoryH.ImportTemplate)
	categories.POST("/import/preview", categoryH.PreviewImport)
	categories.POST("/import", categoryH.Import)
	categories.GET("/:id", categoryH.Get)
	categories.POST("", categoryH.Create)
	categories.PUT("/:id", categoryH.Update)
	categories.DELETE("/:id", categoryH.Delete)

	products := admin.Group("/products", signedIn)
	products.GET("", productH.List)
	products.GET("/import", productH.ImportTemplate)
	products.POST("/import/preview", productH.PreviewImport)
	products.POST("/import", productH.Import)
	products.GET("/:id", productH.Get)
	products.POST("", productH.Create)
	products.PUT("/shop-only", productH.SetShopOnly)
	products.PUT("/:id", productH.Update)
	products.DELETE("/:id", productH.Delete)

	banners := admin.Group("/banners", signedIn)
	banners.GET("", bannerH.List)
	banners.PUT("/reorder", bannerH.Reorder)
	banners.GET("/:id", bannerH.Get)
	banners.POST("", bannerH.Create)
	banners.PUT("/:id", bannerH.Update)
	banners.DELETE("/:id", bannerH.Delete)

	flashSales := admin.Group("/flash-sales", signedIn)
	flashSales.GET("", flashH.List)
	flashSales.GET("/:id", flashH.Get)
	flashSales.POST("", flashH.Create)
	flashSales.PUT("/:id", flashH.Update)
	flashSales.DELETE("/:id", flashH.Delete)
	admin.GET("/variants", flashH.SearchVariants, signedIn)

	// Promotions & vouchers (RFC 0018).
	promotions := admin.Group("/promotions", signedIn)
	promotions.GET("", promotionH.List)
	promotions.POST("", promotionH.Create)
	promotions.GET("/:id", promotionH.Get)
	promotions.PUT("/:id", promotionH.Update)
	promotions.DELETE("/:id", promotionH.Delete)
	promotions.POST("/:id/status", promotionH.SetStatus)
	promotions.GET("/:id/orders", promotionH.Orders)
	promotions.GET("/:id/vouchers", promotionH.Vouchers)
	promotions.POST("/:id/vouchers", promotionH.AddVouchers)
	promotions.PUT("/:id/vouchers/:voucher_id", promotionH.UpdateVoucher)
	promotions.DELETE("/:id/vouchers/:voucher_id", promotionH.DeleteVoucher)

	reports := admin.Group("/reports", signedIn)
	reports.GET("/sales", reportH.Sales)
	reports.GET("/profit", reportH.Profit)
	reports.GET("/stock-value", reportH.StockValue)
	reports.GET("/purchases", reportH.Purchases)
	reports.GET("/payable-aging", reportH.PayableAging)
	reports.GET("/gateway-fees", reportH.GatewayFees)
	reports.GET("/tables/:code", reportH.Table)

	adminOrderH := handlerorder.NewAdminOrderHandler(orderH, ctn.ShippingSandbox)
	adminOrders := admin.Group("/orders", signedIn)
	adminOrders.GET("", adminOrderH.List)
	adminOrders.GET("/events", adminOrderH.Events)
	adminOrders.GET("/:order_no", adminOrderH.Get)
	adminOrders.POST("/:order_no/process", adminOrderH.Process)
	adminOrders.POST("/:order_no/ship", adminOrderH.Ship)
	adminOrders.POST("/:order_no/courier", adminOrderH.BookCourier)
	adminOrders.POST("/:order_no/courier/cancel", adminOrderH.CancelCourier)
	adminOrders.POST("/:order_no/courier/refresh", adminOrderH.RefreshCourier)
	adminOrders.PUT("/:order_no/shipment", adminOrderH.UpdateTracking)
	adminOrders.POST("/:order_no/shipment/events", adminOrderH.Track)
	adminOrders.POST("/:order_no/deliver", adminOrderH.Deliver)
	adminOrders.POST("/:order_no/cancel", adminOrderH.Cancel)
	adminOrders.POST("/:order_no/cancel-request/approve", adminOrderH.ApproveCancel)
	adminOrders.POST("/:order_no/cancel-request/reject", adminOrderH.RejectCancel)
	adminOrders.GET("/:order_no/transfer/proof", adminOrderH.TransferProof)
	adminOrders.POST("/:order_no/transfer/receive", adminOrderH.ReceiveTransfer)
	adminOrders.POST("/:order_no/transfer/reject", adminOrderH.RejectTransfer)
	adminOrders.POST("/:order_no/refund-done", adminOrderH.RefundDone)
	adminOrders.PUT("/:order_no/refund-account", adminOrderH.SetRefundAccount)
	adminOrders.POST("/:order_no/refund-account/reject", adminOrderH.RejectRefundAccount)
	admin.GET("/refunds", adminOrderH.Refunds, signedIn)

	// Reviews (RFC 0016).
	admin.GET("/reviews", reviewH.List, signedIn)
	admin.PUT("/reviews/:id/visibility", reviewH.SetVisibility, signedIn)
	admin.PUT("/reviews/:id/reply", reviewH.Reply, signedIn)
	admin.GET("/settings/reviews", reviewH.GetSettings, signedIn)
	admin.PUT("/settings/reviews", reviewH.PutSettings, signedIn)

	// Store identity and SEO (RFC 0013).
	admin.GET("/customers", customerH.List, signedIn)
	admin.GET("/customers/:id", customerH.Get, signedIn)
	admin.POST("/customers", customerH.Create, signedIn)
	admin.PUT("/customers/:id", customerH.Update, signedIn)
	admin.GET("/settings/loyalty", loyaltyH.GetSettings, signedIn)
	admin.PUT("/settings/loyalty", loyaltyH.PutSettings, signedIn)
	admin.GET("/settings/numbering", numberingH.List, signedIn)
	admin.PUT("/settings/numbering/:doc_type", numberingH.Update, signedIn)
	admin.GET("/settings/order-number", numberingH.OrderFormat, signedIn)
	admin.PUT("/settings/order-number", numberingH.SaveOrderFormat, signedIn)
	admin.GET("/settings/store", storeH.GetProfile, signedIn)
	admin.PUT("/settings/store", storeH.PutProfile, signedIn)
	admin.GET("/settings/storefront", storeH.GetStorefront, signedIn)
	admin.PUT("/settings/storefront", storeH.PutStorefront, signedIn)
	admin.GET("/settings/seo", storeH.GetSEO, signedIn)
	admin.PUT("/settings/seo", storeH.PutSEO, signedIn)
	admin.GET("/settings/email", mailH.Status, signedIn)
	admin.POST("/settings/email/test", mailH.Test, signedIn)
	admin.GET("/emails", mailH.List, signedIn)
	admin.POST("/emails/:id/retry", mailH.Retry, signedIn)
	// Branches (RFC 0027).
	admin.GET("/branches", branchH.List, signedIn)
	admin.POST("/branches", branchH.Create, signedIn)
	admin.GET("/branches/:id", branchH.Get, signedIn)
	admin.PUT("/branches/:id", branchH.Update, signedIn)
	admin.PUT("/branches/:id/active", branchH.SetActive, signedIn)
	admin.GET("/branches/:id/shipping", shippingH.Get, signedIn)
	admin.PUT("/branches/:id/shipping", shippingH.Put, signedIn)
	admin.GET("/settings/couriers", shippingH.Couriers, signedIn)
	admin.PUT("/settings/couriers", shippingH.SaveCouriers, signedIn)
	admin.GET("/settings/providers", providerH.List, signedIn)
	admin.PUT("/settings/providers/:provider", providerH.Save, signedIn)
	admin.DELETE("/settings/providers/:provider", providerH.Disconnect, signedIn)
	admin.POST("/settings/providers/:provider/test", providerH.Test, signedIn)
	transferH := handlertransfer.NewTransferHandler(ctn.TransferUsecase)
	admin.GET("/settings/bank-transfer", transferH.Get, signedIn)
	admin.PUT("/settings/bank-transfer", transferH.Put, signedIn)
	admin.GET("/settings/payment-routes", providerH.PaymentRoutes, signedIn)
	admin.PUT("/settings/payment-routes", providerH.SavePaymentRoutes, signedIn)
	admin.GET("/settings/shipping-routes", providerH.ShippingRoutes, signedIn)
	admin.PUT("/settings/shipping-routes", providerH.SaveShippingRoutes, signedIn)

	// Store delivery (RFC 0023).
	admin.GET("/drivers", deliveryH.Drivers, signedIn)
	admin.GET("/drivers/candidates", deliveryH.Candidates, signedIn)
	admin.POST("/drivers", deliveryH.AddDriver, signedIn)
	admin.PUT("/drivers/:id", deliveryH.UpdateDriver, signedIn)
	admin.GET("/my-trips", deliveryH.MyTrips, signedIn)
	admin.GET("/my-trips/summary", deliveryH.MySummary, signedIn)
	trips := admin.Group("/delivery-trips", signedIn)
	trips.GET("", deliveryH.Trips)
	trips.POST("", deliveryH.CreateTrip)
	trips.GET("/ready-orders", deliveryH.ReadyOrders)
	trips.GET("/:id", deliveryH.Trip)
	trips.GET("/:id/route", deliveryH.Route)
	trips.PUT("/:id", deliveryH.UpdateTrip)
	trips.POST("/:id/orders", deliveryH.AddOrder)
	trips.POST("/:id/cancel", deliveryH.CancelTrip)
	trips.POST("/:id/start", deliveryH.Start)
	trips.POST("/:id/finish", deliveryH.Finish)
	trips.PUT("/:id/stops/:stop_id/pin", deliveryH.Pin)
	trips.POST("/:id/stops/:stop_id/heading", deliveryH.Head)
	trips.POST("/:id/stops/:stop_id/arrive", deliveryH.Arrive)
	trips.POST("/:id/stops/:stop_id/fail", deliveryH.Fail)
	trips.POST("/:id/stops/:stop_id/qris", deliveryH.QRIS)
	trips.PUT("/:id/position", deliveryH.SetPosition)
	trips.POST("/:id/deposit", deliveryH.Deposit)

	// Stock (RFC 0010 §12).
	admin.GET("/stock", inventoryH.Stock, signedIn)
	admin.GET("/stock-movements", inventoryH.Ledger, signedIn)
	admin.GET("/variants/:id/batches", inventoryH.Batches, signedIn)
	admin.POST("/variants/:id/stock-adjustments", stockDocH.QuickAdjust, signedIn)
	admin.GET("/warehouses", inventoryH.Warehouses, signedIn)
	admin.POST("/warehouses", inventoryH.CreateWarehouse, signedIn)
	admin.PUT("/warehouses/:id", inventoryH.UpdateWarehouse, signedIn)
	admin.PUT("/warehouses/:id/active", inventoryH.SetWarehouseActive, signedIn)
	admin.POST("/warehouses/:id/online", inventoryH.SetOnlineWarehouse, signedIn)
	admin.GET("/units", inventoryH.Units, signedIn)
	admin.POST("/units", inventoryH.CreateUnit, signedIn)
	admin.PUT("/units/:id", inventoryH.UpdateUnit, signedIn)

	adj := admin.Group("/stock-adjustments", signedIn)
	adj.GET("", stockDocH.ListAdjustments)
	adj.POST("", stockDocH.CreateAdjustment)
	adj.GET("/import", stockDocH.AdjustmentImportTemplate)
	adj.POST("/import/preview", stockDocH.PreviewAdjustmentImport)
	adj.POST("/import", stockDocH.ImportAdjustment)
	adj.GET("/:id", stockDocH.GetAdjustment)
	adj.PUT("/:id", stockDocH.UpdateAdjustment)
	adj.DELETE("/:id", stockDocH.DeleteAdjustment)
	adj.POST("/:id/post", stockDocH.PostAdjustment)
	adj.POST("/:id/cancel", stockDocH.CancelAdjustment)

	opn := admin.Group("/stock-opnames", signedIn)
	opn.GET("", stockDocH.ListOpnames)
	opn.POST("", stockDocH.CreateOpname)
	opn.GET("/import", stockDocH.OpnameImportTemplate)
	opn.POST("/import/preview", stockDocH.PreviewOpnameImport)
	opn.POST("/import", stockDocH.ImportOpname)
	opn.GET("/:id/import", stockDocH.CountSheet)
	opn.POST("/:id/import/preview", stockDocH.PreviewCountImport)
	opn.POST("/:id/import", stockDocH.ImportCount)
	opn.GET("/:id", stockDocH.GetOpname)
	opn.DELETE("/:id", stockDocH.DeleteOpname)
	opn.GET("/:id/items", stockDocH.OpnameItems)
	opn.POST("/:id/counts", stockDocH.CountOpname)
	opn.POST("/:id/post", stockDocH.PostOpname)
	opn.POST("/:id/cancel", stockDocH.CancelOpname)

	trf := admin.Group("/stock-transfers", signedIn)
	trf.GET("", stockDocH.ListTransfers)
	trf.POST("", stockDocH.CreateTransfer)
	trf.GET("/:id", stockDocH.GetTransfer)
	trf.PUT("/:id", stockDocH.UpdateTransfer)
	trf.DELETE("/:id", stockDocH.DeleteTransfer)
	trf.POST("/:id/post", stockDocH.PostTransfer)
	trf.POST("/:id/cancel", stockDocH.CancelTransfer)

	// Cash & bank accounts (RFC 0012 §1–2).
	cash := admin.Group("/cash-accounts", signedIn)
	cash.GET("", cashH.List)
	cash.POST("", cashH.Create)
	cash.PUT("/:id", cashH.Update)
	cash.PUT("/:id/active", cashH.SetActive)
	cash.GET("/:id/entries", cashH.Entries)

	// Cash transactions, payouts and bank reconciliation (RFC 0012 §3–7).
	admin.GET("/expense-categories", financeH.Categories, signedIn)
	admin.POST("/expense-categories", financeH.CreateCategory, signedIn)
	admin.PUT("/expense-categories/:id", financeH.UpdateCategory, signedIn)
	cashTx := admin.Group("/cash-transactions", signedIn)
	cashTx.GET("", financeH.ListTransactions)
	cashTx.POST("", financeH.CreateTransaction)
	cashTx.GET("/accounts", financeH.TransactionAccounts)
	cashTx.GET("/:id", financeH.GetTransaction)
	cashTx.POST("/:id/void", financeH.VoidTransaction)
	admin.GET("/payment-channels", financeH.Channels, signedIn)
	admin.PUT("/payment-channels/:id", financeH.UpdateChannel, signedIn)
	admin.GET("/clearing/outstanding", financeH.Outstanding, signedIn)
	admin.GET("/clearing/pending", financeH.Pending, signedIn)
	cs := admin.Group("/clearing-settlements", signedIn)
	cs.GET("", financeH.ListSettlements)
	cs.POST("", financeH.CreateSettlement)
	cs.GET("/:id", financeH.GetSettlement)
	cs.POST("/:id/cancel", financeH.CancelSettlement)
	rec := admin.Group("/bank-reconciliations", signedIn)
	rec.GET("", financeH.ListReconciliations)
	rec.POST("", financeH.CreateReconciliation)
	rec.GET("/:id", financeH.GetReconciliation)
	rec.PUT("/:id", financeH.UpdateReconciliation)
	rec.DELETE("/:id", financeH.DeleteReconciliation)
	rec.GET("/:id/entries", financeH.ReconciliationEntries)
	rec.POST("/:id/tick", financeH.Tick)
	rec.POST("/:id/adjust", financeH.Adjust)
	rec.POST("/:id/complete", financeH.Complete)
	rec.POST("/:id/reopen", financeH.Reopen)

	// Accounting (RFC 0017).
	led := admin.Group("/ledger", signedIn)
	led.GET("/state", ledgerH.State)
	led.PUT("/start", ledgerH.SetStart)
	led.GET("/close-check", ledgerH.CloseCheck)
	led.POST("/close", ledgerH.Close)
	led.POST("/reopen", ledgerH.Reopen)
	led.PUT("/fiscal-year", ledgerH.SetFiscalYear)
	led.GET("/years", ledgerH.Years)
	led.POST("/years/:year/close", ledgerH.CloseYear)
	led.POST("/years/:year/reopen", ledgerH.ReopenYear)
	led.GET("/accounts", ledgerH.Accounts)
	led.POST("/accounts", ledgerH.CreateAccount)
	led.PUT("/accounts/:id", ledgerH.UpdateAccount)
	led.DELETE("/accounts/:id", ledgerH.DeleteAccount)
	led.GET("/accounts/:id/entries", ledgerH.AccountEntries)
	led.GET("/links", ledgerH.Links)
	led.PUT("/links", ledgerH.SaveLink)
	led.GET("/journals", ledgerH.Journals)
	led.POST("/journals", ledgerH.CreateJournal)
	led.GET("/journals/:id", ledgerH.Journal)
	led.POST("/journals/:id/reverse", ledgerH.ReverseJournal)
	led.GET("/trial-balance", ledgerH.TrialBalance)
	led.GET("/income-statement", ledgerH.IncomeStatement)
	led.GET("/months", ledgerH.Months)
	led.GET("/balance-sheet", ledgerH.BalanceSheet)
	led.GET("/cash-flow", ledgerH.CashFlow)

	// Purchasing (RFC 0011).
	admin.GET("/settings/tax", purchH.GetTax, signedIn)
	admin.PUT("/settings/tax", purchH.PutTax, signedIn)
	sup := admin.Group("/suppliers", signedIn)
	sup.GET("", purchH.ListSuppliers)
	sup.POST("", purchH.CreateSupplier)
	sup.GET("/import", purchH.SupplierImportTemplate)
	sup.POST("/import/preview", purchH.PreviewSupplierImport)
	sup.POST("/import", purchH.ImportSuppliers)
	sup.GET("/:id", purchH.GetSupplier)
	sup.PUT("/:id", purchH.UpdateSupplier)
	sup.PUT("/:id/active", purchH.SetSupplierActive)
	sup.DELETE("/:id", purchH.DeleteSupplier)
	pur := admin.Group("/purchases", signedIn)
	pur.GET("", purchH.ListPurchases)
	pur.POST("", purchH.CreatePurchase)
	pur.POST("/calculate", purchH.CalculatePurchase)
	pur.GET("/:id", purchH.GetPurchase)
	pur.PUT("/:id", purchH.UpdatePurchase)
	pur.DELETE("/:id", purchH.DeletePurchase)
	pur.POST("/:id/post", purchH.PostPurchase)
	pur.POST("/:id/cancel", purchH.CancelPurchase)
	pur.POST("/:id/void", purchH.VoidPurchase)
	admin.GET("/payables", purchH.Payables, signedIn)
	pay := admin.Group("/supplier-payments", signedIn)
	pay.GET("", purchH.ListPayments)
	pay.POST("", purchH.CreatePayment)
	pay.GET("/:id", purchH.GetPayment)
	pay.POST("/:id/void", purchH.VoidPayment)
	ret := admin.Group("/purchase-returns", signedIn)
	ret.GET("", purchH.ListReturns)
	ret.POST("", purchH.CreateReturn)
	ret.GET("/:id", purchH.GetReturn)
	ret.PUT("/:id", purchH.UpdateReturn)
	ret.DELETE("/:id", purchH.DeleteReturn)
	ret.POST("/:id/post", purchH.PostReturn)
	ret.POST("/:id/cancel", purchH.CancelReturn)

	// Sales in a store (RFC 0029).
	sales := admin.Group("/store-sales", signedIn)
	sales.GET("", storeSaleH.List)
	sales.POST("", storeSaleH.Create)
	sales.GET("/items", storeSaleH.Items)
	sales.GET("/customers", customerH.Pick)
	sales.POST("/calculate", storeSaleH.Calculate)
	sales.GET("/:id", storeSaleH.Get)
	sales.PUT("/:id", storeSaleH.Update)
	sales.DELETE("/:id", storeSaleH.Delete)
	sales.POST("/:id/post", storeSaleH.Post)
	sales.POST("/:id/cancel", storeSaleH.Cancel)
	sales.POST("/:id/void", storeSaleH.Void)
	sales.POST("/:id/returns", storeSaleH.Return)
	market := admin.Group("/marketplace", signedIn)
	market.GET("/app", marketH.App)
	market.PUT("/app", marketH.SaveApp)
	market.POST("/connect", marketH.Connect)
	market.GET("/shops", marketH.Shops)
	market.PUT("/shops/:id", marketH.SaveShop)
	market.POST("/shops/:id/disconnect", marketH.Disconnect)
	market.POST("/shops/:id/sync", marketH.Sync)
	market.POST("/shops/:id/links", marketH.FillLinks)
	market.GET("/listings", marketH.Listings)
	market.PUT("/listings/:id/variant", marketH.MapListing)
	market.POST("/listings/:id/import", marketH.Import)
	market.GET("/shops/:id/draft", marketH.Draft)
	market.GET("/shops/:id/categories", marketH.Categories)
	market.GET("/shops/:id/categories/:category_id", marketH.CategoryForm)
	market.GET("/shops/:id/categories/:category_id/brands", marketH.Brands)
	market.POST("/shops/:id/publish", marketH.Publish)
	market.GET("/orders", marketH.Orders)
	market.GET("/orders/:id", marketH.Order)
	market.POST("/orders/:id/refresh", marketH.Refresh)
	market.POST("/orders/:id/returns", marketH.Return)
	market.GET("/wallet", marketH.Wallet)
	market.POST("/wallet/:id/book", marketH.BookWallet)
	market.POST("/wallet/:id/ignore", marketH.IgnoreWallet)
	admin.GET("/receivables", receivableH.List, signedIn)
	admin.GET("/receivables/:id", receivableH.Debt, signedIn)
	admin.GET("/receivable-payments", receivableH.Payments, signedIn)
	admin.POST("/receivable-payments", receivableH.Pay, signedIn)
	admin.GET("/receivable-payments/:id", receivableH.Payment, signedIn)
	admin.POST("/receivable-payments/:id/void", receivableH.VoidPayment, signedIn)
	admin.POST("/uploads/images", mediaH.UploadImage, signedIn)

	return e
}

// adminURL is the dashboard; empty keeps to this server.
func adminURL(cfg *config.Config) string {
	if len(cfg.AdminOrigins) == 0 {
		return ""
	}
	return cfg.AdminOrigins[0]
}
