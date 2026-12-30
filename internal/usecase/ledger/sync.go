package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/utils"
)

// syncBatch is how many queue rows one round takes.
const syncBatch = 200

// Sync writes the journals of waiting documents. Before bookkeeping starts it
// only empties the queue: the opening balance will cover those documents.
// Another instance at work leaves nothing to do here.
func (u *Usecase) Sync(ctx context.Context) (posted int, more bool, err error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return 0, false, internal(ctx, "failed to read ledger state", err)
	}
	if s.StartedAt == nil && s.StartDate != nil && !s.StartDate.After(clock.Today()) {
		if err := u.start(ctx); err != nil {
			return 0, false, internal(ctx, "failed to start bookkeeping", err)
		}
		return 1, true, nil
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, ok, err := u.repo.LockState(ctx, tx, true)
		if err != nil || !ok {
			return err
		}
		if err := u.ensureLinks(ctx, tx); err != nil {
			return err
		}
		if s.StartedAt == nil {
			return u.repo.ClearQueue(ctx, tx)
		}
		events, left, err := u.repo.Due(ctx, tx, clock.Now(), syncBatch)
		if err != nil || len(events) == 0 {
			return err
		}
		more = left
		b, err := u.book(ctx, tx, s)
		if err != nil {
			return err
		}
		for i := range events {
			ev := &events[i]
			// A savepoint each: one bad document does not hold up the rest.
			err := tx.Transaction(func(sp *gorm.DB) error {
				if err := b.post(ctx, sp, ev); err != nil {
					return err
				}
				return u.repo.Done(ctx, sp, ev.QueueIDs)
			})
			if err != nil {
				logger.ErrorCtx(ctx, "failed to write a journal", "source", ev.Source, "id", ev.SourceID, "error", err)
				if err := u.repo.Fail(ctx, tx, ev.QueueIDs, err.Error(), clock.Now()); err != nil {
					return err
				}
				continue
			}
			posted++
		}
		return nil
	})
	if err != nil {
		return 0, false, internal(ctx, "failed to write journals", err)
	}
	return posted, more, nil
}

// start writes the opening balance. Everything is read as of one moment: a
// document committed before it is in the balance and leaves the queue, one
// committed after it stays queued and gets its own journal.
func (u *Usecase) start(ctx context.Context) error {
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.repo.Freeze(ctx, tx); err != nil {
			return err
		}
		s, ok, err := u.repo.LockState(ctx, tx, true)
		if err != nil || !ok || s.StartedAt != nil || s.StartDate == nil {
			return err
		}
		// A server that was off on the chosen day starts on the day it is.
		today := clock.Today()
		if err := u.repo.SetStartDate(ctx, tx, &today); err != nil {
			return err
		}
		s.StartDate = &today
		if err := u.ensureLinks(ctx, tx); err != nil {
			return err
		}
		o, err := u.repo.Opening(ctx, tx)
		if err != nil {
			return err
		}
		ps, err := openingParts(o)
		if err != nil {
			return err
		}
		if len(ps) > 0 {
			b, err := u.book(ctx, tx, s)
			if err != nil {
				return err
			}
			j := &entity.Journal{ID: utils.NewID(), EntryDate: today, Source: entity.LedgerOpeningBalance}
			if j.Lines, err = b.lines(ps); err != nil {
				return err
			}
			if err := u.write(ctx, tx, j); err != nil {
				return err
			}
		}
		if err := u.repo.SetStarted(ctx, tx, clock.Now()); err != nil {
			return err
		}
		return u.repo.ClearQueue(ctx, tx)
	})
}

// book resolves accounts for one round of posting.
type book struct {
	u        *Usecase
	state    *entity.LedgerState
	keys     map[string]string
	cash     map[string]string
	category map[string]string
	// taxRate is above 0 while the store is PKP: prices include VAT.
	taxRate decimal.Decimal
}

func (u *Usecase) book(ctx context.Context, tx *gorm.DB, s *entity.LedgerState) (*book, error) {
	b := &book{u: u, state: s, keys: map[string]string{}, cash: map[string]string{}, category: map[string]string{}}
	accounts, err := u.repo.Accounts(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		if a.SystemKey != nil {
			b.keys[*a.SystemKey] = a.ID
		}
	}
	links, err := u.repo.Links(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if l.Kind == entity.LinkCashAccount {
			b.cash[l.RefID] = l.AccountID
		} else {
			b.category[l.RefID] = l.AccountID
		}
	}
	tax := entity.DefaultTaxSettings()
	if _, err := u.settings.Get(ctx, entity.SettingTax, &tax); err != nil {
		return nil, err
	}
	if tax.TaxEnabled {
		b.taxRate = tax.PurchaseTaxRate
	}
	return b, nil
}

func (b *book) lines(ps []entity.LedgerPart) ([]entity.JournalLine, error) {
	// Debits first, as journals are read.
	out := make([]entity.JournalLine, 0, len(ps))
	for _, debit := range []bool{true, false} {
		for _, p := range ps {
			if p.Amount.IsPositive() != debit {
				continue
			}
			id, what := b.keys[p.Key], p.Key
			switch {
			case p.CashAccountID != "":
				id, what = b.cash[p.CashAccountID], "cash account "+p.CashAccountID
			case p.CategoryID != "":
				id, what = b.category[p.CategoryID], "expense category "+p.CategoryID
			}
			if id == "" {
				// Added after this round's links were made: the next one has it.
				return nil, fmt.Errorf("no account for %s", what)
			}
			l := entity.JournalLine{AccountID: id}
			if debit {
				l.Debit = p.Amount
			} else {
				l.Credit = p.Amount.Neg()
			}
			out = append(out, l)
		}
	}
	return out, nil
}

func (b *book) post(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) error {
	f, err := b.u.repo.Facts(ctx, tx, ev)
	if err != nil {
		return fmt.Errorf("read document: %w", err)
	}
	if ev.Source == entity.LedgerOrderCompleted && b.taxRate.IsPositive() {
		f.Tax = taxInside(f.Goods.Sub(f.Discount), b.taxRate)
	}
	j := &entity.Journal{ID: utils.NewID(), EntryDate: f.Date, Source: ev.Source, SourceID: &ev.SourceID,
		SourceNumber: f.Number, IsVoid: ev.IsVoid, Description: f.Note, CreatedBy: f.UserID}
	if ev.IsVoid {
		j.EntryDate = ev.Date
		orig, err := b.u.repo.JournalOf(ctx, tx, ev.Source, ev.SourceID)
		switch {
		case err == nil:
			// Undo what was booked, wherever the document's category points now.
			j.ReversesID, j.Lines = &orig.ID, opposite(orig.Lines)
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}
	}
	if j.Lines == nil {
		ps, err := parts(ev.Source, f)
		if err != nil {
			return err
		}
		if j.Lines, err = b.lines(ps); err != nil {
			return err
		}
		if ev.IsVoid {
			j.Lines = opposite(j.Lines)
		}
	}
	if len(j.Lines) == 0 {
		return nil
	}
	// Documents older than the books, or that slipped past a closing, are
	// booked on the first open day.
	if j.EntryDate.Before(*b.state.StartDate) {
		j.EntryDate = *b.state.StartDate
	}
	if closed(b.state, j.EntryDate) {
		j.EntryDate = b.state.ClosedThrough.AddDate(0, 0, 1)
	}
	return b.u.write(ctx, tx, j)
}
