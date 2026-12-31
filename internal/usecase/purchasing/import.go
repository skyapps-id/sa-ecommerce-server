package purchasing

import (
	"context"
	"errors"
	"net/mail"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/usecase/importer"
)

func (u *Usecase) SupplierImportTemplate() entity.ImportTemplate {
	return entity.ImportTemplate{
		Columns: importer.Cols("code", "name*", "contact_name", "phone", "email", "address", "tax_id", "payment_term_days",
			"bank_name", "bank_account_no", "bank_account_name", "notes"),
		Rows: [][]string{
			{"SUP-KOPI", "CV Kopi Nusantara", "Rina", "0812-0000-0001", "sales@example.com", "Jl. Contoh No. 1, Bandung", "", "30",
				"BCA", "000-111-2222", "CV Kopi Nusantara", ""},
			{"", "Toko Plastik Jaya", "", "", "", "", "", "0", "", "", "", "Kode kosong diisi otomatis"},
		},
	}
}

// ImportSuppliers adds suppliers and changes those whose code exists. Empty
// cells leave a supplier as it is; a new one without a code is numbered.
func (u *Usecase) ImportSuppliers(ctx context.Context, data []byte, commit bool) (*entity.ImportResult, error) {
	f, err := csvfile.Read(data, "name")
	if err != nil {
		return nil, err
	}
	res := &entity.ImportResult{Ignored: f.Unknown(importer.Columns(u.SupplierImportTemplate())), Saved: commit}
	rows := make([]entity.ImportRow, len(f.Rows))
	seen := map[string]bool{}
	err = importer.Run(ctx, u.TM, commit, len(f.Rows), func(tx *gorm.DB, i int) error {
		r, row := f.Rows[i], &rows[i]
		*row = entity.ImportRow{Line: r.Line, Code: strings.ToUpper(r.Get("code")), Name: r.Get("name"),
			Values: map[string]string{"phone": r.Get("phone"), "payment_term_days": r.Get("payment_term_days")}}
		s, err := u.importSupplier(ctx, tx, r)
		if err != nil {
			return err
		}
		if s.Code != "" && seen[s.Code] {
			return importer.Bad("code", csvfile.Duplicate)
		}
		row.Status = entity.ImportUpdate
		if s.ID == "" {
			row.Status = entity.ImportNew
			if s.Code == "" && !commit {
				// A preview takes no number: that would hold up everyone else.
				s.Code = uuid.NewString()
			}
		}
		if err := u.saveSupplierTx(ctx, tx, s); err != nil {
			return err
		}
		if row.Code != "" || commit {
			row.Code = s.Code
		}
		seen[s.Code] = true
		return nil
	}, func(i int, err error) {
		r := f.Rows[i]
		rows[i].Line, rows[i].Code, rows[i].Name = r.Line, strings.ToUpper(r.Get("code")), r.Get("name")
		rows[i].Status = entity.ImportError
		rows[i].Column, rows[i].Reason = importer.Explain(err, nil)
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		res.Add(row)
	}
	return res, nil
}

// importSupplier reads a line over the supplier with its code, if there is one.
func (u *Usecase) importSupplier(ctx context.Context, tx *gorm.DB, r csvfile.Row) (*entity.Supplier, error) {
	if err := importer.Check(r); err != nil {
		return nil, err
	}
	in := entity.Supplier{}
	name := r.Get("name")
	if name == "" {
		return nil, importer.Bad("name", csvfile.Required)
	}
	if code := r.Get("code"); code != "" {
		cur, err := u.Repo.SupplierByCode(ctx, tx, code)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, internal(ctx, "failed to read supplier", err)
		}
		if cur != nil {
			in = *cur
		}
		in.Code = code
	} else {
		// Importing the same file twice must not make everyone twice.
		taken, err := u.Repo.SupplierNameTaken(ctx, tx, name)
		if err != nil {
			return nil, internal(ctx, "failed to read supplier", err)
		}
		if taken {
			return nil, importer.Bad("code", "name_exists")
		}
	}
	in.Name = name
	for column, dst := range map[string]*string{
		"contact_name": &in.ContactName, "phone": &in.Phone, "email": &in.Email, "address": &in.Address, "tax_id": &in.TaxID,
		"bank_name": &in.BankName, "bank_account_no": &in.BankAccountNo, "bank_account_name": &in.BankAccountName, "notes": &in.Notes,
	} {
		if v := r.Get(column); v != "" {
			*dst = v
		}
	}
	if v := r.Get("payment_term_days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, importer.Bad("payment_term_days", csvfile.NotNumber)
		}
		in.PaymentTermDays = n
	}
	if in.Email != "" {
		if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
			return nil, importer.Bad("email", csvfile.Wrong)
		}
	}
	s, err := cleanSupplier(in)
	if err != nil {
		return nil, err
	}
	s.ID = in.ID
	return &s, nil
}
