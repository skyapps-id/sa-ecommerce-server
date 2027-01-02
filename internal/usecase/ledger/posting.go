package ledger

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Posting puts documents in line for their journal; Sync writes it.
type Posting struct{ repo repository.LedgerRepository }

var _ usecase.JournalPosting = (*Posting)(nil)

func NewPosting(repo repository.LedgerRepository) *Posting { return &Posting{repo: repo} }

func (p *Posting) Post(ctx context.Context, tx *gorm.DB, source, id string) error {
	return p.enqueue(ctx, tx, source, id, false, nil)
}

func (p *Posting) Reverse(ctx context.Context, tx *gorm.DB, source, id string) error {
	return p.enqueue(ctx, tx, source, id, true, nil)
}

func (p *Posting) PostMovement(ctx context.Context, tx *gorm.DB, m *entity.Movement) error {
	if m.TotalCost.IsZero() {
		return nil
	}
	switch m.ReferenceType {
	case entity.RefOrder:
		return p.enqueue(ctx, tx, entity.LedgerOrderStock, m.ReferenceID, false, &m.ID)
	case entity.RefStockAdjustment:
		return p.enqueue(ctx, tx, entity.LedgerStockAdjustment, m.ReferenceID, false, &m.ID)
	case entity.RefStockOpname:
		return p.enqueue(ctx, tx, entity.LedgerStockOpname, m.ReferenceID, false, &m.ID)
	}
	// Purchases, store and marketplace sales, their returns and transfers take the cost into their own journal.
	return nil
}

func (p *Posting) enqueue(ctx context.Context, tx *gorm.DB, source, id string, void bool, movementID *string) error {
	if err := p.repo.Enqueue(ctx, tx, source, id, void, movementID); err != nil {
		return internal(ctx, "failed to queue the journal of "+source, err)
	}
	return nil
}
