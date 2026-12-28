// Package container is the composition root: repositories -> usecases.
package container

import (
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repoaddress "sa-ecommerce/server/internal/repository/address"
	repoadmin "sa-ecommerce/server/internal/repository/admin"
	repobanner "sa-ecommerce/server/internal/repository/banner"
	repocart "sa-ecommerce/server/internal/repository/cart"
	repocategory "sa-ecommerce/server/internal/repository/category"
	repocustomer "sa-ecommerce/server/internal/repository/customer"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	reporegion "sa-ecommerce/server/internal/repository/region"
	reposession "sa-ecommerce/server/internal/repository/session"
	repostock "sa-ecommerce/server/internal/repository/stock"
	"sa-ecommerce/server/internal/storage/local"
	"sa-ecommerce/server/internal/usecase"
	usecaseaccount "sa-ecommerce/server/internal/usecase/account"
	usecaseauth "sa-ecommerce/server/internal/usecase/auth"
	usecasebanner "sa-ecommerce/server/internal/usecase/banner"
	usecasecart "sa-ecommerce/server/internal/usecase/cart"
	usecasecategory "sa-ecommerce/server/internal/usecase/category"
	usecasemedia "sa-ecommerce/server/internal/usecase/media"
	usecaseproduct "sa-ecommerce/server/internal/usecase/product"
	usecaseregion "sa-ecommerce/server/internal/usecase/region"
)

// Container exposes only usecase interfaces to the router.
type Container struct {
	CategoryUsecase portsusecase.CategoryUsecase
	ProductUsecase  portsusecase.ProductUsecase
	MediaUsecase    portsusecase.MediaUsecase
	AuthUsecase     portsusecase.AuthUsecase
	AccountUsecase  portsusecase.AccountUsecase
	RegionUsecase   portsusecase.RegionUsecase
	CartUsecase     portsusecase.CartUsecase
	BannerUsecase   portsusecase.BannerUsecase
}

func New(cfg *config.Config, db *gorm.DB) *Container {
	tm := usecase.NewTransactionManager(db)

	categoryRepo := repocategory.NewRepository(db)
	productRepo := repoproduct.NewRepository(db)
	stockRepo := repostock.NewRepository()
	customerRepo := repocustomer.NewRepository(db)
	sessionRepo := reposession.NewRepository(db)
	regionRepo := reporegion.NewRepository(db)
	ttl := usecaseauth.TTL{Admin: cfg.Session.AdminTTL, Customer: cfg.Session.CustomerTTL}

	return &Container{
		CategoryUsecase: usecasecategory.NewUsecase(categoryRepo, tm),
		ProductUsecase:  usecaseproduct.NewUsecase(productRepo, categoryRepo, stockRepo, tm),
		MediaUsecase:    usecasemedia.NewUsecase(local.New(cfg.Upload.Dir, cfg.Upload.PublicURL)),
		AuthUsecase: usecaseauth.NewUsecase(repoadmin.NewRepository(db), customerRepo, sessionRepo, tm,
			ttl, usecaseauth.DefaultLimits()),
		AccountUsecase: usecaseaccount.NewUsecase(customerRepo, repoaddress.NewRepository(db), regionRepo,
			sessionRepo, tm),
		RegionUsecase: usecaseregion.NewUsecase(regionRepo),
		CartUsecase:   usecasecart.NewUsecase(repocart.NewRepository(db), tm),
		BannerUsecase: usecasebanner.NewUsecase(repobanner.NewRepository(db), tm),
	}
}
