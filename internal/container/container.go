// Package container is the composition root: repositories -> usecases.
package container

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/gateway/backup/pgdump"
	"sa-ecommerce/server/internal/gateway/mail/mailjet"
	mailsandbox "sa-ecommerce/server/internal/gateway/mail/sandbox"
	"sa-ecommerce/server/internal/gateway/mail/smtp"
	"sa-ecommerce/server/internal/gateway/marketplace/simulator"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/gateway/routing/osrm"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/mail"
	"sa-ecommerce/server/internal/ports/routing"
	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repoaddress "sa-ecommerce/server/internal/repository/address"
	repoadmin "sa-ecommerce/server/internal/repository/admin"
	repoaudit "sa-ecommerce/server/internal/repository/audit"
	repobankaccount "sa-ecommerce/server/internal/repository/bankaccount"
	repobanner "sa-ecommerce/server/internal/repository/banner"
	repobooking "sa-ecommerce/server/internal/repository/booking"
	repobranch "sa-ecommerce/server/internal/repository/branch"
	repocart "sa-ecommerce/server/internal/repository/cart"
	repocash "sa-ecommerce/server/internal/repository/cash"
	repocategory "sa-ecommerce/server/internal/repository/category"
	repocustomer "sa-ecommerce/server/internal/repository/customer"
	repodelivery "sa-ecommerce/server/internal/repository/delivery"
	repofinance "sa-ecommerce/server/internal/repository/finance"
	repoflashsale "sa-ecommerce/server/internal/repository/flashsale"
	repoinventory "sa-ecommerce/server/internal/repository/inventory"
	repoledger "sa-ecommerce/server/internal/repository/ledger"
	repoloyalty "sa-ecommerce/server/internal/repository/loyalty"
	repomail "sa-ecommerce/server/internal/repository/mail"
	repomaintenance "sa-ecommerce/server/internal/repository/maintenance"
	repoorder "sa-ecommerce/server/internal/repository/order"
	repopayment "sa-ecommerce/server/internal/repository/payment"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	repopromotion "sa-ecommerce/server/internal/repository/promotion"
	repopurchasing "sa-ecommerce/server/internal/repository/purchasing"
	reporegion "sa-ecommerce/server/internal/repository/region"
	reporeport "sa-ecommerce/server/internal/repository/report"
	reporeview "sa-ecommerce/server/internal/repository/review"
	reporole "sa-ecommerce/server/internal/repository/role"
	reposession "sa-ecommerce/server/internal/repository/session"
	reposettings "sa-ecommerce/server/internal/repository/settings"
	repostock "sa-ecommerce/server/internal/repository/stock"
	repostockdoc "sa-ecommerce/server/internal/repository/stockdoc"
	repostoresale "sa-ecommerce/server/internal/repository/storesale"
	"sa-ecommerce/server/internal/storage/local"
	"sa-ecommerce/server/internal/usecase"
	usecaseaccount "sa-ecommerce/server/internal/usecase/account"
	usecaseaudit "sa-ecommerce/server/internal/usecase/audit"
	usecaseauth "sa-ecommerce/server/internal/usecase/auth"
	usecasebanner "sa-ecommerce/server/internal/usecase/banner"
	usecasebranch "sa-ecommerce/server/internal/usecase/branch"
	usecasecart "sa-ecommerce/server/internal/usecase/cart"
	usecasecash "sa-ecommerce/server/internal/usecase/cash"
	usecasecashengine "sa-ecommerce/server/internal/usecase/cashengine"
	usecasecategory "sa-ecommerce/server/internal/usecase/category"
	usecasecustomer "sa-ecommerce/server/internal/usecase/customer"
	usecasedelivery "sa-ecommerce/server/internal/usecase/delivery"
	usecasefinance "sa-ecommerce/server/internal/usecase/finance"
	usecaseflashsale "sa-ecommerce/server/internal/usecase/flashsale"
	usecaseinventory "sa-ecommerce/server/internal/usecase/inventory"
	usecaseledger "sa-ecommerce/server/internal/usecase/ledger"
	usecaseloyalty "sa-ecommerce/server/internal/usecase/loyalty"
	usecasemail "sa-ecommerce/server/internal/usecase/mail"
	usecasemaintenance "sa-ecommerce/server/internal/usecase/maintenance"
	usecasemarketplace "sa-ecommerce/server/internal/usecase/marketplace"
	usecasemedia "sa-ecommerce/server/internal/usecase/media"
	usecasenumbering "sa-ecommerce/server/internal/usecase/numbering"
	usecaseorder "sa-ecommerce/server/internal/usecase/order"
	usecaseproduct "sa-ecommerce/server/internal/usecase/product"
	usecasepromotion "sa-ecommerce/server/internal/usecase/promotion"
	usecasepurchasing "sa-ecommerce/server/internal/usecase/purchasing"
	usecaseregion "sa-ecommerce/server/internal/usecase/region"
	usecasereport "sa-ecommerce/server/internal/usecase/report"
	usecasereview "sa-ecommerce/server/internal/usecase/review"
	usecaseshipping "sa-ecommerce/server/internal/usecase/shipping"
	usecasestockdoc "sa-ecommerce/server/internal/usecase/stockdoc"
	usecasestockengine "sa-ecommerce/server/internal/usecase/stockengine"
	usecasestore "sa-ecommerce/server/internal/usecase/store"
	usecasestoresale "sa-ecommerce/server/internal/usecase/storesale"
	usecasetransfer "sa-ecommerce/server/internal/usecase/transfer"
	usecaseuser "sa-ecommerce/server/internal/usecase/user"
)

// Container exposes only usecase interfaces to the router.
type Container struct {
	CategoryUsecase    portsusecase.CategoryUsecase
	ProductUsecase     portsusecase.ProductUsecase
	MediaUsecase       portsusecase.MediaUsecase
	AuthUsecase        portsusecase.AuthUsecase
	UserUsecase        portsusecase.UserUsecase
	AuditUsecase       portsusecase.AuditUsecase
	AccountUsecase     portsusecase.AccountUsecase
	RegionUsecase      portsusecase.RegionUsecase
	CartUsecase        portsusecase.CartUsecase
	BannerUsecase      portsusecase.BannerUsecase
	FlashSaleUsecase   portsusecase.FlashSaleUsecase
	PromotionUsecase   portsusecase.PromotionUsecase
	ReportUsecase      portsusecase.ReportUsecase
	InventoryUsecase   portsusecase.InventoryUsecase
	StockDocUsecase    portsusecase.StockDocUsecase
	CashUsecase        portsusecase.CashUsecase
	PurchasingUsecase  portsusecase.PurchasingUsecase
	StoreSaleUsecase   portsusecase.StoreSaleUsecase
	ReceivableUsecase  portsusecase.ReceivableUsecase
	MarketplaceUsecase portsusecase.MarketplaceUsecase
	FinanceUsecase     portsusecase.FinanceUsecase
	LedgerUsecase      portsusecase.LedgerUsecase
	ShippingUsecase    portsusecase.ShippingUsecase
	BranchUsecase      portsusecase.BranchUsecase
	ProviderUsecase    portsusecase.ProviderUsecase
	StorageUsecase     portsusecase.StorageUsecase
	StoreUsecase       portsusecase.StoreUsecase
	TransferUsecase    portsusecase.TransferUsecase
	OrderUsecase       portsusecase.OrderUsecase
	DeliveryUsecase    portsusecase.DeliveryUsecase
	ReviewUsecase      portsusecase.ReviewUsecase
	CustomerUsecase    portsusecase.CustomerUsecase
	LoyaltyUsecase     portsusecase.LoyaltyUsecase
	NumberingUsecase   portsusecase.NumberingUsecase
	OrderNumberUsecase portsusecase.OrderNumberUsecase
	MailUsecase        portsusecase.MailUsecase
	// MaintenanceUsecase is nil without a backup folder (tests).
	MaintenanceUsecase portsusecase.MaintenanceUsecase
	// MailSandbox is set only when emails are kept instead of sent.
	MailSandbox *mailsandbox.Mailbox
	// PaymentSandbox is set only in development: its payment page signs
	// callbacks with it.
	PaymentSandbox *paymentsandbox.Gateway
	// ShippingSandbox likewise, for the courier simulator.
	ShippingSandbox *shippingsandbox.Carrier
	// MarketplaceSimulator likewise, a Shopee to try the connection with.
	MarketplaceSimulator *simulator.Simulator
	// OrderEvents must be run (Run) for order pages to hear about changes.
	OrderEvents *driver.OrderEvents
}

// New wires everything; it fails on an unknown provider name, and outside
// local development (COOKIE_SECURE=true) on the mail sandbox or a missing
// order token secret.
func New(cfg *config.Config, db *gorm.DB) (*Container, error) {
	tm := usecase.NewTransactionManager(db)

	categoryRepo := repocategory.NewRepository(db)
	productRepo := repoproduct.NewRepository(db)
	stockRepo := repostock.NewRepository()
	adminRepo := repoadmin.NewRepository(db)
	customerRepo := repocustomer.NewRepository(db)
	sessionRepo := reposession.NewRepository(db)
	regionRepo := reporegion.NewRepository(db)
	ttl := usecaseauth.TTL{Admin: cfg.Session.AdminTTL, Customer: cfg.Session.CustomerTTL}
	addressRepo := repoaddress.NewRepository(db)
	cartRepo := repocart.NewRepository(db)
	flashRepo := repoflashsale.NewRepository(db)
	inventoryRepo := repoinventory.NewRepository(db)
	ledgerRepo := repoledger.NewRepository(db)
	journals := usecaseledger.NewPosting(ledgerRepo)
	engine := usecasestockengine.New(stockRepo, journals)
	numberingRepo := repostock.NewNumbering()
	numbers := usecasenumbering.New(numberingRepo)
	stockDocUC := usecasestockdoc.NewUsecase(repostockdoc.NewRepository(db), stockRepo, inventoryRepo, engine,
		numbers, journals, tm)
	cashRepo := repocash.NewRepository(db)
	cashBook := usecasecashengine.New(cashRepo, journals)
	financeUC := usecasefinance.NewUsecase(usecasefinance.Deps{
		Repo: repofinance.NewRepository(db), Cash: cashRepo, Ledger: ledgerRepo, CashBook: cashBook, Numbers: numbers, Journals: journals, TM: tm,
	})
	settingsRepo := reposettings.NewRepository(db)
	ledgerUC := usecaseledger.NewUsecase(ledgerRepo, settingsRepo, numbers, tm)
	engine.CheckOpen, cashBook.CheckOpen = ledgerUC.CheckOpen, ledgerUC.CheckOpen
	purchasingUC := usecasepurchasing.NewUsecase(usecasepurchasing.Deps{
		Repo: repopurchasing.NewRepository(db), Cash: cashRepo, Stock: stockRepo, Inventory: inventoryRepo,
		Settings: settingsRepo, Engine: engine, CashBook: cashBook, Numbers: numbers, Journals: journals, TM: tm,
	})

	providerUC, sandboxGW, sandboxCarrier, err := providers(cfg, settingsRepo)
	if err != nil {
		return nil, err
	}
	secret, err := orderTokenSecret(cfg)
	if err != nil {
		return nil, err
	}

	sender, mailbox, err := mailSender(cfg)
	if err != nil {
		return nil, err
	}
	mailRepo, linkRepo := repomail.NewRepository(db), repomail.NewLinks(db)
	mailQueue := usecasemail.NewQueue(mailRepo)
	storageUC, err := fileStores(cfg, settingsRepo)
	if err != nil {
		return nil, err
	}
	maintenanceRepo := repomaintenance.NewRepository(db)
	mediaUC := usecasemedia.NewUsecase(local.New(cfg.Upload.Dir), cfg.Upload.PublicURL, storageUC.Places(), maintenanceRepo, !cfg.CookieSecure)
	storeUC := usecasestore.NewUsecase(settingsRepo)
	transferUC := usecasetransfer.NewUsecase(settingsRepo, cashRepo)

	branchRepo := repobranch.NewRepository(db)
	accountUC := usecaseaccount.NewUsecase(customerRepo, addressRepo, regionRepo, sessionRepo,
		repobankaccount.NewRepository(db), tm)
	shippingUC := usecaseshipping.NewUsecase(settingsRepo, branchRepo, regionRepo, providerUC.Carriers())
	loyaltyUC := usecaseloyalty.NewUsecase(settingsRepo, repoloyalty.NewRepository(db))
	promotionUC := usecasepromotion.NewUsecase(repopromotion.NewRepository(db), loyaltyUC, tm)
	orderNumbers := usecasenumbering.NewOrders(settingsRepo)
	events := driver.NewOrderEvents(cfg.DatabaseURL())
	productUC := usecaseproduct.NewUsecase(productRepo, categoryRepo, stockDocUC, tm)
	orderRepo := repoorder.NewRepository(db)
	orderUC := usecaseorder.NewUsecase(usecaseorder.Deps{
		Orders:     orderRepo,
		Branches:   branchRepo,
		Payments:   repopayment.NewRepository(db),
		Bookings:   repobooking.NewRepository(db),
		Carts:      cartRepo,
		Stock:      usecasestockengine.NewOrders(engine),
		Flash:      flashRepo,
		Promotions: promotionUC,
		Catalog:    productUC,
		Accounts:   accountUC,
		Shipping:   shippingUC,
		Gateways:   providerUC.Payments(),
		Transfers:  transferUC,
		Carriers:   providerUC.Carriers(),
		Money:      financeUC,
		Loyalty:    loyaltyUC,
		Gate:       storeUC,
		Numbers:    orderNumbers,
		Documents:  numbers,
		Mail:       mailQueue,
		Journals:   journals,
		TM:         tm,
		Events:     events,
	}, usecaseorder.Config{PaymentTTL: cfg.Order.PaymentTTL, TokenSecret: secret, FrontURL: cfg.FrontURL})

	storeSaleUC := usecasestoresale.NewUsecase(usecasestoresale.Deps{Repo: repostoresale.NewRepository(db), Customers: customerRepo, Cash: cashRepo,
		Stock: stockRepo, Inventory: inventoryRepo, Engine: engine, CashBook: cashBook, Numbers: numbers, Journals: journals,
		Loyalty: loyaltyUC, TM: tm})
	cashUC := usecasecash.NewUsecase(cashRepo, cashBook, tm)
	marketUC, marketSim, err := marketplaces(cfg, db, usecasemarketplace.Deps{Settings: settingsRepo, Cash: cashRepo, Accounts: cashUC,
		Inventory: inventoryRepo, Stock: stockRepo, Engine: engine, CashBook: cashBook, Books: financeUC, Journals: journals, TM: tm,
		Products: productUC, Images: mediaUC})
	if err != nil {
		return nil, err
	}
	authUC := usecaseauth.NewUsecase(adminRepo, customerRepo, sessionRepo, tm,
		ttl, usecaseauth.DefaultLimits(), usecaseauth.LinkDeps{Repo: linkRepo, Mail: mailQueue, Secret: secret})
	auditUC := usecaseaudit.NewUsecase(repoaudit.NewRepository(db))
	var maintenanceUC portsusecase.MaintenanceUsecase
	if cfg.Backup.Dir != "" {
		store, err := pgdump.New(pgdump.Config{DatabaseURL: cfg.DatabaseURL(), Dir: cfg.Backup.Dir, UploadDir: cfg.Upload.Dir,
			KeepDaily: cfg.Backup.KeepDaily, Container: cfg.Backup.Container})
		if err != nil {
			return nil, err
		}
		maintenanceUC = usecasemaintenance.NewUsecase(usecasemaintenance.Deps{
			Repo: maintenanceRepo, Store: store, Auth: authUC, Audit: auditUC, Shop: storeUC,
			Stock: stockDocUC, Cash: cashBook, TM: tm, Files: storageUC.Places(), Images: mediaUC,
			Reload:    func(ctx context.Context) error { return errors.Join(providerUC.Load(ctx), storageUC.Load(ctx)) },
			KeepDaily: cfg.Backup.KeepDaily,
		})
	}

	return &Container{
		MaintenanceUsecase: maintenanceUC,
		CategoryUsecase:    usecasecategory.NewUsecase(categoryRepo, tm),
		ProductUsecase:     productUC,
		MediaUsecase:       mediaUC,
		StorageUsecase:     storageUC,
		AuthUsecase:        authUC,
		UserUsecase:        usecaseuser.NewUsecase(adminRepo, reporole.NewRepository(db), sessionRepo, branchRepo, tm),
		AuditUsecase:       auditUC,
		AccountUsecase:     accountUC,
		RegionUsecase:      usecaseregion.NewUsecase(regionRepo),
		CartUsecase:        usecasecart.NewUsecase(cartRepo, branchRepo, promotionUC, storeUC, tm),
		BannerUsecase:      usecasebanner.NewUsecase(repobanner.NewRepository(db), tm),
		FlashSaleUsecase:   usecaseflashsale.NewUsecase(flashRepo, tm),
		PromotionUsecase:   promotionUC,
		ReportUsecase:      usecasereport.NewUsecase(reporeport.NewRepository(db), settingsRepo),
		InventoryUsecase:   usecaseinventory.NewUsecase(inventoryRepo, branchRepo, tm),
		StockDocUsecase:    stockDocUC,
		CashUsecase:        cashUC,
		PurchasingUsecase:  purchasingUC,
		StoreSaleUsecase:   storeSaleUC,
		ReceivableUsecase:  storeSaleUC,
		MarketplaceUsecase: marketUC,
		FinanceUsecase:     financeUC,
		LedgerUsecase:      ledgerUC,
		ShippingUsecase:    shippingUC,
		BranchUsecase:      usecasebranch.NewUsecase(branchRepo, tm),
		ProviderUsecase:    providerUC,
		StoreUsecase:       storeUC,
		TransferUsecase:    transferUC,
		OrderUsecase:       orderUC,
		DeliveryUsecase: usecasedelivery.NewUsecase(usecasedelivery.Deps{Repo: repodelivery.NewRepository(db), Orders: orderRepo,
			Admins: adminRepo, Door: orderUC, Cash: financeUC, Numbers: numbers, TM: tm,
			Shipping: shippingUC, Branches: branchRepo, Router: router(cfg)}),
		ReviewUsecase:      usecasereview.NewUsecase(settingsRepo, reporeview.NewRepository(db), orderUC),
		CustomerUsecase:    usecasecustomer.NewUsecase(customerRepo, addressRepo, loyaltyUC, tm),
		LoyaltyUsecase:     loyaltyUC,
		NumberingUsecase:   usecasenumbering.NewSettings(numberingRepo, tm),
		OrderNumberUsecase: orderNumbers,
		MailUsecase: usecasemail.NewUsecase(usecasemail.Deps{
			Repo: mailRepo, Links: linkRepo, Customers: customerRepo, OrderRepo: orderRepo, Orders: orderUC,
			Store: storeUC, Sender: sender,
		}, usecasemail.Config{FromEmail: cfg.Mail.FromEmail, FrontURL: cfg.FrontURL, TokenSecret: secret}),
		MailSandbox:          mailbox,
		PaymentSandbox:       sandboxGW,
		ShippingSandbox:      sandboxCarrier,
		MarketplaceSimulator: marketSim,
		OrderEvents:          events,
	}, nil
}

func mailSender(cfg *config.Config) (mail.Sender, *mailsandbox.Mailbox, error) {
	switch cfg.Mail.Provider {
	case "sandbox":
		if cfg.CookieSecure {
			return nil, nil, fmt.Errorf("MAIL_PROVIDER=sandbox is for development only")
		}
		b := mailsandbox.New()
		return b, b, nil
	case "mailjet":
		if cfg.Mail.MailjetAPIKeyPublic == "" || cfg.Mail.MailjetAPIKeyPrivate == "" || cfg.Mail.FromEmail == "" {
			return nil, nil, fmt.Errorf("MAIL_PROVIDER=mailjet needs MAILJET_API_KEY_PUBLIC, MAILJET_API_KEY_PRIVATE and MAIL_FROM_EMAIL")
		}
		return mailjet.New(cfg.Mail.MailjetAPIKeyPublic, cfg.Mail.MailjetAPIKeyPrivate), nil, nil
	case "smtp":
		if cfg.Mail.SMTPDSN == "" || cfg.Mail.FromEmail == "" {
			return nil, nil, fmt.Errorf("MAIL_PROVIDER=smtp needs MAIL_DSN and MAIL_FROM_EMAIL")
		}
		s, err := smtp.New(cfg.Mail.SMTPDSN)
		if err != nil {
			return nil, nil, err
		}
		return s, nil, nil
	}
	return nil, nil, fmt.Errorf("unknown MAIL_PROVIDER %q", cfg.Mail.Provider)
}

func orderTokenSecret(cfg *config.Config) ([]byte, error) {
	if cfg.Order.TokenSecret != "" {
		if len(cfg.Order.TokenSecret) < 32 {
			return nil, fmt.Errorf("ORDER_TOKEN_SECRET must be at least 32 characters")
		}
		return []byte(cfg.Order.TokenSecret), nil
	}
	if cfg.CookieSecure {
		return nil, fmt.Errorf("ORDER_TOKEN_SECRET is required")
	}
	logger.Warn("ORDER_TOKEN_SECRET is empty: guest order links stop working when the server restarts")
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return b, err
}

// router is nil without a routing server: maps then show no way.
func router(cfg *config.Config) routing.Router {
	if cfg.RoutingURL == "" {
		return nil
	}
	return osrm.New(cfg.RoutingURL)
}
