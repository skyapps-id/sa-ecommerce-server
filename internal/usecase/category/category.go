package category

import (
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.CategoryUsecase = (*Usecase)(nil)

type Usecase struct {
	categories repository.CategoryRepository
	tm         usecase.TransactionManager
}

func NewUsecase(categories repository.CategoryRepository, tm usecase.TransactionManager) *Usecase {
	return &Usecase{categories: categories, tm: tm}
}
