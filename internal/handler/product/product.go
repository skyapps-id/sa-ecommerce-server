package product

import (
	"sa-ecommerce/server/internal/ports/usecase"
)

type ProductHandler struct {
	uc      usecase.ProductUsecase
	reviews usecase.ReviewUsecase
}

func NewProductHandler(uc usecase.ProductUsecase, reviews usecase.ReviewUsecase) *ProductHandler {
	return &ProductHandler{uc: uc, reviews: reviews}
}
