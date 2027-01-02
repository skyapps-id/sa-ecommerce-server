// Package ledger is RFC 0017: chart of accounts, journals, general ledger and
// financial statements. Journals of documents are written by Sync, a worker,
// from the queue the document tables' triggers fill.
package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.LedgerUsecase = (*Usecase)(nil)

const (
	maxFailures = 20
	dateLayout  = "2006-01-02"
)

type Usecase struct {
	repo     repository.LedgerRepository
	settings repository.SettingsRepository
	numbers  *numbering.Numbering
	tm       usecase.TransactionManager
}

func NewUsecase(repo repository.LedgerRepository, settings repository.SettingsRepository, numbers *numbering.Numbering,
	tm usecase.TransactionManager) *Usecase {
	return &Usecase{repo: repo, settings: settings, numbers: numbers, tm: tm}
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

// wrap keeps business errors and hides the rest behind msg.
func wrap(ctx context.Context, msg string, err error) error {
	var ae *apperror.AppError
	if err == nil || errors.As(err, &ae) {
		return err
	}
	return internal(ctx, msg, err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func validID(id string) bool { return uuid.Validate(id) == nil }

func text(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func closed(s *entity.LedgerState, day time.Time) bool {
	return s.ClosedThrough != nil && !day.After(*s.ClosedThrough)
}

func periodClosed(s *entity.LedgerState) error {
	return apperror.New(apperror.LedgerPeriodClosed, "the date is in a closed accounting period").
		WithDetails(map[string]string{"closed_through": s.ClosedThrough.Format(dateLayout)})
}

// CheckOpen refuses a document dated in a closed month; the cash and stock
// engines ask before they post.
func (u *Usecase) CheckOpen(ctx context.Context, tx *gorm.DB, day time.Time) error {
	s, err := u.repo.State(ctx, tx)
	if err != nil {
		return internal(ctx, "failed to read the accounting period", err)
	}
	if closed(s, day) {
		return periodClosed(s)
	}
	return nil
}

// --- State -------------------------------------------------------------------------

func (u *Usecase) State(ctx context.Context) (*entity.LedgerState, error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to read ledger state", err)
	}
	if s.Failures, err = u.repo.Failures(ctx, maxFailures); err != nil {
		return nil, internal(ctx, "failed to read ledger state", err)
	}
	if s.Missing, err = u.repo.Missing(ctx, maxFailures); err != nil {
		return nil, internal(ctx, "failed to look for documents without a journal", err)
	}
	return s, nil
}

func (u *Usecase) SetStart(ctx context.Context, day *time.Time) (*entity.LedgerState, error) {
	if day != nil && day.Before(clock.Today().AddDate(0, 0, -entity.MaxBackfillDays)) {
		return nil, invalid("start_date", fmt.Sprintf("at most %d days back", entity.MaxBackfillDays))
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, _, err := u.repo.LockState(ctx, tx, false)
		if err != nil {
			return err
		}
		if s.StartedAt != nil {
			return apperror.New(apperror.LedgerStarted, "bookkeeping has already started")
		}
		return u.repo.SetStartDate(ctx, tx, day)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save the start date", err)
	}
	// Today or earlier: at once rather than at the worker's next round.
	if _, _, err := u.Sync(ctx); err != nil {
		return nil, err // the date is saved: the worker tries again
	}
	return u.State(ctx)
}

func monthStart(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
}
func monthEnd(d time.Time) time.Time { return monthStart(d).AddDate(0, 1, -1) }

// nextMonth is the month that closes next.
func nextMonth(s *entity.LedgerState) *time.Time {
	if s.StartedAt == nil || s.StartDate == nil {
		return nil
	}
	m := monthStart(*s.StartDate)
	if s.ClosedThrough != nil {
		m = s.ClosedThrough.AddDate(0, 0, 1)
	}
	return &m
}

func (u *Usecase) CheckClose(ctx context.Context) (*entity.CloseCheck, error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to read ledger state", err)
	}
	return u.checkClose(ctx, s)
}

func (u *Usecase) checkClose(ctx context.Context, s *entity.LedgerState) (*entity.CloseCheck, error) {
	c := &entity.CloseCheck{Month: nextMonth(s), Banks: []string{}}
	if c.Month == nil {
		return c, nil
	}
	end := monthEnd(*c.Month)
	c.Ended = clock.Today().After(end)
	from := *c.Month
	if s.StartDate.After(from) {
		from = *s.StartDate
	}
	var err error
	if c.Waiting, err = u.repo.Waiting(ctx, nil); err != nil {
		return nil, internal(ctx, "failed to check waiting documents", err)
	}
	missing, err := u.repo.Missing(ctx, 1)
	if err != nil {
		return nil, internal(ctx, "failed to look for documents without a journal", err)
	}
	c.Waiting = c.Waiting || len(missing) > 0
	if c.Banks, err = u.repo.UnreconciledBanks(ctx, entity.Period{From: from, To: end}); err != nil {
		return nil, internal(ctx, "failed to check bank reconciliations", err)
	}
	if c.ClearingCount, c.ClearingAmount, err = u.repo.ClearingUpTo(ctx, end); err != nil {
		return nil, internal(ctx, "failed to check waiting payments", err)
	}
	return c, nil
}

func (u *Usecase) Close(ctx context.Context, day time.Time) (*entity.LedgerState, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, _, err := u.repo.LockState(ctx, tx, false)
		if err != nil {
			return err
		}
		if s.StartedAt == nil {
			return notStarted()
		}
		c, err := u.checkClose(ctx, s)
		if err != nil {
			return err
		}
		if !monthStart(day).Equal(*c.Month) {
			return invalid("month", "months close in order; next is "+c.Month.Format("2006-01"))
		}
		if !c.Ended {
			return invalid("month", "not over yet")
		}
		if !c.Ready() {
			return apperror.New(apperror.LedgerCloseBlocked, "the month cannot be closed yet").
				WithDetails(map[string]string{"banks": strings.Join(c.Banks, ", ")})
		}
		end := monthEnd(*c.Month)
		return u.repo.SetClosedThrough(ctx, tx, &end)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to close the month", err)
	}
	return u.State(ctx)
}

func (u *Usecase) Reopen(ctx context.Context) (*entity.LedgerState, error) {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, _, err := u.repo.LockState(ctx, tx, false)
		if err != nil {
			return err
		}
		if s.ClosedThrough == nil {
			return invalid("month", "no month is closed")
		}
		before := monthStart(*s.ClosedThrough).AddDate(0, 0, -1)
		year := s.YearOf(*s.ClosedThrough)
		years, err := u.repo.Years(ctx, tx, year, year)
		if err != nil {
			return err
		}
		if years[0].ClosedAt != nil {
			return apperror.New(apperror.LedgerYearClosed, "reopen the year first").
				WithDetails(map[string]string{"year": s.YearName(year)})
		}
		if before.Before(monthStart(*s.StartDate)) {
			return u.repo.SetClosedThrough(ctx, tx, nil)
		}
		return u.repo.SetClosedThrough(ctx, tx, &before)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to reopen the month", err)
	}
	return u.State(ctx)
}

func notStarted() error {
	return apperror.New(apperror.LedgerNotStarted, "bookkeeping has not started yet")
}

// --- Chart of accounts ----------------------------------------------------------------

func (u *Usecase) Accounts(ctx context.Context) ([]entity.LedgerAccount, error) {
	if err := u.link(ctx); err != nil {
		return nil, err
	}
	out, err := u.repo.Accounts(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to list accounts", err)
	}
	return out, nil
}

func (u *Usecase) account(ctx context.Context, tx *gorm.DB, id string) (*entity.LedgerAccount, error) {
	missing := apperror.New(apperror.LedgerAccountNotFound, "account not found").
		WithDetails(map[string]string{"account_id": id})
	if !validID(id) {
		return nil, missing
	}
	a, err := u.repo.Account(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, missing
	}
	if err != nil {
		return nil, internal(ctx, "failed to read account", err)
	}
	return a, nil
}

var codePattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,19}$`)

func (u *Usecase) SaveAccount(ctx context.Context, id string, in entity.LedgerAccountInput) (*entity.LedgerAccount, error) {
	a := &entity.LedgerAccount{ID: utils.NewID(), Code: strings.TrimSpace(in.Code), Type: in.Type, IsActive: in.IsActive}
	var err error
	if a.Name, err = text("name", in.Name, 100); err != nil {
		return nil, err
	}
	if a.NameEn, err = text("name_en", in.NameEn, 100); err != nil {
		return nil, err
	}
	switch {
	case !codePattern.MatchString(a.Code):
		return nil, invalid("code", "letters, digits, - and . only, at most 20")
	case a.Name == "":
		return nil, invalid("name", "required")
	case !a.Type.Valid():
		return nil, invalid("type", "unknown type")
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, _, err := u.repo.LockState(ctx, tx, false); err != nil {
			return err
		}
		if id != "" {
			cur, err := u.account(ctx, tx, id)
			if err != nil {
				return err
			}
			a.ID = cur.ID
			fixed := cur.SystemKey != nil || cur.CashLinked
			if a.Type != cur.Type && (fixed || cur.HasEntries) {
				return apperror.New(apperror.LedgerAccountInUse, "the type of an account in use cannot change")
			}
			if !a.IsActive && fixed {
				return apperror.New(apperror.LedgerAccountInUse, "automatic journals need this account")
			}
			if a.Type == cur.Type {
				return u.repo.SaveAccount(ctx, tx, a, false)
			}
		}
		if a.Type == entity.LedgerCashBank {
			// A cash account belongs to the cash book, which then links it here.
			return invalid("type", "add it under Cash & Bank instead")
		}
		return u.repo.SaveAccount(ctx, tx, a, id == "")
	})
	if isUnique(err) {
		return nil, apperror.New(apperror.LedgerCodeTaken, "another account has this code")
	}
	if err != nil {
		return nil, wrap(ctx, "failed to save account", err)
	}
	return u.account(ctx, nil, a.ID)
}

func (u *Usecase) DeleteAccount(ctx context.Context, id string) error {
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, _, err := u.repo.LockState(ctx, tx, false); err != nil {
			return err
		}
		a, err := u.account(ctx, tx, id)
		if err != nil {
			return err
		}
		inUse := apperror.New(apperror.LedgerAccountInUse, "the account is in use; switch it off instead")
		if a.SystemKey != nil || a.CashLinked || a.HasEntries {
			return inUse
		}
		links, err := u.repo.Links(ctx, tx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(links, func(l entity.LedgerLink) bool { return l.AccountID == id }) {
			return inUse
		}
		return u.repo.DeleteAccount(ctx, tx, id)
	})
	return wrap(ctx, "failed to delete account", err)
}

func (u *Usecase) Links(ctx context.Context) ([]entity.LedgerLink, error) {
	if err := u.link(ctx); err != nil {
		return nil, err
	}
	out, err := u.repo.Links(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to list linked accounts", err)
	}
	return out, nil
}

// SaveLink moves an expense category to another account, for entries from now on.
func (u *Usecase) SaveLink(ctx context.Context, l entity.LedgerLink) ([]entity.LedgerLink, error) {
	if l.Kind != entity.LinkExpenseCategory {
		return nil, invalid("kind", "only expense categories can move")
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, _, err := u.repo.LockState(ctx, tx, false); err != nil {
			return err
		}
		a, err := u.account(ctx, tx, l.AccountID)
		if err != nil {
			return err
		}
		if err := postable(a); err != nil {
			return err
		}
		links, err := u.repo.Links(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(links, func(x entity.LedgerLink) bool { return x.Kind == l.Kind && x.RefID == l.RefID }) {
			return apperror.New(apperror.ExpenseCategoryNotFound, "expense category not found")
		}
		return u.repo.SaveLink(ctx, tx, l)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to link account", err)
	}
	return u.Links(ctx)
}

// postable refuses accounts people may not book to by hand.
func postable(a *entity.LedgerAccount) error {
	details := map[string]string{"account": a.Code + " " + a.Name}
	if a.Controlled() {
		return apperror.New(apperror.LedgerAccountControlled, "only documents post to this account").WithDetails(details)
	}
	if !a.IsActive {
		return apperror.New(apperror.ValidationFailed, "the account is switched off").WithDetails(details)
	}
	return nil
}

// link gives new cash accounts and expense categories their account.
func (u *Usecase) link(ctx context.Context) error {
	missing, err := u.repo.Unlinked(ctx, nil)
	if err == nil && len(missing) > 0 {
		err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
			if _, _, err := u.repo.LockState(ctx, tx, false); err != nil {
				return err
			}
			return u.ensureLinks(ctx, tx)
		})
	}
	return wrap(ctx, "failed to link accounts", err)
}

// categoryEn names the built-in expense categories in English.
var categoryEn = map[string]string{
	"marketplace_fee": "Marketplace Fees", "marketplace_affiliate": "Marketplace Affiliate Commission", "marketplace_shipping": "Marketplace Shipping Paid by Store",
	"gateway_fee": "Payment Gateway Fees (MDR)", "courier": "Courier Shipping", "ads": "Advertising & Promotion",
	"salary": "Salaries & Wages", "rent": "Rent", "utilities": "Electricity, Water & Internet",
	"packaging": "Packaging", "transport": "Transport", "bank_fee": "Bank & Admin Fees", "tax": "Taxes & Levies",
	"other": "Other Expenses",
}

func (u *Usecase) ensureLinks(ctx context.Context, tx *gorm.DB) error {
	missing, err := u.repo.Unlinked(ctx, tx)
	if err != nil || len(missing) == 0 {
		return err
	}
	accounts, err := u.repo.Accounts(ctx, tx)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for _, a := range accounts {
		used[a.Code] = true
	}
	for _, l := range missing {
		format, kind := "1-11%02d", entity.LedgerCashBank
		if l.Kind == entity.LinkExpenseCategory {
			format, kind = "6-2%03d", entity.LedgerExpense
		}
		n := 1
		for used[fmt.Sprintf(format, n)] {
			n++
		}
		a := &entity.LedgerAccount{ID: utils.NewID(), Code: fmt.Sprintf(format, n), Name: l.RefName,
			NameEn: categoryEn[l.SystemKey], Type: kind, IsActive: true}
		used[a.Code] = true
		if err := u.repo.SaveAccount(ctx, tx, a, true); err != nil {
			return err
		}
		l.AccountID = a.ID
		if err := u.repo.SaveLink(ctx, tx, l); err != nil {
			return err
		}
	}
	return nil
}

// --- Manual journals ---------------------------------------------------------------------

func (u *Usecase) Journals(ctx context.Context, f entity.JournalFilter) (*entity.JournalList, error) {
	for _, s := range f.Sources {
		if !slices.Contains(entity.LedgerSources, s) {
			return nil, invalid("source", "unknown source")
		}
	}
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.repo.Journals(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list journals", err)
	}
	return out, nil
}

func (u *Usecase) journal(ctx context.Context, tx *gorm.DB, id string) (*entity.Journal, error) {
	missing := apperror.New(apperror.DocumentNotFound, "journal not found")
	if !validID(id) {
		return nil, missing
	}
	j, err := u.repo.Journal(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, missing
	}
	if err != nil {
		return nil, internal(ctx, "failed to read journal", err)
	}
	return j, nil
}

func (u *Usecase) Journal(ctx context.Context, id string) (*entity.Journal, error) {
	return u.journal(ctx, nil, id)
}

func actorPtr(actor string) *string {
	if actor == "" {
		return nil
	}
	return &actor
}

func (u *Usecase) CreateJournal(ctx context.Context, actor string, in entity.JournalInput) (*entity.Journal, error) {
	key := strings.TrimSpace(in.ClientID)
	if key == "" || len(key) > 64 {
		return nil, invalid("client_id", "required, at most 64 characters")
	}
	if prev, err := u.repo.JournalByClientID(ctx, key); err == nil {
		return prev, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read journal", err)
	}
	j := &entity.Journal{ID: utils.NewID(), ClientID: &key, EntryDate: clock.Today(), Source: entity.LedgerManual,
		CreatedBy: actorPtr(actor)}
	if in.EntryDate != nil {
		j.EntryDate = *in.EntryDate
	}
	if j.EntryDate.After(clock.Today()) {
		return nil, invalid("entry_date", "cannot be in the future")
	}
	var err error
	if j.Description, err = text("description", in.Description, 300); err != nil {
		return nil, err
	}
	if j.Description == "" {
		return nil, invalid("description", "required")
	}
	if len(in.Lines) < 2 || len(in.Lines) > entity.MaxJournalLines {
		return nil, invalid("lines", fmt.Sprintf("2 to %d lines", entity.MaxJournalLines))
	}
	debit, credit := decimal.Zero, decimal.Zero
	for i, l := range in.Lines {
		field := fmt.Sprintf("lines[%d]", i)
		if l.Memo, err = text(field+".memo", l.Memo, 200); err != nil {
			return nil, err
		}
		if l.Debit.IsNegative() || l.Credit.IsNegative() || l.Debit.IsPositive() == l.Credit.IsPositive() {
			return nil, invalid(field+".amount", "either a debit or a credit above 0")
		}
		if !l.Debit.Equal(l.Debit.Truncate(2)) || !l.Credit.Equal(l.Credit.Truncate(2)) {
			return nil, invalid(field+".amount", "at most 2 decimals")
		}
		if l.BranchID != nil && !validID(*l.BranchID) {
			return nil, invalid(field+".branch_id", "unknown branch")
		}
		debit, credit = debit.Add(l.Debit), credit.Add(l.Credit)
		j.Lines = append(j.Lines, l)
	}
	if !debit.Equal(credit) {
		return nil, apperror.New(apperror.LedgerUnbalanced, "debits and credits must be equal").
			WithDetails(map[string]string{"debit": debit.String(), "credit": credit.String()})
	}
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.canBook(ctx, tx, j.EntryDate); err != nil {
			return err
		}
		for _, l := range j.Lines {
			a, err := u.account(ctx, tx, l.AccountID)
			if err != nil {
				return err
			}
			if err := postable(a); err != nil {
				return err
			}
		}
		return u.write(ctx, tx, j)
	})
	if isUnique(err) {
		if prev, err := u.repo.JournalByClientID(ctx, key); err == nil {
			return prev, nil
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "ledger_lines_branch_id_fkey" {
		return nil, invalid("lines.branch_id", "unknown branch")
	}
	if err != nil {
		return nil, wrap(ctx, "failed to save journal", err)
	}
	return u.journal(ctx, nil, j.ID)
}

// canBook takes the writer's lock and checks the date.
func (u *Usecase) canBook(ctx context.Context, tx *gorm.DB, day time.Time) error {
	s, _, err := u.repo.LockState(ctx, tx, false)
	if err != nil {
		return err
	}
	if s.StartedAt == nil {
		return notStarted()
	}
	if day.Before(*s.StartDate) {
		return invalid("entry_date", "bookkeeping started on "+s.StartDate.Format(dateLayout))
	}
	if closed(s, day) {
		return periodClosed(s)
	}
	return nil
}

func (u *Usecase) ReverseJournal(ctx context.Context, actor, id, reason string) (*entity.Journal, error) {
	reason, err := text("reason", reason, 300)
	if err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, invalid("reason", "required")
	}
	var back *entity.Journal
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.canBook(ctx, tx, clock.Today()); err != nil {
			return err
		}
		j, err := u.journal(ctx, tx, id)
		if err != nil {
			return err
		}
		if j.Source != entity.LedgerManual || j.ReversesID != nil {
			return apperror.New(apperror.LedgerJournalAutomatic, "correct the document this journal comes from instead")
		}
		if j.ReversedByID != nil {
			return apperror.New(apperror.LedgerAlreadyReversed, "the journal is already reversed")
		}
		back = &entity.Journal{ID: utils.NewID(), EntryDate: clock.Today(), Source: entity.LedgerManual, IsVoid: true,
			SourceNumber: j.Number, Description: reason, ReversesID: &j.ID, CreatedBy: actorPtr(actor), Lines: opposite(j.Lines)}
		return u.write(ctx, tx, back)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to reverse journal", err)
	}
	return u.journal(ctx, nil, back.ID)
}

func opposite(lines []entity.JournalLine) []entity.JournalLine {
	out := make([]entity.JournalLine, len(lines))
	for i, l := range lines {
		l.Debit, l.Credit = l.Credit, l.Debit
		out[i] = l
	}
	return out
}

// write numbers and stores a journal whose lines balance.
func (u *Usecase) write(ctx context.Context, tx *gorm.DB, j *entity.Journal) error {
	j.Total = decimal.Zero
	for _, l := range j.Lines {
		j.Total = j.Total.Add(l.Debit)
	}
	var err error
	if j.Number, err = u.numbers.Next(ctx, tx, entity.DocJournal, j.EntryDate); err != nil {
		return err
	}
	return u.repo.CreateJournal(ctx, tx, j)
}
