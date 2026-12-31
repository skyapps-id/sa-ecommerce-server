package product

import (
	"sa-ecommerce/server/internal/ports/usecase"
)

type ProductHandler struct {
	uc       usecase.ProductUsecase
	reviews  usecase.ReviewUsecase
	branches usecase.BranchUsecase
}

func NewProductHandler(uc usecase.ProductUsecase, reviews usecase.ReviewUsecase, branches usecase.BranchUsecase) *ProductHandler {
	return &ProductHandler{uc: uc, reviews: reviews, branches: branches}
}
