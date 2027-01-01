package product

import (
	"sa-ecommerce/server/internal/ports/usecase"
)

type ProductHandler struct {
	uc       usecase.ProductUsecase
	reviews  usecase.ReviewUsecase
	branches usecase.BranchUsecase
	store    usecase.StoreUsecase
}

func NewProductHandler(uc usecase.ProductUsecase, reviews usecase.ReviewUsecase, branches usecase.BranchUsecase, store usecase.StoreUsecase) *ProductHandler {
	return &ProductHandler{uc: uc, reviews: reviews, branches: branches, store: store}
}
