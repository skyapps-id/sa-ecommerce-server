package repository

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// MaintenanceRepository empties the store (RFC 0025 §3). Everything but Tables
// and Preview runs in one transaction that starts with Lock.
type MaintenanceRepository interface {
	Tables(ctx context.Context) ([]string, error)
	Preview(ctx context.Context) (*entity.PurgePreview, error)

	// Lock keeps others from writing to tables; they may still read, and so may
	// a backup. locked is false when somebody holds on to one for too long.
	Lock(ctx context.Context, tx *gorm.DB, tables []string) (locked bool, err error)
	StockCells(ctx context.Context, tx *gorm.DB) ([]entity.StockCell, error)
	// CashBalances are the accounts with money in them, or below zero.
	CashBalances(ctx context.Context, tx *gorm.DB) (map[string]decimal.Decimal, error)
	Truncate(ctx context.Context, tx *gorm.DB, tables []string) error
	// StartOver sets what counts transactions back to nothing. Bookkeeping that
	// had started does so again on day.
	StartOver(ctx context.Context, tx *gorm.DB, resetNumbers bool, day time.Time) error
	// DropEmptyBatches deletes batches without stock.
	DropEmptyBatches(ctx context.Context, tx *gorm.DB) error
	// KeepBuiltIn deletes what people added to the tables that come filled,
	// every user but the Owners, and every session but one.
	KeepBuiltIn(ctx context.Context, tx *gorm.DB, sessionID string) error
}

// ImageLinkRepository finds and changes the image links the store has saved
// (RFC 0026). base is what comes before "/products/".
type ImageLinkRepository interface {
	ImageKeys(ctx context.Context, base string) ([]string, error)
	// Rebase has the links under from start with to.
	Rebase(ctx context.Context, from, to string) error
}
