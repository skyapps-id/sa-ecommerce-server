// Package numbering issues document numbers (SA-POS RFC-003 Bagian 3): one
// counter per document type and period, taken inside the document's
// transaction as its last step, so numbers never skip or repeat.
package numbering

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
)

type Numbering struct {
	repo repository.NumberingRepository
}

func New(repo repository.NumberingRepository) *Numbering { return &Numbering{repo: repo} }

// Next issues the next number of docType on day (a business date).
func (n *Numbering) Next(ctx context.Context, tx *gorm.DB, docType entity.DocType, day time.Time) (string, error) {
	c, err := n.repo.Config(ctx, tx, docType)
	if err != nil {
		return "", err
	}
	seq, err := n.repo.Next(ctx, tx, docType, c.PeriodKey(day), c.StartNumber, c.IncrementBy)
	if err != nil {
		return "", err
	}
	return c.FormatNumber(seq, day), nil
}
