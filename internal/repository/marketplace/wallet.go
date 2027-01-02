package marketplace

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
)

// walletState is an entry's state: voiding its cash transaction opens it again.
const walletState = "CASE WHEN e.state = 'booked' AND t.status = 'voided' THEN 'open' ELSE e.state END"

func wallet(db *gorm.DB) *gorm.DB {
	return db.Table("marketplace_wallet_entries e").Select(`e.*, ` + walletState + ` AS state, s.name AS shop,
			COALESCE(t.number, '') AS cash_number, COALESCE(t.type, '') AS cash_type,
			COALESCE(c.name, CASE WHEN t.type = 'transfer' THEN CASE WHEN e.amount < 0 THEN i.name ELSE o.name END END, '') AS booked_as,
			COALESCE(CAST(m.id AS text), '') AS order_id`).
		Joins("JOIN marketplace_shops s ON s.id = e.shop_id").
		Joins("LEFT JOIN cash_transactions t ON t.id = e.cash_transaction_id").
		Joins("LEFT JOIN expense_categories c ON c.id = t.expense_category_id").
		Joins("LEFT JOIN cash_accounts o ON o.id = t.cash_account_id").
		Joins("LEFT JOIN cash_accounts i ON i.id = t.to_cash_account_id").
		Joins("LEFT JOIN marketplace_orders m ON m.shop_id = e.shop_id AND m.number = e.order_number")
}

func (r *Repository) SaveWallet(ctx context.Context, tx *gorm.DB, list []entity.MarketplaceWalletEntry) error {
	for len(list) > 0 {
		n := min(500, len(list))
		if err := tx.WithContext(ctx).Table("marketplace_wallet_entries").Clauses(clause.OnConflict{DoNothing: true}).
			Create(list[:n]).Error; err != nil {
			return err
		}
		list = list[n:]
	}
	return nil
}

func (r *Repository) MatchWallet(ctx context.Context, tx *gorm.DB, shopID string) error {
	// Orders sent from the marketplace's own warehouse are not in the books.
	return tx.WithContext(ctx).Exec(`UPDATE marketplace_wallet_entries e SET state = 'matched', problem = '', updated_at = ?
		WHERE e.shop_id = ? AND e.state = 'open' AND e.kind = 'order' AND EXISTS (SELECT 1 FROM marketplace_orders o
		    WHERE o.shop_id = e.shop_id AND o.number = e.order_number AND o.hold <> 'external')`, clock.Now(), shopID).Error
}

func (r *Repository) WalletToBook(ctx context.Context, shopID string, kinds []string, limit int) ([]string, error) {
	var out []string
	// Only those never booked: what staff voided is theirs to say.
	return out, r.db.WithContext(ctx).Table("marketplace_wallet_entries").Where("shop_id = ? AND state = 'open' AND kind IN ?", shopID, kinds).
		Order("occurred_at, id").Limit(limit).Pluck("id", &out).Error
}

func (r *Repository) lockWallet(ctx context.Context, tx *gorm.DB, where string, args ...any) error {
	return tx.WithContext(ctx).Exec("SELECT 1 FROM marketplace_wallet_entries WHERE "+where+" FOR UPDATE", args...).Error
}

func (r *Repository) WalletEntry(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceWalletEntry, error) {
	if lock {
		if err := r.lockWallet(ctx, tx, "id = ?", id); err != nil {
			return nil, err
		}
	}
	var out entity.MarketplaceWalletEntry
	return &out, branch.Owned(ctx, wallet(r.conn(ctx, tx)), "s.branch_id").Where("e.id = ?", id).Take(&out).Error
}

func (r *Repository) Withdrawal(ctx context.Context, tx *gorm.DB, shopID, withdrawalID string) (*entity.MarketplaceWalletEntry, error) {
	if withdrawalID == "" {
		return nil, nil
	}
	const where = "shop_id = ? AND kind = 'withdrawal' AND withdrawal_id = ?"
	if err := r.lockWallet(ctx, tx, where, shopID, withdrawalID); err != nil {
		return nil, err
	}
	var out entity.MarketplaceWalletEntry
	return none(&out, wallet(tx.WithContext(ctx)).Where("e.shop_id = ? AND e.kind = 'withdrawal' AND e.withdrawal_id = ?", shopID, withdrawalID).
		Take(&out).Error)
}

func (r *Repository) UpdateWalletEntry(ctx context.Context, tx *gorm.DB, id string, fields map[string]any) error {
	fields["updated_at"] = clock.Now()
	return r.conn(ctx, tx).Table("marketplace_wallet_entries").Where("id = ?", id).Updates(fields).Error
}

func (r *Repository) WalletEntries(ctx context.Context, f entity.MarketplaceWalletFilter) (*entity.MarketplaceWallet, error) {
	out := &entity.MarketplaceWallet{Items: []entity.MarketplaceWalletEntry{}}
	db := r.db.WithContext(ctx)
	count := branch.Where(ctx, wallet(db), "s.branch_id").Where(walletState + " = 'open'")
	q := branch.Where(ctx, wallet(db), "s.branch_id")
	if f.ShopID != "" {
		q, count = q.Where("e.shop_id = ?", f.ShopID), count.Where("e.shop_id = ?", f.ShopID)
	}
	var n int64
	if err := count.Count(&n).Error; err != nil {
		return nil, err
	}
	out.Open = int(n)
	if f.State != "" {
		q = q.Where(walletState+" = ?", f.State)
	}
	if f.Kind != "" {
		q = q.Where("e.kind = ?", f.Kind)
	}
	if err := q.Order("e.occurred_at DESC, e.id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit + 1).Scan(&out.Items).Error; err != nil {
		return nil, err
	}
	if len(out.Items) > f.Limit {
		out.Items, out.HasMore = out.Items[:f.Limit], true
	}
	return out, nil
}

func (r *Repository) CategoryID(ctx context.Context, tx *gorm.DB, key string) (string, error) {
	var out string
	return out, r.conn(ctx, tx).Raw("SELECT id FROM expense_categories WHERE system_key = ?", key).Row().Scan(&out)
}
