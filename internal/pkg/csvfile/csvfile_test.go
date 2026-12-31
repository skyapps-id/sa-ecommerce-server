package csvfile

import (
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/pkg/apperror"
)

func TestReadTheWaysExcelSaves(t *testing.T) {
	for name, data := range map[string]string{
		"comma":     "Name,Price\nKopi,\"10,000\"\n",
		"semicolon": "\xef\xbb\xbfname;price\r\n\r\nKopi;10,000\r\n;\r\n",
		"tab":       "name\tprice\nKopi\t10,000\n",
	} {
		f, err := Read([]byte(data), "name", "price")
		if err != nil || len(f.Rows) != 1 {
			t.Fatalf("%s: %v %+v", name, err, f)
		}
		if r := f.Rows[0]; r.Get("name") != "Kopi" || r.Get("price") != "10,000" || r.Get("nope") != "" || r.TooLong {
			t.Errorf("%s: %+v", name, r)
		}
	}
	f, err := Read([]byte("name\nCaf\xe9\n"))
	if err != nil || f.Rows[0].Get("name") != "Café" {
		t.Errorf("windows-1252: %v %+v", err, f)
	}
	// Lines are those of the file, also below a text with a line break.
	f, _ = Read([]byte("name,x\n\"a\nb\",1\nc,2,3\n"))
	if f.Rows[1].Line != 4 || !f.Rows[1].TooLong || f.Rows[0].TooLong {
		t.Errorf("lines: %+v", f.Rows)
	}
	if got := f.Unknown([]string{"name"}); len(got) != 1 || got[0] != "x" {
		t.Errorf("unknown = %v", got)
	}
}

func TestReadRefuses(t *testing.T) {
	for data, want := range map[string]string{
		"":                  "empty",
		"name\n":            "empty",
		"PK\x03\x04rest":    "not_csv",
		"\x89PNG\x00\x00":   "not_csv",
		"price\n1\n":        "missing_column",
		"name,name\n1,2\n":  "duplicate_column",
		"name\n\"open\nx\n": "quote",
		"name\n" + strings.Repeat("a\n", MaxRows+1): "too_many_rows",
		strings.Repeat("a", MaxBytes+1):             "too_large",
	} {
		_, err := Read([]byte(data), "name")
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.BizCode != apperror.ImportInvalid || ae.Details["reason"] != want {
			t.Errorf("%.20q: %v, want %s", data, err, want)
		}
	}
}

func TestNumbers(t *testing.T) {
	for in, want := range map[string]string{
		"10000": "10000", "10.000": "10000", "Rp 10.000": "10000", "Rp. 1.250.000,00": "1250000", "10,000": "10000",
		"1,250,000.50": "1250000.5", "15500.5": "15500.5", "Rp10.000,-": "10000", "0": "0", "-5": "-5",
		"abc": NotNumber, "1.0.0": NotNumber, "1e5": NotNumber, "": NotNumber, "10.00.000": NotNumber,
	} {
		d, reason := Money(in)
		if reason == "" {
			reason = d.String()
		}
		if reason != want {
			t.Errorf("Money(%q) = %s, want %s", in, reason, want)
		}
	}
	for in, want := range map[string]string{
		"12": "12", "1,5": "1.5", "0.125": "0.125", "1.000": Ambiguous, "2,500": Ambiguous, "1.0": "1", "1.000.000": "1000000",
	} {
		d, reason := Quantity(in)
		if reason == "" {
			reason = d.String()
		}
		if reason != want {
			t.Errorf("Quantity(%q) = %s, want %s", in, reason, want)
		}
	}
}

func TestDatesAndDamage(t *testing.T) {
	for in, want := range map[string]string{"2027-06-30": "2027-06-30", "30/6/2027": "2027-06-30", "05/04/2027": "2027-04-05"} {
		if d, reason := Date(in); reason != "" || d.Format("2006-01-02") != want {
			t.Errorf("Date(%q) = %v %s", in, d, reason)
		}
	}
	for _, in := range []string{"12/31/2026", "31 Des", "30/6/27"} {
		if _, reason := Date(in); reason != NotDate {
			t.Errorf("Date(%q) passed", in)
		}
	}
	f, _ := Read([]byte("sku;barcode\nA;8,99887E+12\nB;8998866200011\n"))
	quoted, _ := Read([]byte("a,b,c\n'0812,'-A1,'Tis\n"))
	if r := quoted.Rows[0]; r.Get("a") != "0812" || r.Get("b") != "-A1" || r.Get("c") != "'Tis" {
		t.Errorf("apostrophes: %+v", r)
	}
	if f.Rows[0].Damaged() != "barcode" || f.Rows[1].Damaged() != "" {
		t.Error("damaged")
	}
}
