package finance

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/utils"
)

// What waits for a payout; both use a partial index holding only such rows,
// so the cost follows the backlog and not the order history.
const (
	waitingPayments = `p.requires_clearing AND p.clearing_settlement_id IS NULL`
	waitingRefunds  = `f.via = 'gateway' AND f.clearing_settlement_id IS NULL`

	paymentItems = `SELECT 'payment' AS kind, p.id, c.provider, c.id AS channel_id, c.label AS channel, o.order_no,
	    p.paid_date AS date, p.amount, round(p.amount * c.mdr_percent / 100) + c.mdr_flat AS fee
	FROM payments p JOIN payment_channels c ON c.id = p.channel_id JOIN LATERAL (
	        SELECT min(x.order_no) || CASE WHEN count(*) > 1 THEN ' +' || count(*) - 1 ELSE '' END AS order_no
	        FROM payment_orders po JOIN orders x ON x.id = po.order_id WHERE po.payment_id = p.id) o ON true
	WHERE ` + waitingPayments
	refundItems = `SELECT 'refund' AS kind, f.id, c.provider, c.id AS channel_id, c.label AS channel, o.order_no,
	    f.refund_date AS date, -f.amount AS amount, 0::numeric AS fee
	FROM order_refunds f JOIN payment_channels c ON c.id = f.channel_id JOIN orders o ON o.id = f.order_id
	WHERE ` + waitingRefunds
)

func (r *Repository) Outstanding(ctx context.Context, aged time.Time) ([]entity.ClearingOutstanding, error) {
	out := []entity.ClearingOutstanding{}
	err := r.db.WithContext(ctx).Raw(`
SELECT c.id AS channel_id, c.label AS channel, c.provider, c.cash_account_id, x.count, x.amount, x.oldest_date,
       x.aged_count, x.aged_amount
FROM (
    SELECT channel_id, count(*) AS count, sum(amount) AS amount, min(day) AS oldest_date,
           count(*) FILTER (WHERE day < @aged) AS aged_count,
           COALESCE(sum(amount) FILTER (WHERE day < @aged), 0) AS aged_amount
    FROM (SELECT p.channel_id, p.paid_date AS day, p.amount FROM payments p WHERE `+waitingPayments+`
          UNION ALL
          SELECT f.channel_id, f.refund_date, -f.amount FROM order_refunds f WHERE `+waitingRefunds+`) i
    GROUP BY channel_id
) x JOIN payment_channels c ON c.id = x.channel_id
ORDER BY c.provider, c.label, c.id`, map[string]any{"aged": aged}).Scan(&out).Error
	return out, err
}

func (r *Repository) PendingItems(ctx context.Context, provider, channelID string, limit int) ([]entity.ClearingItem, bool, error) {
	rows := []entity.ClearingItem{}
	where, args := " AND c.provider = ?", []any{provider}
	if channelID != "" {
		where += " AND c.id = ?"
		args = append(args, channelID)
	}
	all := append(append(append([]any{}, args...), args...), limit+1)
	if err := r.db.WithContext(ctx).Raw(paymentItems+where+" UNION ALL "+refundItems+where+
		" ORDER BY date, order_no, id LIMIT ?", all...).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	rows, more := cut(rows, limit)
	return rows, more, nil
}

func (r *Repository) LockItems(ctx context.Context, tx *gorm.DB, paymentIDs, refundIDs []string) ([]entity.ClearingItem, error) {
	db := tx.WithContext(ctx)
	var out []entity.ClearingItem
	if len(paymentIDs) > 0 {
		var rows []entity.ClearingItem
		if err := db.Raw(paymentItems+" AND p.id IN ? ORDER BY p.id FOR UPDATE OF p", paymentIDs).Scan(&rows).Error; err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	if len(refundIDs) > 0 {
		var rows []entity.ClearingItem
		if err := db.Raw(refundItems+" AND f.id IN ? ORDER BY f.id FOR UPDATE OF f", refundIDs).Scan(&rows).Error; err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// settlementRow is a payout without its lines.
type settlementRow struct {
	ID, ClientID, Number, Provider                 string
	ReceivedDate                                   time.Time
	CashAccountID, CashAccount                     string
	GrossAmount, FeeAmount, FeeExpected, NetAmount decimal.Decimal
	ItemCount                                      int
	ReferenceNo, Notes                             string
	Status                                         entity.ClearingStatus
	CancelledReason                                string
	CancelledAt                                    *time.Time
	CreatedBy                                      *string
	CreatedByName                                  string
	CreatedAt                                      time.Time
}

func (s *settlementRow) toEntity() entity.ClearingSettlement {
	return entity.ClearingSettlement{ID: s.ID, ClientID: s.ClientID, Number: s.Number, Provider: s.Provider,
		ReceivedDate: s.ReceivedDate, CashAccountID: s.CashAccountID, CashAccount: s.CashAccount, Gross: s.GrossAmount,
		Fee: s.FeeAmount, FeeExpected: s.FeeExpected, Net: s.NetAmount, ItemCount: s.ItemCount,
		ReferenceNo: s.ReferenceNo, Notes: s.Notes, Status: s.Status, CancelledReason: s.CancelledReason,
		CancelledAt: s.CancelledAt, CreatedBy: s.CreatedBy, CreatedByName: s.CreatedByName, CreatedAt: s.CreatedAt}
}

func settlements(db *gorm.DB) *gorm.DB {
	return db.Table("clearing_settlements s").
		Select("s.*, a.name AS cash_account, COALESCE(u.name, '') AS created_by_name").
		Joins("JOIN cash_accounts a ON a.id = s.cash_account_id").
		Joins("LEFT JOIN admins u ON u.id = s.created_by")
}

func (r *Repository) ListSettlements(ctx context.Context, f entity.ClearingFilter) (*entity.ClearingSettlementList, error) {
	q := settlements(r.db.WithContext(ctx))
	if len(f.Statuses) > 0 {
		q = q.Where("s.status IN ?", f.Statuses)
	}
	if f.Provider != "" {
		q = q.Where("s.provider = ?", f.Provider)
	}
	var rows []settlementRow
	if err := q.Order("s.received_date DESC, s.created_at DESC, s.id DESC").Offset((f.Page - 1) * f.Limit).
		Limit(f.Limit + 1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	rows, more := cut(rows, f.Limit)
	out := &entity.ClearingSettlementList{Items: make([]entity.ClearingSettlement, len(rows)), HasMore: more}
	for i := range rows {
		out.Items[i] = rows[i].toEntity()
	}
	return out, nil
}

func (r *Repository) settlement(db *gorm.DB, where, arg string) (*entity.ClearingSettlement, error) {
	row, err := one[settlementRow](settlements(db).Where(where, arg))
	if err != nil {
		return nil, err
	}
	s := row.toEntity()
	return &s, db.Raw(`SELECT CASE WHEN l.payment_id IS NULL THEN 'refund' ELSE 'payment' END AS kind,
		    COALESCE(l.payment_id, l.order_refund_id) AS id, c.provider, c.id AS channel_id, c.label AS channel,
		    l.order_no, l.item_date AS date, l.amount
		FROM clearing_settlement_lines l JOIN payment_channels c ON c.id = l.channel_id
		WHERE l.settlement_id = ? ORDER BY l.item_date, l.order_no, l.id`, s.ID).Scan(&s.Lines).Error
}

func (r *Repository) GetSettlement(ctx context.Context, tx *gorm.DB, id string) (*entity.ClearingSettlement, error) {
	if tx != nil {
		if err := r.lock(ctx, tx, "clearing_settlements", id); err != nil {
			return nil, err
		}
	}
	return r.settlement(r.conn(ctx, tx), "s.id = ?", id)
}

func (r *Repository) SettlementByClientID(ctx context.Context, clientID string) (*entity.ClearingSettlement, error) {
	return r.settlement(r.db.WithContext(ctx), "s.client_id = ?", clientID)
}

func (r *Repository) CreateSettlement(ctx context.Context, tx *gorm.DB, s *entity.ClearingSettlement) error {
	db := tx.WithContext(ctx)
	if err := db.Table("clearing_settlements").Create(map[string]any{
		"id": s.ID, "client_id": s.ClientID, "number": s.Number, "provider": s.Provider,
		"received_date": s.ReceivedDate, "cash_account_id": s.CashAccountID, "gross_amount": s.Gross,
		"fee_amount": s.Fee, "fee_expected": s.FeeExpected, "net_amount": s.Net, "item_count": len(s.Lines),
		"reference_no": s.ReferenceNo, "notes": s.Notes, "status": s.Status, "created_by": s.CreatedBy,
	}).Error; err != nil {
		return err
	}
	lines := make([]map[string]any, len(s.Lines))
	var payments, refunds []string
	for i, it := range s.Lines {
		l := map[string]any{"id": utils.NewID(), "settlement_id": s.ID, "payment_id": nil, "order_refund_id": nil,
			"channel_id": it.ChannelID, "order_no": it.OrderNo, "item_date": it.Date, "amount": it.Amount}
		if it.Kind == entity.ClearingPayment {
			l["payment_id"] = it.ID
			payments = append(payments, it.ID)
		} else {
			l["order_refund_id"] = it.ID
			refunds = append(refunds, it.ID)
		}
		lines[i] = l
	}
	for len(lines) > 0 {
		n := min(len(lines), 500)
		if err := db.Table("clearing_settlement_lines").Create(lines[:n]).Error; err != nil {
			return err
		}
		lines = lines[n:]
	}
	if len(payments) > 0 {
		if err := db.Exec("UPDATE payments SET clearing_settlement_id = ? WHERE id IN ?", s.ID, payments).Error; err != nil {
			return err
		}
	}
	if len(refunds) > 0 {
		return db.Exec("UPDATE order_refunds SET clearing_settlement_id = ? WHERE id IN ?", s.ID, refunds).Error
	}
	return nil
}

func (r *Repository) CancelSettlement(ctx context.Context, tx *gorm.DB, id, actor, reason string, at time.Time) error {
	db := tx.WithContext(ctx)
	if err := db.Table("clearing_settlements").Where("id = ?", id).Updates(map[string]any{
		"status": entity.ClearingCancelled, "cancelled_reason": reason, "cancelled_by": ptr(actor),
		"cancelled_at": at}).Error; err != nil {
		return err
	}
	// By the lines' ids: payments has no index on the settlement.
	if err := db.Exec(`UPDATE payments SET clearing_settlement_id = NULL WHERE id IN
		(SELECT payment_id FROM clearing_settlement_lines WHERE settlement_id = ? AND payment_id IS NOT NULL)`, id).Error; err != nil {
		return err
	}
	return db.Exec(`UPDATE order_refunds SET clearing_settlement_id = NULL WHERE id IN
		(SELECT order_refund_id FROM clearing_settlement_lines WHERE settlement_id = ? AND order_refund_id IS NOT NULL)`, id).Error
}

// --- Order refunds --------------------------------------------------------------------

func (r *Repository) OrderPaid(ctx context.Context, tx *gorm.DB, orderID string) (decimal.Decimal, error) {
	var sum decimal.Decimal
	err := r.conn(ctx, tx).Raw(`SELECT COALESCE(sum(po.amount), 0) FROM payment_orders po JOIN payments p ON p.id = po.payment_id
		WHERE po.order_id = ? AND p.status = 'paid'`,
		orderID).Row().Scan(&sum)
	return sum, err
}

func (r *Repository) LastPaid(ctx context.Context, tx *gorm.DB, orderID string) (string, *string, bool, error) {
	row, err := one[struct {
		ID               string
		ChannelID        *string
		RequiresClearing bool
	}](r.conn(ctx, tx).Table("payments").Select("id, channel_id, requires_clearing").
		Where("status = 'paid' AND id IN (SELECT payment_id FROM payment_orders WHERE order_id = ?)", orderID).Order("paid_at DESC, id DESC"))
	if err != nil {
		return "", nil, false, err
	}
	return row.ID, row.ChannelID, row.RequiresClearing, nil
}

func (r *Repository) OrderRefunds(ctx context.Context, tx *gorm.DB, orderID string) ([]entity.OrderRefund, error) {
	out := []entity.OrderRefund{}
	return out, r.conn(ctx, tx).Table("order_refunds f").Select("f.*, COALESCE(a.name, '') AS cash_account").
		Joins("LEFT JOIN cash_accounts a ON a.id = f.cash_account_id").
		Where("f.order_id = ?", orderID).Order("f.created_at, f.id").Scan(&out).Error
}

func (r *Repository) CreateRefund(ctx context.Context, tx *gorm.DB, f *entity.OrderRefund) error {
	return tx.WithContext(ctx).Table("order_refunds").Create(map[string]any{
		"id": f.ID, "order_id": f.OrderID, "payment_id": f.PaymentID, "channel_id": f.ChannelID, "via": f.Via,
		"amount": f.Amount, "cash_account_id": f.CashAccountID, "refund_date": f.RefundDate, "note": f.Note,
		"created_by": f.CreatedBy}).Error
}
