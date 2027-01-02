package ledger

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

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
// document committed before it is in the books and leaves the queue, one
// committed after it stays queued and gets its own journal.
//
// When the chosen day has passed, the documents since then get their journals
// as well, and the opening balance is what the books hold now less what those
// journals booked.
func (u *Usecase) start(ctx context.Context) error {
	return u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.repo.Freeze(ctx, tx); err != nil {
			return err
		}
		s, ok, err := u.repo.LockState(ctx, tx, true)
		if err != nil || !ok || s.StartedAt != nil || s.StartDate == nil {
			return err
		}
		if err := u.ensureLinks(ctx, tx); err != nil {
			return err
		}
		b, err := u.book(ctx, tx, s)
		if err != nil {
			return err
		}
		if err := u.repo.ClearQueue(ctx, tx); err != nil {
			return err
		}
		var past []*entity.Journal
		if s.StartDate.Before(clock.Today()) {
			if past, err = u.replay(ctx, tx, b, *s.StartDate); err != nil {
				return err
			}
		}
		o, err := u.repo.Opening(ctx, tx)
		if err != nil {
			return err
		}
		opening := &entity.Journal{ID: utils.NewID(), EntryDate: *s.StartDate, Source: entity.LedgerOpeningBalance}
		if opening.Lines, err = b.opening(o, past); err != nil {
			return err
		}
		if len(opening.Lines) > 0 {
			past = append([]*entity.Journal{opening}, past...)
		}
		for _, j := range past {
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

// replay builds the journals of every document since day, by date.
func (u *Usecase) replay(ctx context.Context, tx *gorm.DB, b *book, day time.Time) ([]*entity.Journal, error) {
	if err := u.repo.Requeue(ctx, tx, day); err != nil {
		return nil, err
	}
	events, _, err := u.repo.Due(ctx, tx, clock.Now(), math.MaxInt32)
	if err != nil {
		return nil, err
	}
	b.built = map[string]*entity.Journal{}
	out := make([]*entity.Journal, 0, len(events))
	for i := range events {
		j, err := b.journal(ctx, tx, &events[i])
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", events[i].Source, events[i].SourceID, err)
		}
		if j == nil {
			continue
		}
		if !j.IsVoid {
			b.built[j.Source+*j.SourceID] = j
		}
		out = append(out, j)
	}
	slices.SortStableFunc(out, func(x, y *entity.Journal) int { return x.EntryDate.Compare(y.EntryDate) })
	return out, nil
}

// opening are the lines that, together with the journals since, bring every
// controlled account to what its own book says.
func (b *book) opening(o *entity.LedgerOpening, since []*entity.Journal) ([]entity.JournalLine, error) {
	for _, c := range o.Cash {
		if b.cash[c.CashAccountID] == "" {
			return nil, fmt.Errorf("no account for cash account %s", c.CashAccountID)
		}
	}
	moved := map[string]decimal.Decimal{}
	for _, j := range since {
		for _, l := range j.Lines {
			moved[l.AccountID] = moved[l.AccountID].Add(l.Debit).Sub(l.Credit)
		}
	}
	// An account emptied since then is not in the books' state, but had a balance.
	held := map[string]bool{}
	for i, c := range o.Cash {
		held[c.CashAccountID] = true
		o.Cash[i].Amount = c.Amount.Sub(moved[b.cash[c.CashAccountID]])
	}
	for _, id := range slices.Sorted(maps.Keys(b.cash)) {
		if m := moved[b.cash[id]]; !held[id] && !m.IsZero() {
			o.Cash = append(o.Cash, entity.LedgerPart{CashAccountID: id, Amount: m.Neg()})
		}
	}
	o.Clearing = o.Clearing.Sub(moved[b.keys[entity.LedgerKeyClearing]])
	o.Inventory = o.Inventory.Sub(moved[b.keys[entity.LedgerKeyInventory]])
	o.GoodsInProgress = o.GoodsInProgress.Sub(moved[b.keys[entity.LedgerKeyGoodsInProgress]])
	o.Receivable = o.Receivable.Sub(moved[b.keys[entity.LedgerKeyReceivable]])
	o.Marketplace = o.Marketplace.Sub(moved[b.keys[entity.LedgerKeyMarketplace]])
	// Credit balances.
	o.Payable = o.Payable.Add(moved[b.keys[entity.LedgerKeyPayable]])
	o.CourierPayable = o.CourierPayable.Add(moved[b.keys[entity.LedgerKeyCourierPayable]])
	o.Deposits = o.Deposits.Add(moved[b.keys[entity.LedgerKeyDeposits]])
	ps, err := openingParts(o)
	if err != nil {
		return nil, err
	}
	return b.lines(ps)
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
	// built are journals not written yet, by source and document.
	built map[string]*entity.Journal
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
			case p.AccountID != "":
				id = p.AccountID
			case p.CashAccountID != "":
				id, what = b.cash[p.CashAccountID], "cash account "+p.CashAccountID
			case p.CategoryID != "":
				id, what = b.category[p.CategoryID], "expense category "+p.CategoryID
			}
			if id == "" {
				// Added after this round's links were made: the next one has it.
				return nil, fmt.Errorf("no account for %s", what)
			}
			l := entity.JournalLine{AccountID: id, BranchID: p.BranchID, Memo: p.Memo}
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
	// Asked for twice, booked once.
	if yes, err := b.u.repo.Booked(ctx, tx, ev); err != nil || yes {
		return err
	}
	j, err := b.journal(ctx, tx, ev)
	if err != nil || j == nil {
		return err
	}
	return b.u.write(ctx, tx, j)
}

// original is the journal a void undoes, nil without one.
func (b *book) original(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (*entity.Journal, error) {
	if j := b.built[ev.Source+ev.SourceID]; j != nil {
		return j, nil
	}
	j, err := b.u.repo.JournalOf(ctx, tx, ev.Source, ev.SourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return j, err
}

// journal builds a document's journal, nil when it has nothing to book.
func (b *book) journal(ctx context.Context, tx *gorm.DB, ev *entity.LedgerEvent) (*entity.Journal, error) {
	f, err := b.u.repo.Facts(ctx, tx, ev)
	if err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	if b.taxRate.IsPositive() {
		switch ev.Source {
		case entity.LedgerOrderDelivered:
			f.Tax = taxInside(f.Goods.Sub(f.Discount), b.taxRate)
		case entity.LedgerOrderRefund:
			f.Tax = taxInside(f.Returned, b.taxRate)
		case entity.LedgerStoreSale, entity.LedgerStoreReturn, entity.LedgerMarketplaceSale:
			f.Tax = taxInside(f.Amount, b.taxRate)
		case entity.LedgerMarketplaceSettlement:
			f.Tax = taxInside(f.Returned.Add(f.Voucher), b.taxRate)
		}
	}
	j := &entity.Journal{ID: utils.NewID(), EntryDate: f.Date, Source: ev.Source, SourceID: &ev.SourceID,
		SourceNumber: f.Number, IsVoid: ev.IsVoid, Description: f.Note, CreatedBy: f.UserID}
	if ev.IsVoid {
		j.EntryDate = ev.Date
		orig, err := b.original(ctx, tx, ev)
		if err != nil {
			return nil, err
		}
		if orig != nil {
			// Undo what was booked, wherever the document's category points now.
			j.ReversesID, j.Lines = &orig.ID, opposite(orig.Lines)
		}
	}
	if j.Lines == nil {
		ps, err := parts(ev.Source, f)
		if err != nil {
			return nil, err
		}
		if j.Lines, err = b.lines(ps); err != nil {
			return nil, err
		}
		if ev.IsVoid {
			j.Lines = opposite(j.Lines)
		}
	}
	if len(j.Lines) == 0 {
		return nil, nil
	}
	// Documents older than the books, or that slipped past a closing, are
	// booked on the first open day.
	if j.EntryDate.Before(*b.state.StartDate) {
		j.EntryDate = *b.state.StartDate
	}
	if closed(b.state, j.EntryDate) {
		j.EntryDate = b.state.ClosedThrough.AddDate(0, 0, 1)
	}
	return j, nil
}
