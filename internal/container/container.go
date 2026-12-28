// Package container is the composition root: repositories -> usecases.
package container

import (
	"gorm.io/gorm"

	portsusecase "sa-ecommerce/server/internal/ports/usecase"
	repocategory "sa-ecommerce/server/internal/repository/category"
	"sa-ecommerce/server/internal/usecase"
	usecasecategory "sa-ecommerce/server/internal/usecase/category"
)

// Container exposes only usecase interfaces to the router.
type Container struct {
	CategoryUsecase portsusecase.CategoryUsecase
}

func New(db *gorm.DB) *Container {
	tm := usecase.NewTransactionManager(db)

	categoryRepo := repocategory.NewRepository(db)

	return &Container{
		CategoryUsecase: usecasecategory.NewUsecase(categoryRepo, tm),
	}
}
