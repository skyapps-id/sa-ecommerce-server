package usecase

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// JournalPosting is the one door to the ledger (RFC 0017 §3), like SA-ERP's
// gl_posting.Service. A document that moves money, stock or debt calls it when
// it is posted or voided, or it gets no journal: nothing else notices it.
//
// tx is the document's own transaction, so both are saved or neither is. The
// journal itself is written moments later by the ledger's worker, from what the
// document says (ledger/rules.go): a sale never waits for the books.
//
// A new kind of document needs: a source in entity.LedgerSources, its facts and
// its line in documents (repository/ledger/queue.go), its rule (ledger/rules.go),
// and a call here.
type JournalPosting interface {
	// Post asks for the journal of a posted document. source is one of entity.Ledger….
	Post(ctx context.Context, tx *gorm.DB, source, id string) error
	// Reverse asks for the journal that undoes it.
	Reverse(ctx context.Context, tx *gorm.DB, source, id string) error
	// PostMovement is for the stock engine only: movements of one transaction
	// share a journal, and those whose document books their cost are passed over.
	PostMovement(ctx context.Context, tx *gorm.DB, m *entity.Movement) error
}
