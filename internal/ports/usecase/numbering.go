package usecase

import (
	"context"

	"sa-ecommerce/server/internal/entity"
)

// NumberingUsecase is the document number settings (RFC 0010 §10).
type NumberingUsecase interface {
	List(ctx context.Context) ([]entity.NumberConfigView, error)
	Update(ctx context.Context, in entity.NumberConfig) (*entity.NumberConfigView, error)
}
