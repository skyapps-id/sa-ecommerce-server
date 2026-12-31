package ledger

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
)

// period defaults to this month so far.
func period(from, to *time.Time) (entity.Period, error) {
	p := entity.Period{To: clock.Today()}
	if to != nil {
		p.To = *to
	}
	p.From = monthStart(p.To)
	if from != nil {
		p.From = *from
	}
	if p.To.Before(p.From) {
		return p, invalid("to", "must not be before from")
	}
	if p.Days() > entity.MaxReportDays {
		return p, invalid("from", "at most 366 days")
	}
	return p, nil
}

// yearStart is the first day of the fiscal year d falls in.
func (u *Usecase) yearStart(ctx context.Context, d time.Time) (time.Time, error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return d, internal(ctx, "failed to read ledger state", err)
	}
	return s.YearStart(s.YearOf(d)), nil
}

func (u *Usecase) AccountLedger(ctx context.Context, id string, from, to *time.Time, page, limit int) (*entity.AccountLedger, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	a, err := u.account(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	page = max(page, 1)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	sums, err := u.repo.Sums(ctx, p)
	if err != nil {
		return nil, internal(ctx, "failed to sum account", err)
	}
	out := &entity.AccountLedger{Account: *a, Period: p}
	for _, s := range sums {
		if s.AccountID == a.ID {
			out.Opening, out.Debit, out.Credit = a.Type.Balance(s.OpeningDebit, s.OpeningCredit), s.Debit, s.Credit
		}
	}
	out.Closing = out.Opening.Add(a.Type.Balance(out.Debit, out.Credit))
	rows, skipped, more, err := u.repo.Entries(ctx, a.ID, p, page, limit)
	if err != nil {
		return nil, internal(ctx, "failed to list account entries", err)
	}
	balance := out.Opening.Add(a.Type.Balance(skipped.Debit, skipped.Credit))
	for i := range rows {
		balance = balance.Add(a.Type.Balance(rows[i].Debit, rows[i].Credit))
		rows[i].Balance = balance
	}
	out.Entries, out.HasMore = rows, more
	return out, nil
}

func (u *Usecase) TrialBalance(ctx context.Context, from, to *time.Time) (*entity.TrialBalance, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	sums, err := u.repo.Sums(ctx, p)
	if err != nil {
		return nil, internal(ctx, "failed to build trial balance", err)
	}
	// Profit accounts count from their year's start; earlier years are retained.
	year, err := u.yearStart(ctx, p.From)
	if err != nil {
		return nil, err
	}
	earlier, err := u.repo.ProfitBefore(ctx, year)
	if err != nil {
		return nil, internal(ctx, "failed to build trial balance", err)
	}
	out := &entity.TrialBalance{Period: p, Rows: []entity.TrialBalanceRow{}, Retained: earlier.Debit.Sub(earlier.Credit)}
	side := func(debit, credit *decimal.Decimal, amount decimal.Decimal) {
		if amount.IsNegative() {
			*credit = credit.Sub(amount)
		} else {
			*debit = debit.Add(amount)
		}
	}
	for _, s := range sums {
		r := entity.TrialBalanceRow{LedgerSum: s, Opening: s.OpeningDebit.Sub(s.OpeningCredit)}
		r.Closing = r.Opening.Add(s.Debit).Sub(s.Credit)
		if r.Opening.IsZero() && r.Closing.IsZero() && s.Debit.IsZero() {
			continue
		}
		side(&out.OpeningDebit, &out.OpeningCredit, r.Opening)
		side(&out.ClosingDebit, &out.ClosingCredit, r.Closing)
		out.Debit, out.Credit = out.Debit.Add(s.Debit), out.Credit.Add(s.Credit)
		out.Rows = append(out.Rows, r)
	}
	side(&out.OpeningDebit, &out.OpeningCredit, out.Retained)
	side(&out.ClosingDebit, &out.ClosingCredit, out.Retained)
	return out, nil
}

// groups collects accounts of the given types, each on its normal side.
func groups(sums []entity.LedgerSum, types []entity.LedgerType, amount func(entity.LedgerSum) decimal.Decimal) []entity.StatementGroup {
	out := make([]entity.StatementGroup, 0, len(types))
	for _, t := range types {
		g := entity.StatementGroup{Type: t, Rows: []entity.StatementRow{}}
		for _, s := range sums {
			if s.Type != t {
				continue
			}
			if a := amount(s); !a.IsZero() {
				g.Rows = append(g.Rows, entity.StatementRow{AccountID: s.AccountID, Code: s.Code, Name: s.Name, NameEn: s.NameEn, Amount: a})
				g.Total = g.Total.Add(a)
			}
		}
		out = append(out, g)
	}
	return out
}

func moved(s entity.LedgerSum) decimal.Decimal { return s.Type.Balance(s.Debit, s.Credit) }

func closing(s entity.LedgerSum) decimal.Decimal {
	return s.Type.Balance(s.OpeningDebit.Add(s.Debit), s.OpeningCredit.Add(s.Credit))
}

func (u *Usecase) IncomeStatement(ctx context.Context, from, to *time.Time, whose entity.ProfitOf) (*entity.IncomeStatement, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	if whose != "" && whose != entity.ProfitOfCompany && !validID(string(whose)) {
		return nil, invalid("of", "a branch, or company")
	}
	sums, err := u.repo.ProfitSums(ctx, p, whose)
	if err != nil {
		return nil, internal(ctx, "failed to build income statement", err)
	}
	g := groups(sums, []entity.LedgerType{entity.LedgerIncome, entity.LedgerCOGS, entity.LedgerExpense,
		entity.LedgerOtherIncome, entity.LedgerOtherExpense}, moved)
	out := &entity.IncomeStatement{Period: p, Of: whose, Groups: g, NetSales: g[0].Total}
	out.GrossProfit = out.NetSales.Sub(g[1].Total)
	out.Operating = out.GrossProfit.Sub(g[2].Total)
	out.NetProfit = out.Operating.Add(g[3].Total).Sub(g[4].Total)
	if out.Branches, err = u.branchProfits(ctx, p); err != nil {
		return nil, internal(ctx, "failed to build income statement", err)
	}
	return out, nil
}

// branchProfits is a line for every branch, and one for what belongs to none if
// there is any; no lines while there is a single branch.
func (u *Usecase) branchProfits(ctx context.Context, p entity.Period) ([]entity.BranchProfit, error) {
	sums, err := u.repo.BranchSums(ctx, p)
	if err != nil {
		return nil, err
	}
	out := []entity.BranchProfit{}
	for i, s := range sums {
		if i == 0 || deref(s.BranchID) != deref(sums[i-1].BranchID) {
			out = append(out, entity.BranchProfit{BranchID: s.BranchID, BranchName: s.BranchName})
		}
		b := &out[len(out)-1]
		b.NetProfit = b.NetProfit.Add(s.Amount)
		switch s.Type {
		case entity.LedgerIncome:
			b.NetSales = b.NetSales.Add(s.Amount)
			fallthrough
		case entity.LedgerCOGS:
			b.GrossProfit = b.GrossProfit.Add(s.Amount)
			fallthrough
		case entity.LedgerExpense:
			b.Operating = b.Operating.Add(s.Amount)
		}
	}
	last := len(out) - 1 // the line without a branch
	if last < 2 {
		return []entity.BranchProfit{}, nil
	}
	if b := out[last]; b.NetProfit.IsZero() && b.NetSales.IsZero() && b.GrossProfit.IsZero() && b.Operating.IsZero() {
		out = out[:last]
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (u *Usecase) Months(ctx context.Context) ([]entity.LedgerMonth, error) {
	s, err := u.repo.State(ctx, nil)
	if err != nil {
		return nil, internal(ctx, "failed to read ledger state", err)
	}
	if s.StartedAt == nil {
		return []entity.LedgerMonth{}, nil
	}
	p := entity.Period{To: monthStart(clock.Today())}
	p.From = p.To.AddDate(0, -11, 0)
	if first := monthStart(*s.StartDate); first.After(p.From) {
		p.From = first
	}
	out, err := u.repo.Months(ctx, p)
	if err != nil {
		return nil, internal(ctx, "failed to sum months", err)
	}
	return out, nil
}

func (u *Usecase) BalanceSheet(ctx context.Context, day *time.Time) (*entity.BalanceSheet, error) {
	d := clock.Today()
	if day != nil {
		d = *day
	}
	year, err := u.yearStart(ctx, d)
	if err != nil {
		return nil, err
	}
	sums, err := u.repo.Sums(ctx, entity.Period{From: year, To: d})
	if err != nil {
		return nil, internal(ctx, "failed to build balance sheet", err)
	}
	earlier, err := u.repo.ProfitBefore(ctx, year)
	if err != nil {
		return nil, internal(ctx, "failed to build balance sheet", err)
	}
	out := &entity.BalanceSheet{Date: d, Retained: earlier.Credit.Sub(earlier.Debit)}
	out.Assets = groups(sums, []entity.LedgerType{entity.LedgerCashBank, entity.LedgerReceivable, entity.LedgerInventory,
		entity.LedgerOtherAsset, entity.LedgerFixedAsset}, closing)
	out.Liabilities = groups(sums, []entity.LedgerType{entity.LedgerPayable, entity.LedgerOtherLiability,
		entity.LedgerLongTermLiability}, closing)
	out.Equity = groups(sums, []entity.LedgerType{entity.LedgerEquity}, closing)[0]
	for _, s := range sums {
		if s.Type.ProfitLoss() {
			out.CurrentEarnings = out.CurrentEarnings.Add(s.Credit).Sub(s.Debit)
		}
	}
	for _, g := range out.Assets {
		out.TotalAssets = out.TotalAssets.Add(g.Total)
	}
	for _, g := range out.Liabilities {
		out.TotalLiabilities = out.TotalLiabilities.Add(g.Total)
	}
	out.TotalEquity = out.Equity.Total.Add(out.Retained).Add(out.CurrentEarnings)
	return out, nil
}

func (u *Usecase) CashFlow(ctx context.Context, from, to *time.Time) (*entity.CashFlow, error) {
	p, err := period(from, to)
	if err != nil {
		return nil, err
	}
	sums, err := u.repo.Sums(ctx, p)
	if err != nil {
		return nil, internal(ctx, "failed to build cash flow", err)
	}
	others, err := u.repo.CashCounterparts(ctx, p)
	if err != nil {
		return nil, internal(ctx, "failed to build cash flow", err)
	}
	out := &entity.CashFlow{Period: p}
	for _, s := range sums {
		if s.Type == entity.LedgerCashBank {
			out.Closing = out.Closing.Add(closing(s))
		}
	}
	for _, s := range others {
		g := &out.Operating
		switch s.Type {
		case entity.LedgerFixedAsset:
			g = &out.Investing
		case entity.LedgerEquity, entity.LedgerLongTermLiability:
			g = &out.Financing
		}
		// Cash moved opposite to the other side.
		amount := s.Credit.Sub(s.Debit)
		g.Rows = append(g.Rows, entity.StatementRow{AccountID: s.AccountID, Code: s.Code, Name: s.Name, NameEn: s.NameEn, Amount: amount})
		g.Total = g.Total.Add(amount)
		out.Net = out.Net.Add(amount)
	}
	// The opening balance's own cash counts as there from the start.
	out.Opening = out.Closing.Sub(out.Net)
	return out, nil
}
