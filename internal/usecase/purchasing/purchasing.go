// Package purchasing is RFC 0011, ported from SA-POS: suppliers, purchases
// that receive stock at their computed cost, supplier payments against debt,
// and purchase returns. Money moves through the cash engine (RFC 0012).
package purchasing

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
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/usecase/stockengine"
)

var _ usecase.PurchasingUsecase = (*Usecase)(nil)

type Deps struct {
	Repo      repository.PurchasingRepository
	Cash      repository.CashRepository
	Stock     repository.StockRepository
	Inventory repository.InventoryRepository
	Settings  repository.SettingsRepository
	Engine    *stockengine.Engine
	CashBook  *cashengine.Engine
	Numbers   *numbering.Numbering
	Journals  usecase.JournalPosting
	TM        usecase.TransactionManager
}

type Usecase struct {
	Deps
}

func NewUsecase(d Deps) *Usecase { return &Usecase{Deps: d} }

const (
	maxLines    = 500
	maxNotesLen = 500
	defLimit    = 20
	maxLimit    = 100
)

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func errNotFound() error { return apperror.New(apperror.DocumentNotFound, "document not found") }

func errNotDraft() error {
	return apperror.New(apperror.DocumentNotDraft, "only drafts can be changed")
}

func errNotPosted() error {
	return apperror.New(apperror.DocumentNotPosted, "only posted documents can be voided")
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

func text(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", invalid(field, fmt.Sprintf("at most %d characters", max))
	}
	return s, nil
}

func pageOf(page, limit *int) {
	if *page < 1 {
		*page = 1
	}
	if *limit < 1 || *limit > maxLimit {
		*limit = defLimit
	}
}

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// businessDate defaults a document date to today; a date in the future is refused.
func businessDate(d *time.Time) (time.Time, error) {
	today := clock.Today()
	if d == nil {
		return today, nil
	}
	if day(*d).After(today) {
		return time.Time{}, invalid("business_date", "cannot be in the future")
	}
	return day(*d), nil
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// --- Tax settings -----------------------------------------------------------------

func (u *Usecase) TaxSettings(ctx context.Context) (entity.TaxSettings, error) {
	s := entity.DefaultTaxSettings()
	if _, err := u.Settings.Get(ctx, entity.SettingTax, &s); err != nil {
		return s, internal(ctx, "failed to read tax settings", err)
	}
	return s, nil
}

func (u *Usecase) SaveTaxSettings(ctx context.Context, in entity.TaxSettings) (entity.TaxSettings, error) {
	r := in.PurchaseTaxRate
	if r.IsNegative() || r.GreaterThan(hundred) || !r.Equal(r.Truncate(2)) {
		return in, invalid("purchase_tax_rate", "between 0 and 100, at most 2 decimals")
	}
	if err := u.Settings.Put(ctx, entity.SettingTax, in); err != nil {
		return in, internal(ctx, "failed to save tax settings", err)
	}
	return in, nil
}

// --- Suppliers ----------------------------------------------------------------------

func supplierNotFound() error { return apperror.New(apperror.SupplierNotFound, "supplier not found") }

func (u *Usecase) ListSuppliers(ctx context.Context, f entity.SupplierFilter) (*entity.SupplierList, error) {
	pageOf(&f.Page, &f.Limit)
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.ListSuppliers(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list suppliers", err)
	}
	return out, nil
}

func (u *Usecase) GetSupplier(ctx context.Context, id string) (*entity.Supplier, error) {
	if !validID(id) {
		return nil, supplierNotFound()
	}
	return u.supplier(ctx, nil, id)
}

func (u *Usecase) supplier(ctx context.Context, tx *gorm.DB, id string) (*entity.Supplier, error) {
	s, err := u.Repo.GetSupplier(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, supplierNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read supplier", err)
	}
	return s, nil
}

func cleanSupplier(in entity.Supplier) (entity.Supplier, error) {
	var err error
	out := entity.Supplier{PaymentTermDays: in.PaymentTermDays, IsActive: true}
	fields := []struct {
		dst   *string
		src   string
		field string
		max   int
	}{
		{&out.Code, strings.ToUpper(in.Code), "code", 30},
		{&out.Name, in.Name, "name", 128},
		{&out.ContactName, in.ContactName, "contact_name", 100},
		{&out.Phone, in.Phone, "phone", 30},
		{&out.Email, in.Email, "email", 254},
		{&out.Address, in.Address, "address", 500},
		{&out.TaxID, in.TaxID, "tax_id", 30},
		{&out.BankName, in.BankName, "bank_name", 100},
		{&out.BankAccountNo, in.BankAccountNo, "bank_account_no", 50},
		{&out.BankAccountName, in.BankAccountName, "bank_account_name", 100},
		{&out.Notes, in.Notes, "notes", maxNotesLen},
	}
	for _, f := range fields {
		if *f.dst, err = text(f.field, f.src, f.max); err != nil {
			return out, err
		}
	}
	if out.Name == "" {
		return out, invalid("name", "required")
	}
	if out.PaymentTermDays < 0 || out.PaymentTermDays > 365 {
		return out, invalid("payment_term_days", "between 0 and 365")
	}
	return out, nil
}

func (u *Usecase) SaveSupplier(ctx context.Context, id string, in entity.Supplier) (*entity.Supplier, error) {
	if id != "" && !validID(id) {
		return nil, supplierNotFound()
	}
	s, err := cleanSupplier(in)
	if err != nil {
		return nil, err
	}
	s.ID = id
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error { return u.saveSupplierTx(ctx, tx, &s) }); err != nil {
		return nil, err
	}
	return u.supplier(ctx, nil, s.ID)
}

// saveSupplierTx writes a cleaned supplier in the caller's transaction; without
// an id it is a new one.
func (u *Usecase) saveSupplierTx(ctx context.Context, tx *gorm.DB, s *entity.Supplier) error {
	var err error
	if s.ID == "" {
		if s.Code == "" {
			if s.Code, err = u.Numbers.Next(ctx, tx, entity.DocSupplier, clock.Today()); err != nil {
				return internal(ctx, "failed to number supplier", err)
			}
		}
		s.ID = uuid.NewString()
		err = u.Repo.CreateSupplier(ctx, tx, s)
	} else {
		cur, gerr := u.supplier(ctx, tx, s.ID)
		if gerr != nil {
			return gerr
		}
		if s.Code == "" {
			s.Code = cur.Code
		}
		err = u.Repo.UpdateSupplier(ctx, tx, s)
	}
	if isUnique(err) {
		return apperror.New(apperror.SupplierCodeTaken, "another supplier has this code").
			WithDetails(map[string]string{"code": "taken"})
	}
	if err != nil {
		return internal(ctx, "failed to save supplier", err)
	}
	return nil
}

func (u *Usecase) SetSupplierActive(ctx context.Context, id string, active bool) (*entity.Supplier, error) {
	if !validID(id) {
		return nil, supplierNotFound()
	}
	if _, err := u.supplier(ctx, nil, id); err != nil {
		return nil, err
	}
	if err := u.Repo.SetSupplierActive(ctx, nil, id, active); err != nil {
		return nil, internal(ctx, "failed to save supplier", err)
	}
	return u.supplier(ctx, nil, id)
}

// DeleteSupplier removes a supplier never used; a used one can only be switched off.
func (u *Usecase) DeleteSupplier(ctx context.Context, id string) error {
	if !validID(id) {
		return supplierNotFound()
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.supplier(ctx, tx, id); err != nil {
			return err
		}
		used, err := u.Repo.SupplierUsed(ctx, tx, id)
		if err != nil {
			return internal(ctx, "failed to check supplier", err)
		}
		if used {
			return apperror.New(apperror.SupplierInUse, "the supplier has documents; switch it off instead")
		}
		if err := u.Repo.DeleteSupplier(ctx, tx, id); err != nil {
			return internal(ctx, "failed to delete supplier", err)
		}
		return nil
	})
}

// activeSupplier requires an existing, active supplier for a new document.
func (u *Usecase) activeSupplier(ctx context.Context, tx *gorm.DB, id string) (*entity.Supplier, error) {
	if !validID(id) {
		return nil, invalid("supplier_id", "unknown supplier")
	}
	s, err := u.supplier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !s.IsActive {
		return nil, apperror.New(apperror.SupplierInactive, "the supplier is switched off").
			WithDetails(map[string]string{"supplier": s.Name})
	}
	return s, nil
}

// activeAccount requires an existing, active cash account.
func (u *Usecase) activeAccount(ctx context.Context, tx *gorm.DB, id *string, field string) (*entity.CashAccount, error) {
	if id == nil || !validID(*id) {
		return nil, invalid(field, "required")
	}
	a, err := u.Cash.GetAccount(ctx, tx, *id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalid(field, "unknown account")
	}
	if err != nil {
		return nil, internal(ctx, "failed to read cash account", err)
	}
	if !a.IsActive {
		return nil, apperror.New(apperror.CashAccountInactive, "the cash account is switched off").
			WithDetails(map[string]string{field: a.Name})
	}
	return a, nil
}

// checkWarehouse requires an existing, active warehouse.
func (u *Usecase) checkWarehouse(ctx context.Context, tx *gorm.DB, id string) error {
	if !validID(id) {
		return invalid("warehouse_id", "required")
	}
	w, err := u.Inventory.UseWarehouse(ctx, tx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return invalid("warehouse_id", "not found")
	}
	if err != nil {
		return internal(ctx, "failed to read warehouse", err)
	}
	if !w.IsActive {
		return apperror.New(apperror.WarehouseInactive, "the warehouse is switched off").
			WithDetails(map[string]string{"warehouse_id": id})
	}
	return nil
}

// unitOf resolves a line's unit (default: the base unit) and checks the qty.
func (u *Usecase) unitOf(ctx context.Context, tx *gorm.DB, field, variantID, unitID string, qtys ...decimal.Decimal) (repository.VariantStockInfo, string, decimal.Decimal, error) {
	var none repository.VariantStockInfo
	if !validID(variantID) {
		return none, "", decimal.Zero, invalid(field+".variant_id", "required")
	}
	infos, err := u.Stock.VariantInfo(ctx, tx, []string{variantID})
	if err != nil {
		return none, "", decimal.Zero, internal(ctx, "failed to read variant", err)
	}
	info, ok := infos[variantID]
	if !ok {
		return none, "", decimal.Zero, apperror.New(apperror.VariantNotFound, "variant not found").
			WithDetails(map[string]string{field + ".variant_id": variantID})
	}
	if unitID == "" {
		unitID = info.BaseUnitID
	}
	if !validID(unitID) {
		return none, "", decimal.Zero, invalid(field+".unit_id", "unknown unit")
	}
	factor, allowDecimal, ok, err := u.Stock.UnitFactor(ctx, tx, variantID, unitID)
	if err != nil {
		return none, "", decimal.Zero, internal(ctx, "failed to read unit", err)
	}
	if !ok {
		return none, "", decimal.Zero, invalid(field+".unit_id", "the variant is not counted in this unit")
	}
	for i, q := range qtys {
		name := ".qty"
		if i > 0 {
			name = ".bonus_qty"
		}
		if q.IsNegative() || (i == 0 && q.IsZero()) || !q.Equal(q.Truncate(3)) ||
			(!allowDecimal && !q.Equal(q.Truncate(0))) || q.GreaterThan(decimal.NewFromInt(1_000_000)) {
			return none, "", decimal.Zero, invalid(field+name, "above 0 (bonus may be 0), whole unless the unit allows decimals")
		}
	}
	return info, unitID, factor, nil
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
