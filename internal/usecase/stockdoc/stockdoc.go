// Package stockdoc keeps the stock documents of RFC 0010 §9 (adjustment,
// stock count, transfer), ported from SA-POS: draft → posted / cancelled,
// numbered when posted, posted through the stock engine.
package stockdoc

import (
	"context"
	"errors"
	"fmt"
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
	"sa-ecommerce/server/internal/usecase/stockengine"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.StockDocUsecase = (*Usecase)(nil)

type Usecase struct {
	docs      repository.StockDocRepository
	stock     repository.StockRepository
	inventory repository.InventoryRepository
	engine    *stockengine.Engine
	numbers   *numbering.Numbering
	journals  usecase.JournalPosting
	tm        usecase.TransactionManager
}

func NewUsecase(
	docs repository.StockDocRepository,
	stock repository.StockRepository,
	inventory repository.InventoryRepository,
	engine *stockengine.Engine,
	numbers *numbering.Numbering,
	journals usecase.JournalPosting,
	tm usecase.TransactionManager,
) *Usecase {
	return &Usecase{docs: docs, stock: stock, inventory: inventory, engine: engine, numbers: numbers,
		journals: journals, tm: tm}
}

const (
	maxLines    = 500
	maxNotesLen = 500
	defLimit    = 20
	maxLimit    = 100
)

func errNotFound() error { return apperror.New(apperror.DocumentNotFound, "document not found") }

func errNotDraft() error {
	return apperror.New(apperror.DocumentNotDraft, "only drafts can be changed")
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func actorPtr(actor string) *string {
	if actor == "" {
		return nil
	}
	return &actor
}

func notes(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxNotesLen {
		return "", invalid("notes", "at most 500 characters")
	}
	return s, nil
}

func paging(f *entity.StockDocFilter) error {
	for _, s := range f.Statuses {
		if !s.Valid() {
			return invalid("status", "draft, posted or cancelled")
		}
	}
	if f.WarehouseID != "" && !validID(f.WarehouseID) {
		return invalid("warehouse_id", "unknown warehouse")
	}
	f.Search = strings.TrimSpace(f.Search)
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Limit < 1 || f.Limit > maxLimit {
		f.Limit = defLimit
	}
	return nil
}

// businessDate defaults a document date to today; a date in the future is refused.
func businessDate(d *time.Time) (time.Time, error) {
	today := clock.Today()
	if d == nil {
		return today, nil
	}
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	if day.After(today) {
		return time.Time{}, invalid("business_date", "cannot be in the future")
	}
	return day, nil
}

// checkWarehouse requires an existing, active warehouse.
func (u *Usecase) checkWarehouse(ctx context.Context, tx *gorm.DB, id, field string) (*entity.Warehouse, error) {
	if !validID(id) {
		return nil, invalid(field, "required")
	}
	w, err := u.inventory.UseWarehouse(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalid(field, "not found")
	}
	if err != nil {
		return nil, internal(ctx, "failed to read warehouse", err)
	}
	if !w.IsActive {
		return nil, apperror.New(apperror.WarehouseInactive, "the warehouse is switched off").
			WithDetails(map[string]string{field: id})
	}
	return w, nil
}

func (u *Usecase) ref(actor, docType, id, number string, day time.Time) stockengine.Ref {
	return stockengine.Ref{Type: docType, ID: id, Number: number, OccurredAt: clock.Now(), BusinessDate: day,
		UserID: actorPtr(actor)}
}

type resolvedLine struct {
	VariantID string
	UnitID    string
	Factor    decimal.Decimal
	BatchID   *string
	Info      repository.VariantStockInfo
}

// resolveLine checks the variant, unit and batch of line i. newBatch allows
// creating a batch from code + expiry (incoming stock only); a zero quantity
// passes only when allowZero (a stock count of nothing).
func (u *Usecase) resolveLine(ctx context.Context, tx *gorm.DB, i int, in *entity.StockLineInput, day time.Time, newBatch, allowZero bool) (*resolvedLine, error) {
	field := fmt.Sprintf("lines[%d]", i)
	if !validID(in.VariantID) {
		return nil, invalid(field+".variant_id", "required")
	}
	infos, err := u.stock.VariantInfo(ctx, tx, []string{in.VariantID})
	if err != nil {
		return nil, internal(ctx, "failed to read variant", err)
	}
	info, ok := infos[in.VariantID]
	if !ok {
		return nil, apperror.New(apperror.VariantNotFound, "variant not found").
			WithDetails(map[string]string{field + ".variant_id": in.VariantID})
	}
	unitID := in.UnitID
	if unitID == "" {
		unitID = info.BaseUnitID
	}
	if !validID(unitID) {
		return nil, invalid(field+".unit_id", "unknown unit")
	}
	factor, allowDecimal, ok, err := u.stock.UnitFactor(ctx, tx, in.VariantID, unitID)
	if err != nil {
		return nil, internal(ctx, "failed to read unit", err)
	}
	if !ok {
		return nil, invalid(field+".unit_id", "the variant is not counted in this unit")
	}
	q := in.Qty.Abs()
	if (q.IsZero() && !allowZero) || !q.Equal(q.Truncate(3)) || (!allowDecimal && !q.Equal(q.Truncate(0))) {
		return nil, invalid(field+".qty", "must be above 0, whole unless the unit allows decimals")
	}
	if q.GreaterThan(decimal.NewFromInt(1_000_000)) {
		return nil, invalid(field+".qty", "at most 1000000")
	}
	res := &resolvedLine{VariantID: in.VariantID, UnitID: unitID, Factor: factor, Info: info}
	if !info.LotTracked {
		return res, nil
	}
	switch {
	case in.BatchID != nil && *in.BatchID != "":
		if !validID(*in.BatchID) {
			return nil, invalid(field+".batch_id", "unknown batch")
		}
		b, err := u.stock.GetBatch(ctx, tx, *in.BatchID)
		if err != nil || b.VariantID != in.VariantID {
			return nil, invalid(field+".batch_id", "unknown batch")
		}
		res.BatchID = &b.ID
	case strings.TrimSpace(in.BatchCode) != "":
		code := strings.TrimSpace(in.BatchCode)
		if utf8.RuneCountInString(code) > 64 {
			return nil, invalid(field+".batch_code", "at most 64 characters")
		}
		b, err := u.stock.FindBatchByCode(ctx, tx, in.VariantID, code)
		if err != nil {
			return nil, internal(ctx, "failed to read batch", err)
		}
		if b != nil {
			if in.ExpiryDate != nil && !sameDay(b.ExpiryDate, *in.ExpiryDate) {
				return nil, apperror.New(apperror.BatchExpiryMismatch, "this batch already has another expiry date").
					WithDetails(map[string]string{"batch": code, "expiry_date": b.ExpiryDate.Format("2006-01-02")})
			}
			res.BatchID = &b.ID
			break
		}
		if !newBatch {
			return nil, invalid(field+".batch_code", "unknown batch")
		}
		if in.ExpiryDate == nil {
			return nil, apperror.New(apperror.BatchRequired, "expiry date is required for a new batch").
				WithDetails(map[string]string{"sku": info.SKU})
		}
		exp := *in.ExpiryDate
		nb := &entity.Batch{ID: utils.NewID(), VariantID: in.VariantID, BatchCode: code,
			ExpiryDate: time.Date(exp.Year(), exp.Month(), exp.Day(), 0, 0, 0, 0, time.UTC), ReceivedDate: day}
		if err := u.stock.CreateBatch(ctx, tx, nb); err != nil {
			return nil, internal(ctx, "failed to create batch", err)
		}
		res.BatchID = &nb.ID
	case newBatch:
		return nil, apperror.New(apperror.BatchRequired, "batch and expiry date are required").
			WithDetails(map[string]string{"sku": info.SKU})
	}
	return res, nil
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func lineCount(n int) error {
	if n == 0 {
		return invalid("lines", "at least one line")
	}
	if n > maxLines {
		return invalid("lines", "at most 500 lines")
	}
	return nil
}

// isForeignKeyViolation detects a reference to a missing row (SQLSTATE 23503).
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
