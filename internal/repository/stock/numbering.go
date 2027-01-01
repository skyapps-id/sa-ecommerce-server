package stock

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
)

// Numbering issues document numbers (SA-POS RFC-003 Bagian 3).
type Numbering struct{}

var _ repository.NumberingRepository = (*Numbering)(nil)

func NewNumbering() *Numbering { return &Numbering{} }

func (n *Numbering) Config(ctx context.Context, tx *gorm.DB, docType entity.DocType) (*entity.NumberConfig, error) {
	return n.config(ctx, tx, docType, "SHARE")
}

func (n *Numbering) LockConfig(ctx context.Context, tx *gorm.DB, docType entity.DocType) (*entity.NumberConfig, error) {
	return n.config(ctx, tx, docType, "UPDATE")
}

func (n *Numbering) config(ctx context.Context, tx *gorm.DB, docType entity.DocType, strength string) (*entity.NumberConfig, error) {
	var m model.NumberConfig
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: strength}).
		Where("doc_type = ?", string(docType)).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (n *Numbering) Next(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string, start, increment int) (int, error) {
	var last int
	err := tx.WithContext(ctx).Raw(`
INSERT INTO document_sequences (doc_type, period_key, last_number) VALUES (?, ?, ?)
ON CONFLICT (doc_type, period_key)
DO UPDATE SET last_number = document_sequences.last_number + ?, updated_at = now()
RETURNING last_number`, string(docType), periodKey, start, increment).Scan(&last).Error
	return last, err
}

func (n *Numbering) Configs(ctx context.Context, tx *gorm.DB) (map[entity.DocType]entity.NumberConfig, error) {
	var rows []model.NumberConfig
	if err := tx.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[entity.DocType]entity.NumberConfig, len(rows))
	for i := range rows {
		c := rows[i].ToEntity()
		out[c.DocType] = *c
	}
	return out, nil
}

func (n *Numbering) SaveConfig(ctx context.Context, tx *gorm.DB, c *entity.NumberConfig) error {
	return tx.WithContext(ctx).Model(&model.NumberConfig{}).Where("doc_type = ?", string(c.DocType)).
		Updates(map[string]any{"prefix": c.Prefix, "format": c.Format, "padding": c.Padding,
			"start_number": c.StartNumber, "increment_by": c.IncrementBy, "reset_period": c.ResetPeriod,
			"updated_at": gorm.Expr("now()")}).Error
}

func (n *Numbering) Last(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string) (*int, error) {
	var last []int
	err := tx.WithContext(ctx).Raw(`SELECT last_number FROM document_sequences WHERE doc_type = ? AND period_key = ?`,
		string(docType), periodKey).Scan(&last).Error
	if err != nil || len(last) == 0 {
		return nil, err
	}
	return &last[0], nil
}

func (n *Numbering) SetLast(ctx context.Context, tx *gorm.DB, docType entity.DocType, periodKey string, last int) error {
	return tx.WithContext(ctx).Exec(`
UPDATE document_sequences SET last_number = ?, updated_at = now() WHERE doc_type = ? AND period_key = ?`,
		last, string(docType), periodKey).Error
}

// numberedTables is where each document type keeps its numbers.
var numberedTables = map[entity.DocType]string{
	entity.DocStockAdjustment:    "stock_adjustments",
	entity.DocStockOpname:        "stock_opnames",
	entity.DocStockTransfer:      "stock_transfers",
	entity.DocPurchase:           "purchases",
	entity.DocPurchaseReturn:     "purchase_returns",
	entity.DocSupplierPayment:    "supplier_payments",
	entity.DocCashTx:             "cash_transactions",
	entity.DocClearingSettlement: "clearing_settlements",
	entity.DocBankReconciliation: "bank_reconciliations",
	entity.DocSalesInvoice:       "invoices",
	entity.DocJournal:            "ledger_journals",
	entity.DocDeliveryTrip:       "delivery_trips",
	entity.DocStoreSale:          "store_sales",
	entity.DocStoreSaleReturn:    "store_sale_returns",
	entity.DocReceivablePayment:  "receivable_payments",
}

func (n *Numbering) HighestUsed(ctx context.Context, tx *gorm.DB, c *entity.NumberConfig, day time.Time) (int, error) {
	table, column, pattern := numberedTables[c.DocType], "number", c.Pattern(day)
	if c.DocType == entity.DocSupplier {
		// Supplier codes may be typed by hand and are unique in any case.
		table, column, pattern = "suppliers", "code", "(?i)"+pattern
	}
	var high int
	// Runs only when the owner saves a format, never while numbering.
	err := tx.WithContext(ctx).Raw("SELECT COALESCE(MAX(substring("+column+" FROM ?)::int), 0) FROM "+table+" WHERE "+column+" ~ ?",
		pattern, pattern).Scan(&high).Error
	return high, err
}
