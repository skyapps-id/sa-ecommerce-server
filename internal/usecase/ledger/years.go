package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/utils"
)

func yearEnd(year int) time.Time { return time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC) }

func (u *Usecase) Years(ctx context.Context) ([]entity.LedgerYear, error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to read ledger state", err)
	}
	out, err := u.years(ctx, nil, s)
	if err != nil {
		return nil, internal(ctx, "failed to list years", err)
	}
	return out, nil
}

// years marks the one year that may close next.
func (u *Usecase) years(ctx context.Context, tx *gorm.DB, s *entity.LedgerState) ([]entity.LedgerYear, error) {
	if s.StartedAt == nil {
		return []entity.LedgerYear{}, nil
	}
	out, err := u.repo.Years(ctx, tx, s.StartDate.Year(), clock.Today().Year())
	if err != nil {
		return nil, err
	}
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].ClosedAt == nil {
			out[i].Ready = closed(s, yearEnd(out[i].Year))
			break
		}
	}
	return out, nil
}

// CloseYear books the closing journal on 31 December: every income and expense
// account goes to 0, the difference to retained earnings.
func (u *Usecase) CloseYear(ctx context.Context, actor string, year int) ([]entity.LedgerYear, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, _, err := u.repo.LockState(ctx, tx, false)
		if err != nil {
			return err
		}
		if s.StartedAt == nil {
			return notStarted()
		}
		years, err := u.years(ctx, tx, s)
		if err != nil {
			return err
		}
		next := 0
		for _, y := range years { // newest first
			if y.ClosedAt == nil {
				next = y.Year
			}
		}
		if year != next {
			return invalid("year", fmt.Sprintf("years close in order; next is %d", next))
		}
		if !closed(s, yearEnd(year)) {
			return apperror.New(apperror.LedgerYearBlocked, "close every month of the year first")
		}
		// The lock keeps every other journal out, so this reads the final sums.
		sums, err := u.repo.Sums(ctx, entity.Period{From: yearStart(yearEnd(year)), To: yearEnd(year)})
		if err != nil {
			return err
		}
		now := clock.Now()
		y := entity.LedgerYear{Year: year, ClosedAt: &now}
		var lines []entity.JournalLine
		add := func(id string, amount decimal.Decimal) { // above 0 is a debit
			switch {
			case amount.IsPositive():
				lines = append(lines, entity.JournalLine{AccountID: id, Debit: amount})
			case amount.IsNegative():
				lines = append(lines, entity.JournalLine{AccountID: id, Credit: amount.Neg()})
			}
		}
		for _, a := range sums {
			if a.Type.ProfitLoss() {
				net := a.Credit.Sub(a.Debit)
				y.Profit = y.Profit.Add(net)
				add(a.AccountID, net)
			}
		}
		if len(lines) > 0 {
			b, err := u.book(ctx, tx, s)
			if err != nil {
				return err
			}
			add(b.keys[entity.LedgerKeyRetained], y.Profit.Neg())
			j := &entity.Journal{ID: utils.NewID(), EntryDate: yearEnd(year), Source: entity.LedgerYearClosing,
				SourceNumber: fmt.Sprint(year), CreatedBy: actorPtr(actor), Lines: lines}
			if err := u.write(ctx, tx, j); err != nil {
				return err
			}
			y.JournalID = &j.ID
		}
		return u.repo.AddYear(ctx, tx, y, actorPtr(actor))
	})
	if err != nil {
		return nil, wrap(ctx, "failed to close the year", err)
	}
	return u.Years(ctx)
}

func (u *Usecase) ReopenYear(ctx context.Context, actor string, year int) ([]entity.LedgerYear, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, _, err := u.repo.LockState(ctx, tx, false)
		if err != nil {
			return err
		}
		years, err := u.years(ctx, tx, s)
		if err != nil {
			return err
		}
		var last *entity.LedgerYear
		for i := range years {
			if years[i].ClosedAt != nil {
				last = &years[i]
				break
			}
		}
		if last == nil || last.Year != year {
			return invalid("year", "only the last closed year can be reopened")
		}
		if last.JournalID != nil {
			j, err := u.journal(ctx, tx, *last.JournalID)
			if err != nil {
				return err
			}
			back := &entity.Journal{ID: utils.NewID(), EntryDate: j.EntryDate, Source: entity.LedgerYearClosing, IsVoid: true,
				SourceNumber: j.SourceNumber, ReversesID: &j.ID, CreatedBy: actorPtr(actor), Lines: opposite(j.Lines)}
			if err := u.write(ctx, tx, back); err != nil {
				return err
			}
		}
		return u.repo.DeleteYear(ctx, tx, year)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to reopen the year", err)
	}
	return u.Years(ctx)
}
