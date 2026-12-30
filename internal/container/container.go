// Package container is the composition root: repositories -> usecases.
package container

import (
	"crypto/rand"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/gateway/mail/mailjet"
	mailsandbox "sa-ecommerce/server/internal/gateway/mail/sandbox"
	"sa-ecommerce/server/internal/gateway/mail/smtp"
	"sa-ecommerce/server/internal/gateway/payment/doku"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/gateway/shipping/biteship"
	"sa-ecommerce/server/internal/gateway/shipping/kiriminaja"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/mail"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/shipping"
	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repoaddress "sa-ecommerce/server/internal/repository/address"
	repoadmin "sa-ecommerce/server/internal/repository/admin"
	repoaudit "sa-ecommerce/server/internal/repository/audit"
	repobankaccount "sa-ecommerce/server/internal/repository/bankaccount"
	repobanner "sa-ecommerce/server/internal/repository/banner"
	repobooking "sa-ecommerce/server/internal/repository/booking"
	repocart "sa-ecommerce/server/internal/repository/cart"
	repocash "sa-ecommerce/server/internal/repository/cash"
	repocategory "sa-ecommerce/server/internal/repository/category"
	repocustomer "sa-ecommerce/server/internal/repository/customer"
	repofinance "sa-ecommerce/server/internal/repository/finance"
	repoflashsale "sa-ecommerce/server/internal/repository/flashsale"
	repoinventory "sa-ecommerce/server/internal/repository/inventory"
	repoledger "sa-ecommerce/server/internal/repository/ledger"
	repoloyalty "sa-ecommerce/server/internal/repository/loyalty"
	repomail "sa-ecommerce/server/internal/repository/mail"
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
	"sa-ecommerce/server/internal/storage/local"
	"sa-ecommerce/server/internal/usecase"
	usecaseaccount "sa-ecommerce/server/internal/usecase/account"
	usecaseaudit "sa-ecommerce/server/internal/usecase/audit"
	usecaseauth "sa-ecommerce/server/internal/usecase/auth"
	usecasebanner "sa-ecommerce/server/internal/usecase/banner"
	usecasecart "sa-ecommerce/server/internal/usecase/cart"
	usecasecash "sa-ecommerce/server/internal/usecase/cash"
	usecasecashengine "sa-ecommerce/server/internal/usecase/cashengine"
	usecasecategory "sa-ecommerce/server/internal/usecase/category"
	usecasecustomer "sa-ecommerce/server/internal/usecase/customer"
	usecasefinance "sa-ecommerce/server/internal/usecase/finance"
	usecaseflashsale "sa-ecommerce/server/internal/usecase/flashsale"
	usecaseinventory "sa-ecommerce/server/internal/usecase/inventory"
	usecaseledger "sa-ecommerce/server/internal/usecase/ledger"
	usecaseloyalty "sa-ecommerce/server/internal/usecase/loyalty"
	usecasemail "sa-ecommerce/server/internal/usecase/mail"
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
	FinanceUsecase     portsusecase.FinanceUsecase
	LedgerUsecase      portsusecase.LedgerUsecase
	ShippingUsecase    portsusecase.ShippingUsecase
	StoreUsecase       portsusecase.StoreUsecase
	OrderUsecase       portsusecase.OrderUsecase
	ReviewUsecase      portsusecase.ReviewUsecase
	CustomerUsecase    portsusecase.CustomerUsecase
	LoyaltyUsecase     portsusecase.LoyaltyUsecase
	NumberingUsecase   portsusecase.NumberingUsecase
	OrderNumberUsecase portsusecase.OrderNumberUsecase
	MailUsecase        portsusecase.MailUsecase
	// MailSandbox is set only when emails are kept instead of sent.
	MailSandbox *mailsandbox.Mailbox
	// PaymentSandbox is set only when the sandbox gateway is in use: its
	// payment page signs callbacks with it.
	PaymentSandbox *paymentsandbox.Gateway
	// ShippingSandbox likewise, for the courier simulator.
	ShippingSandbox *shippingsandbox.Carrier
	// OrderEvents must be run (Run) for order pages to hear about changes.
	OrderEvents *driver.OrderEvents
}

// New wires everything; it fails on an unknown provider name, and outside
// local development (COOKIE_SECURE=true) on sandbox providers or a missing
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
	engine := usecasestockengine.New(stockRepo)
	numberingRepo := repostock.NewNumbering()
	numbers := usecasenumbering.New(numberingRepo)
	stockDocUC := usecasestockdoc.NewUsecase(repostockdoc.NewRepository(db), stockRepo, inventoryRepo, engine,
		numbers, tm)
	cashRepo := repocash.NewRepository(db)
	cashBook := usecasecashengine.New(cashRepo)
	financeUC := usecasefinance.NewUsecase(usecasefinance.Deps{
		Repo: repofinance.NewRepository(db), Cash: cashRepo, CashBook: cashBook, Numbers: numbers, TM: tm,
	})
	settingsRepo := reposettings.NewRepository(db)
	ledgerUC := usecaseledger.NewUsecase(repoledger.NewRepository(db), settingsRepo, numbers, tm)
	engine.CheckOpen, cashBook.CheckOpen = ledgerUC.CheckOpen, ledgerUC.CheckOpen
	purchasingUC := usecasepurchasing.NewUsecase(usecasepurchasing.Deps{
		Repo: repopurchasing.NewRepository(db), Cash: cashRepo, Stock: stockRepo, Inventory: inventoryRepo,
		Settings: settingsRepo, Engine: engine, CashBook: cashBook, Numbers: numbers, TM: tm,
	})

	gateway, sandboxGW, err := paymentGateway(cfg)
	if err != nil {
		return nil, err
	}
	carrier, sandboxCarrier, err := shippingCarrier(cfg)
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
	storeUC := usecasestore.NewUsecase(settingsRepo)

	accountUC := usecaseaccount.NewUsecase(customerRepo, addressRepo, regionRepo, sessionRepo,
		repobankaccount.NewRepository(db), tm)
	shippingUC := usecaseshipping.NewUsecase(settingsRepo, regionRepo, carrier)
	loyaltyUC := usecaseloyalty.NewUsecase(settingsRepo, repoloyalty.NewRepository(db))
	promotionUC := usecasepromotion.NewUsecase(repopromotion.NewRepository(db), loyaltyUC, tm)
	orderNumbers := usecasenumbering.NewOrders(settingsRepo)
	events := driver.NewOrderEvents(cfg.DatabaseURL())
	productUC := usecaseproduct.NewUsecase(productRepo, categoryRepo, stockDocUC, tm)
	orderRepo := repoorder.NewRepository(db)
	orderUC := usecaseorder.NewUsecase(usecaseorder.Deps{
		Orders:     orderRepo,
		Payments:   repopayment.NewRepository(db),
		Bookings:   repobooking.NewRepository(db),
		Carts:      cartRepo,
		Stock:      usecasestockengine.NewOrders(engine),
		Flash:      flashRepo,
		Promotions: promotionUC,
		Catalog:    productUC,
		Accounts:   accountUC,
		Shipping:   shippingUC,
		Gateway:    gateway,
		Carrier:    carrier,
		Money:      financeUC,
		Loyalty:    loyaltyUC,
		Numbers:    orderNumbers,
		Documents:  numbers,
		Mail:       mailQueue,
		TM:         tm,
		Events:     events,
	}, usecaseorder.Config{PaymentTTL: cfg.Order.PaymentTTL, TokenSecret: secret, FrontURL: cfg.FrontURL})

	return &Container{
		CategoryUsecase: usecasecategory.NewUsecase(categoryRepo, tm),
		ProductUsecase:  productUC,
		MediaUsecase:    usecasemedia.NewUsecase(local.New(cfg.Upload.Dir, cfg.Upload.PublicURL)),
		AuthUsecase: usecaseauth.NewUsecase(adminRepo, customerRepo, sessionRepo, tm,
			ttl, usecaseauth.DefaultLimits(), usecaseauth.LinkDeps{Repo: linkRepo, Mail: mailQueue, Secret: secret}),
		UserUsecase:        usecaseuser.NewUsecase(adminRepo, reporole.NewRepository(db), sessionRepo, tm),
		AuditUsecase:       usecaseaudit.NewUsecase(repoaudit.NewRepository(db)),
		AccountUsecase:     accountUC,
		RegionUsecase:      usecaseregion.NewUsecase(regionRepo),
		CartUsecase:        usecasecart.NewUsecase(cartRepo, promotionUC, tm),
		BannerUsecase:      usecasebanner.NewUsecase(repobanner.NewRepository(db), tm),
		FlashSaleUsecase:   usecaseflashsale.NewUsecase(flashRepo, tm),
		PromotionUsecase:   promotionUC,
		ReportUsecase:      usecasereport.NewUsecase(reporeport.NewRepository(db), settingsRepo),
		InventoryUsecase:   usecaseinventory.NewUsecase(inventoryRepo, tm),
		StockDocUsecase:    stockDocUC,
		CashUsecase:        usecasecash.NewUsecase(cashRepo, cashBook, tm),
		PurchasingUsecase:  purchasingUC,
		FinanceUsecase:     financeUC,
		LedgerUsecase:      ledgerUC,
		ShippingUsecase:    shippingUC,
		StoreUsecase:       storeUC,
		OrderUsecase:       orderUC,
		ReviewUsecase:      usecasereview.NewUsecase(settingsRepo, reporeview.NewRepository(db), orderUC),
		CustomerUsecase:    usecasecustomer.NewUsecase(customerRepo, addressRepo, loyaltyUC),
		LoyaltyUsecase:     loyaltyUC,
		NumberingUsecase:   usecasenumbering.NewSettings(numberingRepo, tm),
		OrderNumberUsecase: orderNumbers,
		MailUsecase: usecasemail.NewUsecase(usecasemail.Deps{
			Repo: mailRepo, Links: linkRepo, Customers: customerRepo, OrderRepo: orderRepo, Orders: orderUC,
			Store: storeUC, Sender: sender,
		}, usecasemail.Config{FromEmail: cfg.Mail.FromEmail, FrontURL: cfg.FrontURL, TokenSecret: secret}),
		MailSandbox:     mailbox,
		PaymentSandbox:  sandboxGW,
		ShippingSandbox: sandboxCarrier,
		OrderEvents:     events,
	}, nil
}

func paymentGateway(cfg *config.Config) (payment.Gateway, *paymentsandbox.Gateway, error) {
	switch cfg.Payment.Provider {
	case "sandbox":
		if cfg.CookieSecure {
			return nil, nil, fmt.Errorf("PAYMENT_PROVIDER=sandbox is for development only")
		}
		g := paymentsandbox.New(cfg.Payment.SandboxSecret, cfg.PublicURL)
		return g, g, nil
	case "doku":
		d := cfg.Payment.DOKU
		g, err := doku.New(doku.Config{ClientID: d.ClientID, SecretKey: d.SecretKey, Production: d.Production,
			Methods: d.Methods, NotifyURL: strings.TrimRight(cfg.PublicURL, "/") + "/v1/webhooks/payments/doku"})
		if err != nil {
			return nil, nil, err
		}
		return g, nil, nil
	}
	return nil, nil, fmt.Errorf("unknown PAYMENT_PROVIDER %q", cfg.Payment.Provider)
}

func shippingCarrier(cfg *config.Config) (shipping.Carrier, *shippingsandbox.Carrier, error) {
	switch cfg.Shipping.Provider {
	case "sandbox":
		if cfg.CookieSecure {
			return nil, nil, fmt.Errorf("SHIPPING_PROVIDER=sandbox is for development only")
		}
		c := shippingsandbox.New(cfg.Shipping.SandboxSecret, cfg.PublicURL)
		return c, c, nil
	case "biteship":
		b := cfg.Shipping.Biteship
		if b.Collection != "pickup" && b.Collection != "drop_off" {
			return nil, nil, fmt.Errorf("BITESHIP_COLLECTION must be pickup or drop_off")
		}
		c, err := biteship.New(biteship.Config{APIKey: b.APIKey, WebhookSecret: b.WebhookSecret,
			WebhookHeader: b.WebhookHeader, DropOff: b.Collection == "drop_off"})
		if err != nil {
			return nil, nil, err
		}
		return c, nil, nil
	case "kiriminaja":
		k := cfg.Shipping.KiriminAja
		c, err := kiriminaja.New(kiriminaja.Config{APIKey: k.APIKey, Production: k.Production, Payment: k.Payment, PIN: k.PIN})
		if err != nil {
			return nil, nil, err
		}
		return c, nil, nil
	}
	return nil, nil, fmt.Errorf("unknown SHIPPING_PROVIDER %q", cfg.Shipping.Provider)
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
