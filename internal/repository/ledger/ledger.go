// Package ledger stores the chart of accounts and journals (RFC 0017).
package ledger

import (
	"context"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
)

var _ repository.LedgerRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

const dateLayout = "2006-01-02"

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// one scans a single row, ErrRecordNotFound without any.
func one[T any](q *gorm.DB) (*T, error) {
	var rows []T
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

func day(d *time.Time) any {
	if d == nil {
		return nil
	}
	return d.Format(dateLayout)
}

// --- State ------------------------------------------------------------------------

const stateColumns = `SELECT start_date, started_at, closed_through,
       (SELECT start_month FROM ledger_fiscal_year) AS fiscal_month FROM ledger_state`

func (r *Repository) State(ctx context.Context, tx *gorm.DB) (*entity.LedgerState, error) {
	return one[entity.LedgerState](r.conn(ctx, tx).Raw(stateColumns))
}

func (r *Repository) LockState(ctx context.Context, tx *gorm.DB, skip bool) (*entity.LedgerState, bool, error) {
	q := stateColumns + " FOR UPDATE"
	if skip {
		q += " SKIP LOCKED"
	}
	s, err := one[entity.LedgerState](tx.WithContext(ctx).Raw(q))
	if skip && err == gorm.ErrRecordNotFound {
		return nil, false, nil
	}
	if err == nil && !skip {
		// Read again now that the lock is held: the row may have waited for it.
		s, err = r.State(ctx, tx)
	}
	return s, err == nil, err
}

func (r *Repository) Freeze(ctx context.Context, tx *gorm.DB) error {
	return tx.WithContext(ctx).Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ").Error
}

func (r *Repository) SetStartDate(ctx context.Context, tx *gorm.DB, d *time.Time) error {
	return tx.WithContext(ctx).Exec("UPDATE ledger_state SET start_date = ?", day(d)).Error
}

func (r *Repository) SetStarted(ctx context.Context, tx *gorm.DB, at time.Time) error {
	return tx.WithContext(ctx).Exec("UPDATE ledger_state SET started_at = ?", at).Error
}

func (r *Repository) SetClosedThrough(ctx context.Context, tx *gorm.DB, d *time.Time) error {
	return tx.WithContext(ctx).Exec("UPDATE ledger_state SET closed_through = ?", day(d)).Error
}

func (r *Repository) SetFiscalMonth(ctx context.Context, tx *gorm.DB, month int) error {
	return tx.WithContext(ctx).Exec("UPDATE ledger_fiscal_year SET start_month = ?", month).Error
}

func (r *Repository) Failures(ctx context.Context, limit int) ([]entity.LedgerFailure, error) {
	out := []entity.LedgerFailure{}
	return out, r.db.WithContext(ctx).Raw(`
SELECT source, source_id, error, created_at AS since FROM ledger_queue WHERE attempts > 0 ORDER BY id LIMIT ?`, limit).
		Scan(&out).Error
}

// --- Accounts ---------------------------------------------------------------------

// Balances come from the daily totals: one row per account and day. Income and
// expenses count from this fiscal year's start, as in the statements. Argument: today.
const accounts = `
SELECT a.id, a.code, a.name, a.name_en, a.type, a.system_key, a.is_active,
       EXISTS (SELECT 1 FROM ledger_links l WHERE l.account_id = a.id AND l.kind = 'cash_account') AS cash_linked,
       EXISTS (SELECT 1 FROM ledger_daily d WHERE d.account_id = a.id)
         OR EXISTS (SELECT 1 FROM cash_transaction_accounts t WHERE t.ledger_account_id = a.id) AS has_entries,
       COALESCE(s.debit, 0) AS debit, COALESCE(s.credit, 0) AS credit
FROM ledger_accounts a
LEFT JOIN LATERAL (SELECT sum(debit) AS debit, sum(credit) AS credit FROM ledger_daily
 WHERE account_id = a.id AND (a.type NOT IN ` + profitTypes + ` OR day >= (SELECT ledger_year_start(CAST(? AS date))))) s ON true`

func today() string { return clock.Today().Format(dateLayout) }

func (r *Repository) Accounts(ctx context.Context, tx *gorm.DB) ([]entity.LedgerAccount, error) {
	out := []entity.LedgerAccount{}
	return out, r.conn(ctx, tx).Raw(accounts+" ORDER BY a.code", today()).Scan(&out).Error
}

func (r *Repository) Account(ctx context.Context, tx *gorm.DB, id string) (*entity.LedgerAccount, error) {
	return one[entity.LedgerAccount](r.conn(ctx, tx).Raw(accounts+" WHERE a.id = ?", today(), id))
}

func (r *Repository) SaveAccount(ctx context.Context, tx *gorm.DB, a *entity.LedgerAccount, create bool) error {
	db := r.conn(ctx, tx)
	if create {
		return db.Exec("INSERT INTO ledger_accounts (id, code, name, name_en, type, is_active) VALUES (?, ?, ?, ?, ?, ?)",
			a.ID, a.Code, a.Name, a.NameEn, a.Type, a.IsActive).Error
	}
	return db.Exec(`UPDATE ledger_accounts SET code = ?, name = ?, name_en = ?, type = ?, is_active = ?, updated_at = now()
WHERE id = ?`, a.Code, a.Name, a.NameEn, a.Type, a.IsActive, a.ID).Error
}

func (r *Repository) DeleteAccount(ctx context.Context, tx *gorm.DB, id string) error {
	return r.conn(ctx, tx).Exec("DELETE FROM ledger_accounts WHERE id = ?", id).Error
}

const linkable = `
(SELECT 'cash_account' AS kind, id AS ref_id, name AS ref_name, '' AS system_key, 0 AS sort_order, code AS sort_name FROM cash_accounts
 UNION ALL
 SELECT 'expense_category', id, name, COALESCE(system_key, ''), sort_order, name FROM expense_categories) x`

func (r *Repository) Links(ctx context.Context, tx *gorm.DB) ([]entity.LedgerLink, error) {
	out := []entity.LedgerLink{}
	return out, r.conn(ctx, tx).Raw(`
SELECT x.kind, x.ref_id, x.ref_name, x.system_key, l.account_id
FROM ` + linkable + ` JOIN ledger_links l ON l.kind = x.kind AND l.ref_id = x.ref_id
ORDER BY x.kind, x.sort_order, x.sort_name`).Scan(&out).Error
}

func (r *Repository) Unlinked(ctx context.Context, tx *gorm.DB) ([]entity.LedgerLink, error) {
	out := []entity.LedgerLink{}
	return out, r.conn(ctx, tx).Raw(`
SELECT x.kind, x.ref_id, x.ref_name, x.system_key
FROM ` + linkable + `
WHERE NOT EXISTS (SELECT 1 FROM ledger_links l WHERE l.kind = x.kind AND l.ref_id = x.ref_id)
ORDER BY x.kind, x.sort_order, x.sort_name`).Scan(&out).Error
}

func (r *Repository) SaveLink(ctx context.Context, tx *gorm.DB, l entity.LedgerLink) error {
	return r.conn(ctx, tx).Exec(`
INSERT INTO ledger_links (kind, ref_id, account_id) VALUES (?, ?, ?)
ON CONFLICT (kind, ref_id) DO UPDATE SET account_id = EXCLUDED.account_id`, l.Kind, l.RefID, l.AccountID).Error
}

// --- Journals ----------------------------------------------------------------------

func (r *Repository) CreateJournal(ctx context.Context, tx *gorm.DB, j *entity.Journal) error {
	db := tx.WithContext(ctx)
	if err := db.Exec(`
INSERT INTO ledger_journals (id, client_id, number, entry_date, source, source_id, source_number, is_void, description,
                             total, reverses_id, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, j.ID, j.ClientID, j.Number, day(&j.EntryDate), j.Source, j.SourceID,
		j.SourceNumber, j.IsVoid, j.Description, j.Total, j.ReversesID, j.CreatedBy).Error; err != nil {
		return err
	}
	// One statement: the balance check and the daily totals run once over all lines.
	values := make([]string, len(j.Lines))
	args := make([]any, 0, len(j.Lines)*7)
	for i, l := range j.Lines {
		values[i] = "(?, ?, ?, ?, ?, ?, ?)"
		args = append(args, j.ID, l.AccountID, day(&j.EntryDate), l.Debit, l.Credit, l.Memo, l.BranchID)
	}
	return db.Exec("INSERT INTO ledger_lines (journal_id, account_id, entry_date, debit, credit, memo, branch_id) VALUES "+
		strings.Join(values, ", "), args...).Error
}

const journals = `
SELECT j.id, j.client_id, j.number, j.entry_date, j.source, j.source_id, j.source_number, j.is_void, j.description,
       j.total, j.reverses_id, COALESCE(o.number, '') AS reverses_number, b.id AS reversed_by_id,
       COALESCE(b.number, '') AS reversed_by_number, j.created_by, COALESCE(u.name, '') AS created_by_name, j.created_at,
       COALESCE((SELECT string_agg(DISTINCT br.name, ', ') FROM ledger_lines l JOIN branches br ON br.id = l.branch_id
                 WHERE l.journal_id = j.id), '') AS branch
FROM ledger_journals j
LEFT JOIN ledger_journals o ON o.id = j.reverses_id
LEFT JOIN ledger_journals b ON b.reverses_id = j.id
LEFT JOIN admins u ON u.id = j.created_by`

func (r *Repository) journal(db *gorm.DB, where string, args ...any) (*entity.Journal, error) {
	j, err := one[entity.Journal](db.Raw(journals+" WHERE "+where, args...))
	if err != nil {
		return nil, err
	}
	return j, db.Raw(`
SELECT l.account_id, a.code AS account_code, a.name AS account_name, a.name_en AS account_name_en, l.debit, l.credit, l.memo,
       l.branch_id, COALESCE(b.name, '') AS branch_name
FROM ledger_lines l JOIN ledger_accounts a ON a.id = l.account_id LEFT JOIN branches b ON b.id = l.branch_id WHERE l.journal_id = ? ORDER BY l.id`, j.ID).
		Scan(&j.Lines).Error
}

func (r *Repository) Journal(ctx context.Context, tx *gorm.DB, id string) (*entity.Journal, error) {
	return r.journal(r.conn(ctx, tx), "j.id = ?", id)
}

func (r *Repository) JournalByClientID(ctx context.Context, clientID string) (*entity.Journal, error) {
	return r.journal(r.db.WithContext(ctx), "j.client_id = ?", clientID)
}

func (r *Repository) JournalOf(ctx context.Context, tx *gorm.DB, source, sourceID string) (*entity.Journal, error) {
	return r.journal(r.conn(ctx, tx), "j.source = ? AND j.source_id = ? AND NOT j.is_void", source, sourceID)
}

func (r *Repository) Journals(ctx context.Context, f entity.JournalFilter) (*entity.JournalList, error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, a ...any) { where, args = append(where, cond), append(args, a...) }
	if f.From != nil {
		add("j.entry_date >= ?", day(f.From))
	}
	if f.To != nil {
		add("j.entry_date <= ?", day(f.To))
	}
	if len(f.Sources) > 0 {
		add("j.source IN ?", f.Sources)
	}
	// A journal can hold lines of several branches: any of them will do.
	if cond := branch.Cond(ctx, "l.branch_id"); cond != "TRUE" {
		add("EXISTS (SELECT 1 FROM ledger_lines l WHERE l.journal_id = j.id AND " + cond + ")")
	}
	if f.Search != "" {
		p := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Search) + "%"
		add("(j.number ILIKE ? OR j.source_number ILIKE ? OR j.description ILIKE ?)", p, p, p)
	}
	out := &entity.JournalList{Items: []entity.Journal{}}
	args = append(args, f.Limit+1, (f.Page-1)*f.Limit)
	if err := r.db.WithContext(ctx).Raw(journals+" WHERE "+strings.Join(where, " AND ")+
		" ORDER BY j.entry_date DESC, j.number DESC LIMIT ? OFFSET ?", args...).Scan(&out.Items).Error; err != nil {
		return nil, err
	}
	if len(out.Items) > f.Limit {
		out.Items, out.HasMore = out.Items[:f.Limit], true
	}
	return out, nil
}

// --- Statements ---------------------------------------------------------------------

const profitTypes = "('income', 'cogs', 'expense', 'other_income', 'other_expense')"

func (r *Repository) Sums(ctx context.Context, p entity.Period) ([]entity.LedgerSum, error) {
	out := []entity.LedgerSum{}
	return out, r.db.WithContext(ctx).Raw(`
SELECT a.id AS account_id, a.code, a.name, a.name_en, a.type,
       COALESCE(sum(d.debit) FILTER (WHERE d.day < CAST(@from AS date)), 0)   AS opening_debit,
       COALESCE(sum(d.credit) FILTER (WHERE d.day < CAST(@from AS date)), 0)  AS opening_credit,
       COALESCE(sum(d.debit) FILTER (WHERE d.day >= CAST(@from AS date)), 0)  AS debit,
       COALESCE(sum(d.credit) FILTER (WHERE d.day >= CAST(@from AS date)), 0) AS credit
FROM ledger_accounts a
JOIN ledger_daily d ON d.account_id = a.id AND d.day <= CAST(@to AS date)
 AND (a.type NOT IN `+profitTypes+` OR d.day >= (SELECT ledger_year_start(CAST(@from AS date))))
GROUP BY a.id
ORDER BY a.code`, map[string]any{"from": p.From.Format(dateLayout), "to": p.To.Format(dateLayout)}).Scan(&out).Error
}

// earned is the movement of the P&L accounts from @from to @to by day and
// branch. A yearly closing empties them; the year still earned its profit, so
// that is taken out again.
const earned = `(
    SELECT account_id, day, branch_id, debit, credit FROM ledger_daily WHERE day BETWEEN CAST(@from AS date) AND CAST(@to AS date)
    UNION ALL
    SELECT l.account_id, j.entry_date, l.branch_id, -l.debit, -l.credit
    FROM ledger_journals j JOIN ledger_lines l ON l.journal_id = j.id
    WHERE j.source = '` + entity.LedgerYearClosing + `' AND j.entry_date BETWEEN CAST(@from AS date) AND CAST(@to AS date)
  ) x JOIN ledger_accounts a ON a.id = x.account_id AND a.type IN ` + profitTypes

func (r *Repository) ProfitSums(ctx context.Context, p entity.Period, whose entity.ProfitOf) ([]entity.LedgerSum, error) {
	out := []entity.LedgerSum{}
	cond := "TRUE"
	switch whose {
	case "":
	case entity.ProfitOfCompany:
		cond = "x.branch_id IS NULL"
	default:
		cond = "x.branch_id = CAST(@branch AS uuid)"
	}
	return out, r.db.WithContext(ctx).Raw(`
SELECT a.id AS account_id, a.code, a.name, a.name_en, a.type, sum(x.debit) AS debit, sum(x.credit) AS credit
FROM `+earned+` WHERE `+cond+` GROUP BY a.id ORDER BY a.code`, map[string]any{"from": day(&p.From), "to": day(&p.To),
		"branch": string(whose)}).Scan(&out).Error
}

func (r *Repository) BranchSums(ctx context.Context, p entity.Period) ([]entity.BranchSum, error) {
	out := []entity.BranchSum{}
	return out, r.db.WithContext(ctx).Raw(`
SELECT b.id AS branch_id, COALESCE(b.name, '') AS branch_name, COALESCE(s.type, 'income') AS type, COALESCE(s.amount, 0) AS amount
FROM (SELECT id, name, is_hq FROM branches UNION ALL SELECT NULL, NULL, false) b
LEFT JOIN (SELECT x.branch_id, a.type, sum(x.credit - x.debit) AS amount FROM `+earned+` GROUP BY 1, 2) s
  ON s.branch_id IS NOT DISTINCT FROM b.id
ORDER BY b.id IS NULL, b.is_hq DESC, b.name, b.id`, map[string]any{"from": day(&p.From), "to": day(&p.To)}).Scan(&out).Error
}

func (r *Repository) ProfitLines(ctx context.Context, tx *gorm.DB, p entity.Period) ([]entity.JournalLine, error) {
	out := []entity.JournalLine{}
	return out, r.conn(ctx, tx).Raw(`
SELECT d.account_id, d.branch_id, greatest(sum(d.credit - d.debit), 0) AS debit, greatest(sum(d.debit - d.credit), 0) AS credit
FROM ledger_daily d JOIN ledger_accounts a ON a.id = d.account_id AND a.type IN `+profitTypes+`
LEFT JOIN branches b ON b.id = d.branch_id
WHERE d.day BETWEEN CAST(? AS date) AND CAST(? AS date)
GROUP BY d.account_id, a.code, d.branch_id, b.is_hq, b.name HAVING sum(d.debit) <> sum(d.credit)
ORDER BY a.code, b.is_hq DESC NULLS LAST, b.name`, day(&p.From), day(&p.To)).Scan(&out).Error
}

func (r *Repository) Months(ctx context.Context, p entity.Period) ([]entity.LedgerMonth, error) {
	out := []entity.LedgerMonth{}
	return out, r.db.WithContext(ctx).Raw(`
SELECT m.month, COALESCE(s.income, 0) AS income, COALESCE(s.cost, 0) AS cost
FROM generate_series(CAST(@from AS timestamp), CAST(@last AS timestamp), interval '1 month') AS m(month)
LEFT JOIN (
  SELECT date_trunc('month', CAST(x.day AS timestamp)) AS month,
         sum(x.credit - x.debit) FILTER (WHERE a.type IN ('income', 'other_income'))      AS income,
         sum(x.debit - x.credit) FILTER (WHERE a.type NOT IN ('income', 'other_income')) AS cost
  FROM `+earned+`
  GROUP BY 1
) s ON s.month = m.month
ORDER BY m.month`, map[string]any{"from": p.From.Format(dateLayout), "last": p.To.Format(dateLayout),
		"to": p.To.AddDate(0, 1, -1).Format(dateLayout)}).Scan(&out).Error
}

func (r *Repository) Years(ctx context.Context, tx *gorm.DB, from, to int) ([]entity.LedgerYear, error) {
	out := []entity.LedgerYear{}
	return out, r.conn(ctx, tx).Raw(`
SELECT y.year, y.start, y."end", y.closed_at, y.journal_id, COALESCE(j.number, '') AS journal_number, COALESCE(u.name, '') AS closed_by_name,
       COALESCE(y.profit, (SELECT sum(d.credit - d.debit) FROM ledger_accounts a JOIN ledger_daily d ON d.account_id = a.id
        WHERE a.type IN `+profitTypes+` AND d.day BETWEEN y.start AND y."end"), 0) AS profit
FROM (SELECT g.year, make_date(g.year, f.start_month, 1) AS start,
             CAST(make_date(g.year, f.start_month, 1) + interval '1 year - 1 day' AS date) AS "end", c.closed_at, c.journal_id, c.closed_by, c.profit
      FROM generate_series(CAST(? AS integer), CAST(? AS integer)) AS g(year) CROSS JOIN ledger_fiscal_year f
      LEFT JOIN ledger_years c ON c.year = g.year) y
LEFT JOIN ledger_journals j ON j.id = y.journal_id
LEFT JOIN admins u ON u.id = y.closed_by
ORDER BY y.year DESC`, from, to).Scan(&out).Error
}

func (r *Repository) AddYear(ctx context.Context, tx *gorm.DB, y entity.LedgerYear, by *string) error {
	return tx.WithContext(ctx).Exec("INSERT INTO ledger_years (year, journal_id, profit, closed_by, closed_at) VALUES (?, ?, ?, ?, ?)",
		y.Year, y.JournalID, y.Profit, by, y.ClosedAt).Error
}

func (r *Repository) DeleteYear(ctx context.Context, tx *gorm.DB, year int) error {
	return tx.WithContext(ctx).Exec("DELETE FROM ledger_years WHERE year = ?", year).Error
}

func (r *Repository) ProfitBefore(ctx context.Context, d time.Time) (entity.LedgerSum, error) {
	s, err := one[entity.LedgerSum](r.db.WithContext(ctx).Raw(`
SELECT COALESCE(sum(d.debit), 0) AS debit, COALESCE(sum(d.credit), 0) AS credit
FROM ledger_accounts a JOIN ledger_daily d ON d.account_id = a.id
WHERE a.type IN `+profitTypes+` AND d.day < CAST(? AS date)`, d.Format(dateLayout)))
	if err != nil {
		return entity.LedgerSum{}, err
	}
	return *s, nil
}

func (r *Repository) AccountSum(ctx context.Context, accountID string, p entity.Period) (entity.LedgerSum, bool, error) {
	cond := branch.Cond(ctx, "d.branch_id")
	s, err := one[struct {
		entity.LedgerSum
		Shared bool
	}](r.db.WithContext(ctx).Raw(`
SELECT COALESCE(sum(d.debit) FILTER (WHERE d.day < CAST(@from AS date) AND `+cond+`), 0)   AS opening_debit,
       COALESCE(sum(d.credit) FILTER (WHERE d.day < CAST(@from AS date) AND `+cond+`), 0)  AS opening_credit,
       COALESCE(sum(d.debit) FILTER (WHERE d.day >= CAST(@from AS date) AND `+cond+`), 0)  AS debit,
       COALESCE(sum(d.credit) FILTER (WHERE d.day >= CAST(@from AS date) AND `+cond+`), 0) AS credit,
       COALESCE(bool_or(d.branch_id IS NULL AND (`+cond+`) IS NOT TRUE), false)            AS shared
FROM ledger_accounts a
JOIN ledger_daily d ON d.account_id = a.id AND d.day <= CAST(@to AS date)
 AND (a.type NOT IN `+profitTypes+` OR d.day >= (SELECT ledger_year_start(CAST(@from AS date))))
WHERE a.id = @id`, map[string]any{"id": accountID, "from": day(&p.From), "to": day(&p.To)}))
	if err != nil {
		return entity.LedgerSum{}, false, err
	}
	return s.LedgerSum, s.Shared, nil
}

func (r *Repository) Entries(ctx context.Context, accountID string, p entity.Period, page, limit int) ([]entity.LedgerEntry, entity.LedgerSum, bool, error) {
	db := r.db.WithContext(ctx)
	in := map[string]any{"id": accountID, "from": p.From.Format(dateLayout), "to": p.To.Format(dateLayout),
		"offset": (page - 1) * limit, "limit": limit + 1}
	lines := `FROM ledger_lines l
WHERE l.account_id = @id AND ` + branch.Cond(ctx, "l.branch_id") + ` AND l.entry_date BETWEEN CAST(@from AS date) AND CAST(@to AS date)
ORDER BY l.entry_date, l.id`
	var skipped struct{ Debit, Credit decimal.Decimal }
	if page > 1 {
		if err := db.Raw(`SELECT COALESCE(sum(debit), 0) AS debit, COALESCE(sum(credit), 0) AS credit
FROM (SELECT l.debit, l.credit `+lines+` LIMIT @offset) x`, in).Scan(&skipped).Error; err != nil {
			return nil, entity.LedgerSum{}, false, err
		}
	}
	rows := []entity.LedgerEntry{}
	if err := db.Raw(`
SELECT j.id AS journal_id, j.number AS journal_number, x.entry_date, j.source, j.source_id, j.source_number, j.is_void,
       j.description, x.memo, x.debit, x.credit, COALESCE((SELECT br.name FROM branches br WHERE br.id = x.branch_id), '') AS branch
FROM (SELECT l.* `+lines+` LIMIT @limit OFFSET @offset) x
JOIN ledger_journals j ON j.id = x.journal_id
ORDER BY x.entry_date, x.id`, in).Scan(&rows).Error; err != nil {
		return nil, entity.LedgerSum{}, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	return rows, entity.LedgerSum{Debit: skipped.Debit, Credit: skipped.Credit}, more, nil
}
