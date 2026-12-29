package usecase

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// NumberingUsecase is the document number settings (RFC 0010 §10).
type NumberingUsecase interface {
	List(ctx context.Context) ([]entity.NumberConfigView, error)
	Update(ctx context.Context, in entity.NumberConfig) (*entity.NumberConfigView, error)
}

// OrderNumberUsecase is the order number setting (RFC 0010 §10).
type OrderNumberUsecase interface {
	OrderFormat(ctx context.Context) (*entity.OrderNumberFormat, error)
	SaveOrderFormat(ctx context.Context, in entity.OrderNumberFormat) (*entity.OrderNumberFormat, error)
}

// DocNumbers issues the next number of a document inside its transaction, as
// the last step: the counter stays locked until the transaction ends.
type DocNumbers interface {
	Next(ctx context.Context, tx *gorm.DB, docType entity.DocType, day time.Time) (string, error)
}

// OrderNumbers numbers a new order placed on day (WIB). The number is random
// and may be taken, so the caller tries again when it is.
type OrderNumbers interface {
	NextOrder(ctx context.Context, day time.Time) (string, error)
}
