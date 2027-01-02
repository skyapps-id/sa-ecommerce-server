package marketplace

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/utils"
)

// The seller's balance at the marketplace (RFC 0031). Payouts of orders are
// booked by their settlement; whatever else moves it becomes a cash
// transaction here, or waits for staff to say what it was.

const (
	walletEvery = 15 * time.Minute
	// walletOverlap reads again what may have been pending.
	walletOverlap = 14 * 24 * time.Hour
	walletBatch   = 500
)

// walletText names a cash transaction made of an entry.
var walletText = map[string]string{entity.WalletOrder: "Pencairan Shopee", entity.WalletAds: "Iklan Shopee",
	entity.WalletAffiliate: "Komisi afiliasi Shopee", entity.WalletAdjustment: "Penyesuaian dana Shopee",
	entity.WalletWithdrawal: "Penarikan saldo Shopee", entity.WalletWithdrawalCancelled: "Penarikan saldo Shopee batal",
	entity.WalletOther: "Mutasi saldo Shopee"}

// walletCategory is the cost of money that left.
var walletCategory = map[string]string{entity.WalletAds: entity.ExpenseAds, entity.WalletAffiliate: entity.ExpenseMarketplaceAffiliate,
	entity.WalletAdjustment: entity.ExpenseMarketplaceFee}

func (u *Usecase) readWallets(ctx context.Context, mode string) {
	now := clock.Now()
	shops, err := u.Repo.WantWallets(ctx, mode, now.Add(-walletEvery), now)
	if err != nil {
		_ = internal(ctx, "failed to read shops", err)
		return
	}
	for i := range shops {
		if err := u.readWallet(ctx, shops[i].ID, now); err != nil {
			// Orders go on: not every app may read the balance.
			logger.WarnCtx(ctx, "failed to read the marketplace balance", "shop", shops[i].ExternalID, "error", err)
			u.note(ctx, shops[i].ID, map[string]any{"wallet_error": err.Error()})
		}
	}
}

func (u *Usecase) readWallet(ctx context.Context, id string, now time.Time) error {
	s, c, a, err := u.access(ctx, id)
	if err != nil {
		return err
	}
	// What moved before it was connected is in the balance it started with.
	from := s.ConnectedAt
	if s.WalletSyncedAt != nil && s.WalletSyncedAt.Add(-walletOverlap).After(from) {
		from = s.WalletSyncedAt.Add(-walletOverlap)
	}
	w, err := c.Wallet(ctx, a, from, now)
	if err != nil {
		return u.failed(ctx, s, err)
	}
	rows := make([]entity.MarketplaceWalletEntry, len(w.Entries))
	for i, e := range w.Entries {
		rows[i] = entity.MarketplaceWalletEntry{ID: utils.NewID(), ShopID: s.ID, ExternalID: e.ID, Type: e.Type, Kind: e.Kind, Amount: e.Amount,
			OccurredAt: e.At, OrderNumber: e.OrderNumber, WithdrawalID: e.WithdrawalID, Note: e.Note, State: entity.WalletOpen}
	}
	fields := map[string]any{"wallet_synced_at": now, "wallet_error": ""}
	if w.Balance != nil {
		fields["wallet_balance"], fields["wallet_balance_at"] = *w.Balance, w.BalanceAt
	}
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.Repo.SaveWallet(ctx, tx, rows); err != nil {
			return err
		}
		if err := u.Repo.MatchWallet(ctx, tx, s.ID); err != nil {
			return err
		}
		return u.Repo.UpdateShop(ctx, tx, s.ID, fields)
	}); err != nil {
		return err
	}
	return u.bookWallet(ctx, s)
}

// bookWallet books what needs nobody to say what it was.
func (u *Usecase) bookWallet(ctx context.Context, s *entity.MarketplaceShop) error {
	kinds := []string{entity.WalletAds, entity.WalletAffiliate, entity.WalletAdjustment, entity.WalletWithdrawalCancelled}
	if s.BankAccountID != nil {
		kinds = append(kinds, entity.WalletWithdrawal)
	}
	ids, err := u.Repo.WalletToBook(ctx, s.ID, kinds, walletBatch)
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
			e, err := u.Repo.WalletEntry(ctx, tx, id, true)
			if err != nil || e.State != entity.WalletOpen {
				return err
			}
			if e.Kind == entity.WalletWithdrawalCancelled {
				return u.undoWithdrawal(ctx, tx, e)
			}
			b := entity.MarketplaceWalletBooking{Type: entity.CashTxOtherIncome}
			switch {
			case e.Kind == entity.WalletWithdrawal:
				b = entity.MarketplaceWalletBooking{Type: entity.CashTxTransfer, CashAccountID: *s.BankAccountID}
			case e.Amount.IsNegative():
				b.Type = entity.CashTxExpense
				if b.ExpenseCategoryID, err = u.Repo.CategoryID(ctx, tx, walletCategory[e.Kind]); err != nil {
					return err
				}
			}
			return u.bookEntry(ctx, tx, "", s, e, b)
		})
		var ae *apperror.AppError
		if errors.As(err, &ae) && ae.BizCode != apperror.InternalError {
			// Like a closed month or an account switched off: staff sees why.
			if err := u.Repo.UpdateWalletEntry(ctx, nil, id, map[string]any{"problem": ae.BizCode}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// undoWithdrawal closes a withdrawal that came back, together with itself.
// One that is not here waits for staff.
func (u *Usecase) undoWithdrawal(ctx context.Context, tx *gorm.DB, e *entity.MarketplaceWalletEntry) error {
	w, err := u.Repo.Withdrawal(ctx, tx, e.ShopID, e.WithdrawalID)
	if err != nil || w == nil || !w.Amount.Add(e.Amount).IsZero() {
		return err
	}
	if w.State == entity.WalletBooked {
		if err := u.Books.VoidCash(ctx, tx, "", *w.CashTransactionID, "Penarikan dibatalkan di Shopee"); err != nil {
			return err
		}
	}
	for _, id := range []string{w.ID, e.ID} {
		if err := u.Repo.UpdateWalletEntry(ctx, tx, id, map[string]any{"state": entity.WalletMatched, "problem": ""}); err != nil {
			return err
		}
	}
	return nil
}

func (u *Usecase) bookEntry(ctx context.Context, tx *gorm.DB, actor string, s *entity.MarketplaceShop, e *entity.MarketplaceWalletEntry,
	b entity.MarketplaceWalletBooking) error {
	day := clock.BusinessDate(e.OccurredAt)
	text := walletText[e.Kind]
	if e.OrderNumber != "" {
		text += " " + e.OrderNumber
	}
	if e.Note != "" {
		text += ": " + e.Note
	}
	in := entity.CashTransactionInput{BranchID: s.BranchID, ClientID: utils.NewID(), Type: b.Type, BusinessDate: &day, CashAccountID: s.CashAccountID,
		Amount: e.Amount.Abs(), Description: text}
	switch b.Type {
	case entity.CashTxExpense:
		in.Payee, in.ExpenseCategoryID = s.Name, &b.ExpenseCategoryID
	case entity.CashTxOtherIncome:
		in.Payee = s.Name
	case entity.CashTxTransfer:
		other := b.CashAccountID
		if e.Amount.IsNegative() {
			in.ToCashAccountID = &other
		} else {
			in.CashAccountID, in.ToCashAccountID = other, &s.CashAccountID
		}
	}
	if r := []rune(in.Payee); len(r) > 100 {
		in.Payee = string(r[:100])
	}
	id, err := u.Books.BookCash(ctx, tx, actor, in)
	if err != nil {
		return err
	}
	return u.Repo.UpdateWalletEntry(ctx, tx, e.ID, map[string]any{"state": entity.WalletBooked, "problem": "", "cash_transaction_id": id})
}

// --- For staff ---------------------------------------------------------------------

func (u *Usecase) Wallet(ctx context.Context, f entity.MarketplaceWalletFilter) (*entity.MarketplaceWallet, error) {
	page(&f.Page, &f.Limit)
	if f.ShopID != "" && !validID(f.ShopID) {
		return nil, invalid("shop_id", "unknown shop")
	}
	if f.State != "" && !slices.Contains(entity.WalletStates, f.State) {
		return nil, invalid("state", strings.Join(entity.WalletStates, ", "))
	}
	if f.Kind != "" && !slices.Contains(entity.WalletKinds, f.Kind) {
		return nil, invalid("kind", strings.Join(entity.WalletKinds, ", "))
	}
	out, err := u.Repo.WalletEntries(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list the marketplace balance", err)
	}
	shops, err := u.Shops(ctx)
	if err != nil {
		return nil, err
	}
	out.Accounts = walletAccounts(shops)
	return out, nil
}

// walletAccounts adds up the balances there of the shops that share an account here.
func walletAccounts(shops []entity.MarketplaceShop) []entity.MarketplaceWalletAccount {
	out := []entity.MarketplaceWalletAccount{}
	unread := map[string]bool{}
	for i := range shops {
		s := &shops[i]
		if s.Status == entity.MarketDisconnected {
			continue
		}
		at := slices.IndexFunc(out, func(a entity.MarketplaceWalletAccount) bool { return a.CashAccountID == s.CashAccountID })
		if at < 0 {
			at = len(out)
			out = append(out, entity.MarketplaceWalletAccount{CashAccountID: s.CashAccountID, CashAccount: s.CashAccount, Balance: s.Balance})
		}
		a := &out[at]
		a.Shops = append(a.Shops, s.Name)
		if s.WalletError != "" {
			a.Error = s.WalletError
		}
		if s.WalletBalance == nil {
			unread[a.CashAccountID] = true
			continue
		}
		sum := *s.WalletBalance
		if a.Theirs != nil {
			sum = sum.Add(*a.Theirs)
		}
		a.Theirs = &sum
		// As old as the oldest of them.
		if a.ReadAt == nil || s.WalletSyncedAt != nil && s.WalletSyncedAt.Before(*a.ReadAt) {
			a.ReadAt = s.WalletSyncedAt
		}
	}
	for i := range out {
		if unread[out[i].CashAccountID] {
			out[i].Theirs, out[i].ReadAt = nil, nil
		}
	}
	return out
}

func (u *Usecase) walletEntry(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceWalletEntry, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	e, err := u.Repo.WalletEntry(ctx, tx, id, lock)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read the marketplace balance", err)
	}
	return e, nil
}

// decide runs fn on an entry that is staff's to decide.
func (u *Usecase) decide(ctx context.Context, id string, fn func(tx *gorm.DB, e *entity.MarketplaceWalletEntry) error) (*entity.MarketplaceWalletEntry, error) {
	err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		e, err := u.walletEntry(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if e.State != entity.WalletOpen && e.State != entity.WalletIgnored {
			return apperror.New(apperror.MarketplaceEntryBooked, "it is in the books already")
		}
		return fn(tx, e)
	})
	if err != nil {
		return nil, err
	}
	return u.walletEntry(ctx, nil, id, false)
}

func (u *Usecase) BookWallet(ctx context.Context, actor, id string, in entity.MarketplaceWalletBooking) (*entity.MarketplaceWalletEntry, error) {
	return u.decide(ctx, id, func(tx *gorm.DB, e *entity.MarketplaceWalletEntry) error {
		want := entity.CashTxOtherIncome
		if e.Amount.LessThan(decimal.Zero) {
			want = entity.CashTxExpense
		}
		if in.Type != want && in.Type != entity.CashTxTransfer {
			return invalid("type", string(want)+" or "+string(entity.CashTxTransfer))
		}
		s, err := u.shop(ctx, tx, e.ShopID, false)
		if err != nil {
			return err
		}
		return u.bookEntry(ctx, tx, actor, s, e, in)
	})
}

func (u *Usecase) IgnoreWallet(ctx context.Context, id string) (*entity.MarketplaceWalletEntry, error) {
	return u.decide(ctx, id, func(tx *gorm.DB, e *entity.MarketplaceWalletEntry) error {
		if err := u.Repo.UpdateWalletEntry(ctx, tx, e.ID, map[string]any{"state": entity.WalletIgnored, "problem": ""}); err != nil {
			return internal(ctx, "failed to save the entry", err)
		}
		return nil
	})
}
