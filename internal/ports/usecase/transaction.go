package usecase

import (
	"context"

	"gorm.io/gorm"
)

// TransactionManager runs fn in one database transaction. The tx is passed
// explicitly to every repository write inside fn, never through the context.
type TransactionManager interface {
	WithTransaction(ctx context.Context, fn func(tx *gorm.DB) error) error
}
