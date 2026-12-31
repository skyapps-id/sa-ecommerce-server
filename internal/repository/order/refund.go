package order

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) SaveRefundAccount(ctx context.Context, tx *gorm.DB, a *entity.RefundBankAccount) error {
	now := clock.Now()
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	m := model.OrderRefundAccount(*a)
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "order_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"bank_code", "bank_name", "account_number", "account_holder",
			"reject_reason", "updated_at"}),
	}).Create(&m).Error
}

func (r *Repository) Head(ctx context.Context, id string) (*entity.Order, error) {
	var m model.Order
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

// Waiting refunds come off the partial index on needs_refund and made ones off
// order_refunds, each cut to the page before they are merged.
const (
	refundsWaiting = `
SELECT o.order_no, (SELECT br.name FROM branches br WHERE br.id = o.branch_id) AS branch,
       o.status AS order_status, o.customer_id, o.contact_name, o.phone,
       CASE WHEN a.order_id IS NULL OR a.reject_reason <> '' THEN 'waiting_account' ELSE 'ready' END AS status,
       GREATEST(COALESCE((SELECT sum(po.amount) FROM payment_orders po JOIN payments p ON p.id = po.payment_id
           WHERE po.order_id = o.id AND p.status = 'paid'), 0)
         - COALESCE((SELECT sum(amount) FROM order_refunds WHERE order_id = o.id), 0)
         - CASE WHEN o.status IN ('PAID', 'PROCESSING', 'SHIPPED', 'DELIVERED', 'COMPLETED') THEN o.total ELSE 0 END, 0) AS amount,
       COALESCE(o.cancelled_at, o.updated_at) AS at, o.cancel_reason AS reason,
       COALESCE(a.bank_name, '') AS bank_name, COALESCE(a.account_number, '') AS account_number,
       COALESCE(a.account_holder, '') AS account_holder, COALESCE(a.reject_reason, '') AS reject_reason,
       '' AS via, '' AS cash_account, '' AS note
FROM orders o LEFT JOIN order_refund_accounts a ON a.order_id = o.id
WHERE o.needs_refund`
	refundsDone = `
SELECT o.order_no, (SELECT br.name FROM branches br WHERE br.id = o.branch_id) AS branch,
       o.status AS order_status, o.customer_id, o.contact_name, o.phone, 'done' AS status, f.amount,
       f.created_at AS at, o.cancel_reason AS reason, COALESCE(a.bank_name, '') AS bank_name,
       COALESCE(a.account_number, '') AS account_number, COALESCE(a.account_holder, '') AS account_holder,
       '' AS reject_reason, f.via, COALESCE(c.name, '') AS cash_account, f.note
FROM order_refunds f JOIN orders o ON o.id = f.order_id
LEFT JOIN order_refund_accounts a ON a.order_id = o.id AND f.via = 'account'
LEFT JOIN cash_accounts c ON c.id = f.cash_account_id
WHERE true`
	refundsQuery = ` AND (o.order_no ILIKE @q OR o.contact_name ILIKE @q OR o.phone ILIKE @q OR a.account_number ILIKE @q OR a.account_holder ILIKE @q)`
)

func (r *Repository) ListRefunds(ctx context.Context, f entity.RefundFilter) ([]entity.RefundRow, bool, error) {
	has := func(s entity.RefundStatus) bool { return slices.Contains(f.Statuses, s) }
	args := map[string]any{"q": "%" + escapeLike(f.Query) + "%", "top": f.Page*f.Limit + 1, "limit": f.Limit + 1,
		"offset": (f.Page - 1) * f.Limit}
	search := ""
	if f.Query != "" {
		search = refundsQuery
	}
	if cond := branch.Cond(ctx, "o.branch_id"); cond != "TRUE" {
		search += " AND " + cond
	}
	var parts []string
	if has(entity.RefundWaitingAccount) || has(entity.RefundReady) {
		q := refundsWaiting + search
		switch {
		case !has(entity.RefundReady):
			q += " AND (a.order_id IS NULL OR a.reject_reason <> '')"
		case !has(entity.RefundWaitingAccount):
			q += " AND a.reject_reason = ''"
		}
		parts = append(parts, "("+q+" ORDER BY COALESCE(o.cancelled_at, o.updated_at) DESC, o.id DESC LIMIT @top)")
	}
	if has(entity.RefundDone) {
		parts = append(parts, "("+refundsDone+search+" ORDER BY f.created_at DESC, f.id DESC LIMIT @top)")
	}
	if len(parts) == 0 {
		return nil, false, nil
	}
	var rows []entity.RefundRow
	err := r.db.WithContext(ctx).Raw("SELECT * FROM ("+strings.Join(parts, " UNION ALL ")+
		") r ORDER BY (status = 'done'), at DESC, order_no LIMIT @limit OFFSET @offset", args).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	return rows, more, nil
}
