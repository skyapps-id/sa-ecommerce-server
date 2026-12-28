// Package container is the composition root: repositories -> usecases.
package container

import (
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repocategory "sa-ecommerce/server/internal/repository/category"
	repoproduct "sa-ecommerce/server/internal/repository/product"
	repostock "sa-ecommerce/server/internal/repository/stock"
	"sa-ecommerce/server/internal/storage/local"
	"sa-ecommerce/server/internal/usecase"
	usecasecategory "sa-ecommerce/server/internal/usecase/category"
	usecasemedia "sa-ecommerce/server/internal/usecase/media"
	usecaseproduct "sa-ecommerce/server/internal/usecase/product"
)

// Container exposes only usecase interfaces to the router.
type Container struct {
	CategoryUsecase portsusecase.CategoryUsecase
	ProductUsecase  portsusecase.ProductUsecase
	MediaUsecase    portsusecase.MediaUsecase
}

func New(cfg *config.Config, db *gorm.DB) *Container {
	tm := usecase.NewTransactionManager(db)

	categoryRepo := repocategory.NewRepository(db)
	productRepo := repoproduct.NewRepository(db)
	stockRepo := repostock.NewRepository()

	return &Container{
		CategoryUsecase: usecasecategory.NewUsecase(categoryRepo, tm),
		ProductUsecase:  usecaseproduct.NewUsecase(productRepo, categoryRepo, stockRepo, tm),
		MediaUsecase:    usecasemedia.NewUsecase(local.New(cfg.Upload.Dir, cfg.Upload.PublicURL)),
	}
}
