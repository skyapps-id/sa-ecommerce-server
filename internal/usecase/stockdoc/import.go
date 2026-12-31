package stockdoc

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/usecase/importer"
	"sa-ecommerce/server/internal/utils"
)

// Importing stock documents (RFC 0024 §5). A document is all or nothing: one
// bad line and no draft is made.

const maxCountSheet = csvfile.MaxRows

var errPreview = errors.New("preview")

// importReasons are the words a file may use for a reason, beside the codes.
var importReasons = map[string]entity.AdjustmentReason{
	"":     entity.ReasonOpening,
	"awal": entity.ReasonOpening, "stok awal": entity.ReasonOpening,
	"ditemukan": entity.ReasonFound, "masuk": entity.ReasonFound, "barang ditemukan": entity.ReasonFound,
	"hilang": entity.ReasonLoss, "rusak": entity.ReasonDamage, "dibuang": entity.ReasonScrap, "kedaluwarsa": entity.ReasonExpiry,
	"kadaluarsa": entity.ReasonExpiry,
}

func (u *Usecase) AdjustmentImportTemplate() entity.ImportTemplate {
	return entity.ImportTemplate{
		Columns: importer.Cols("sku*", "qty*", "unit", "reason", "unit_cost", "batch_code", "expiry_date", "notes"),
		Rows: [][]string{
			{"KOPI-250", "20", "PCS", "opening", "30000", "", "", ""},
			{"SUSU-1L", "6", "PCS", "opening", "14000", "B-001", "2027-06-30", ""},
			{"KAOS-HTM-M", "2", "PCS", "damage", "", "", "", "Sobek"},
		},
	}
}

// OpnameImportTemplate is the count sheet of an opname, its items without a
// quantity; without an id it is an example.
func (u *Usecase) OpnameImportTemplate(ctx context.Context, id string) (entity.ImportTemplate, error) {
	t := entity.ImportTemplate{Columns: importer.Cols("sku*", "name", "qty*", "unit", "batch_code", "expiry_date")}
	if id == "" {
		t.Rows = [][]string{
			{"KOPI-250", "Kopi Bubuk 250 g", "18", "PCS", "", ""},
			{"SUSU-1L", "Susu UHT 1 L", "6", "PCS", "B-001", "2027-06-30"},
		}
		return t, nil
	}
	o, err := u.GetOpname(ctx, id)
	if err != nil {
		return t, err
	}
	items, err := u.docs.OpnameItems(ctx, o, "", true, maxCountSheet)
	if err != nil {
		return t, internal(ctx, "failed to list items", err)
	}
	for _, x := range items {
		name := x.ProductName
		if x.VariantLabel != "" {
			name += " · " + x.VariantLabel
		}
		t.Rows = append(t.Rows, []string{x.SKU, name, "", x.UnitCode, "", ""})
	}
	return t, nil
}

var lineColumns = map[string]string{"variant_id": "sku", "unit_id": "unit", "batch_id": "batch_code"}

// stockFile is a file with its items and units looked up.
type stockFile struct {
	*csvfile.File
	items map[string]entity.StockItem
	units map[string]string
	rows  []entity.ImportRow
}

func (u *Usecase) openFile(ctx context.Context, tx *gorm.DB, f *csvfile.File) (*stockFile, error) {
	codes := make([]string, 0, len(f.Rows))
	for _, r := range f.Rows {
		if c := r.Get("sku"); c != "" {
			codes = append(codes, c)
		}
	}
	items, err := u.docs.ItemsByCode(ctx, tx, codes)
	if err != nil {
		return nil, internal(ctx, "failed to read products", err)
	}
	units, err := u.inventory.Units(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list units", err)
	}
	s := &stockFile{File: f, items: items, units: map[string]string{}, rows: make([]entity.ImportRow, len(f.Rows))}
	for _, x := range units {
		s.units[strings.ToUpper(x.Code)] = x.ID
	}
	for i, r := range f.Rows {
		item := items[r.Get("sku")]
		name := item.Name
		if name == "" {
			name = r.Get("name")
		}
		s.rows[i] = entity.ImportRow{Line: r.Line, Code: r.Get("sku"), Name: name, Status: entity.ImportNew, Values: map[string]string{}}
		for _, c := range []string{"unit", "batch_code"} {
			if v := r.Get(c); v != "" {
				s.rows[i].Values[c] = v
			}
		}
	}
	return s, nil
}

// line reads what both documents have: item, unit, quantity and batch. The
// quantity may be negative.
func (s *stockFile) line(i int) (*entity.StockLineInput, error) {
	r, values := s.Rows[i], s.rows[i].Values
	if err := importer.Check(r); err != nil {
		return nil, err
	}
	if r.Get("sku") == "" {
		return nil, importer.Bad("sku", csvfile.Required)
	}
	item, ok := s.items[r.Get("sku")]
	if !ok {
		return nil, importer.Bad("sku", csvfile.NotFound)
	}
	l := &entity.StockLineInput{VariantID: item.VariantID, BatchCode: r.Get("batch_code"), Notes: r.Get("notes")}
	if v := r.Get("unit"); v != "" {
		if l.UnitID, ok = s.units[strings.ToUpper(v)]; !ok {
			return nil, importer.Bad("unit", csvfile.NotFound)
		}
	}
	if r.Get("qty") == "" {
		return nil, importer.Bad("qty", csvfile.Required)
	}
	qty, reason := csvfile.Quantity(r.Get("qty"))
	if reason != "" {
		return nil, importer.Bad("qty", reason)
	}
	l.Qty = qty
	values["qty"] = qty.String()
	if v := r.Get("expiry_date"); v != "" {
		d, reason := csvfile.Date(v)
		if reason != "" {
			return nil, importer.Bad("expiry_date", reason)
		}
		l.ExpiryDate = &d
		values["expiry_date"] = d.Format("2006-01-02")
	}
	return l, nil
}

// each checks every line with do and marks those that fail.
func (s *stockFile) each(do func(i int) error) error {
	for i := range s.Rows {
		err := do(i)
		if importer.Unexpected(err) {
			return err
		}
		if err != nil {
			s.rows[i].Status = entity.ImportError
			s.rows[i].Column, s.rows[i].Reason = importer.Explain(err, lineColumns)
		}
	}
	return nil
}

func (s *stockFile) result(known []string) *entity.ImportResult {
	res := &entity.ImportResult{Ignored: s.Unknown(known)}
	for _, row := range s.rows {
		if row.Status == "" {
			res.Blank++
			continue
		}
		res.Add(row)
	}
	return res
}

// ImportAdjustment turns a file into one draft adjustment. in has the
// warehouse, date and notes.
func (u *Usecase) ImportAdjustment(ctx context.Context, actor string, in entity.AdjustmentInput, data []byte, commit bool) (*entity.ImportResult, error) {
	f, err := csvfile.Read(data, "sku", "qty")
	if err != nil {
		return nil, err
	}
	if len(f.Rows) > maxLines {
		return nil, csvfile.Invalid("too_many_rows", "max", strconv.Itoa(maxLines))
	}
	day, err := businessDate(in.BusinessDate)
	if err != nil {
		return nil, err
	}
	n, err := notes(in.Notes)
	if err != nil {
		return nil, err
	}
	var res *entity.ImportResult
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if _, err := u.checkWarehouse(ctx, tx, in.WarehouseID, "warehouse_id"); err != nil {
			return err
		}
		s, err := u.openFile(ctx, tx, f)
		if err != nil {
			return err
		}
		a := &entity.StockAdjustment{WarehouseID: in.WarehouseID, BusinessDate: day, Status: entity.DocDraft, Notes: n,
			CreatedBy: actorPtr(actor)}
		if err := s.each(func(i int) error {
			l, err := s.line(i)
			if err != nil {
				return err
			}
			if l.Qty.IsZero() {
				return importer.Bad("qty", csvfile.Wrong)
			}
			word := strings.ToLower(f.Rows[i].Get("reason"))
			reason, ok := importReasons[word]
			if !ok {
				reason = entity.AdjustmentReason(word)
			}
			l.Reason = reason
			if l.Qty.IsNegative() {
				// "-1, damage" says the same as "1, damage"; "-1, opening" makes no sense.
				if reason.Positive() {
					return importer.Bad("qty", csvfile.Wrong)
				}
				l.Qty = l.Qty.Neg()
			}
			s.rows[i].Values["reason"] = string(reason)
			if v := f.Rows[i].Get("unit_cost"); v != "" {
				cost, why := csvfile.Money(v)
				if why != "" {
					return importer.Bad("unit_cost", why)
				}
				l.UnitCost = &cost
				s.rows[i].Values["unit_cost"] = cost.String()
			}
			line, err := u.adjustmentLine(ctx, tx, i, l, day)
			if err != nil {
				return err
			}
			if !reason.Positive() {
				s.rows[i].Values["qty"] = l.Qty.Neg().String()
			}
			a.Lines = append(a.Lines, *line)
			return nil
		}); err != nil {
			return err
		}
		res = s.result(importer.Columns(u.AdjustmentImportTemplate()))
		if !commit || res.Failed > 0 {
			return errPreview
		}
		a.ID = utils.NewID()
		if err := u.docs.SaveAdjustment(ctx, tx, a, true); err != nil {
			return internal(ctx, "failed to save adjustment", err)
		}
		res.Saved, res.DocumentID = true, a.ID
		return nil
	})
	if err != nil && !errors.Is(err, errPreview) {
		return nil, err
	}
	return res, nil
}

// ImportOpname records the counts of a file in the draft id, or in a new one
// made from in. Lines without a quantity were not counted and are left out;
// the system quantity is taken now, as when counting by hand.
func (u *Usecase) ImportOpname(ctx context.Context, actor, id string, in entity.OpnameInput, data []byte, commit bool) (*entity.ImportResult, error) {
	if id != "" && !validID(id) {
		return nil, errNotFound()
	}
	f, err := csvfile.Read(data, "sku", "qty")
	if err != nil {
		return nil, err
	}
	var res *entity.ImportResult
	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		var o *entity.StockOpname
		if id != "" {
			if o, err = u.lockOpname(ctx, tx, id); err != nil {
				return err
			}
		} else {
			in.Scope = entity.ScopeItems
			if o, err = newOpname(actor, in); err != nil {
				return err
			}
			if err := u.createOpname(ctx, tx, o); err != nil {
				return err
			}
		}
		s, err := u.openFile(ctx, tx, f)
		if err != nil {
			return err
		}
		counted, before := map[string]bool{}, map[string]bool{}
		for _, l := range o.Lines {
			before[cellKey(l)] = true
		}
		if err := s.each(func(i int) error {
			r := f.Rows[i]
			if r.Get("qty") == "" && r.Get("sku") != "" {
				s.rows[i].Status = ""
				return nil
			}
			l, err := s.line(i)
			if err != nil {
				return err
			}
			if l.Qty.IsNegative() {
				return importer.Bad("qty", csvfile.Wrong)
			}
			if o.Scope == entity.ScopeCategory && o.CategoryID != nil && s.items[r.Get("sku")].CategoryID != *o.CategoryID {
				return importer.Bad("sku", "out_of_scope")
			}
			// Two shelves of one item would replace each other.
			cell := l.VariantID + "\x00" + strings.ToLower(l.BatchCode)
			if counted[cell] {
				return importer.Bad("sku", csvfile.Duplicate)
			}
			line, err := u.countLine(ctx, tx, actor, o, i, l)
			if err != nil {
				return err
			}
			counted[cell] = true
			if before[cellKey(*line)] {
				s.rows[i].Status = entity.ImportUpdate
			}
			s.rows[i].Values["system"] = line.SystemQty.String()
			s.rows[i].Values["diff"] = line.Diff().String()
			return nil
		}); err != nil {
			return err
		}
		res = s.result([]string{"sku", "name", "qty", "unit", "batch_code", "expiry_date"})
		if !commit || res.Failed > 0 || len(res.Rows) == 0 {
			return errPreview
		}
		res.Saved, res.DocumentID = true, o.ID
		return nil
	})
	if err != nil && !errors.Is(err, errPreview) {
		return nil, err
	}
	return res, nil
}

func cellKey(l entity.OpnameLine) string {
	if l.BatchID == nil {
		return l.VariantID
	}
	return l.VariantID + *l.BatchID
}
