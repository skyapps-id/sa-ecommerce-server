package product

import (
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.ProductUsecase = (*Usecase)(nil)

type Usecase struct {
	products   repository.ProductRepository
	categories repository.CategoryRepository
	stock      repository.StockRepository
	tm         usecase.TransactionManager
}

func NewUsecase(
	products repository.ProductRepository,
	categories repository.CategoryRepository,
	stock repository.StockRepository,
	tm usecase.TransactionManager,
) *Usecase {
	return &Usecase{products: products, categories: categories, stock: stock, tm: tm}
}
