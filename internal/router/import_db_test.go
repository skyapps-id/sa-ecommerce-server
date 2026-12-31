package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

type importRow struct {
	Line                       int
	Status, Code, Name, Column string
	Reason, Note               string
	Values                     map[string]string
}

type importResult struct {
	Rows                            []importRow
	Created, Updated, Failed, Blank int
	Ignored                         []string
	Saved                           bool
	DocumentID                      string `json:"document_id"`
}

// upload sends a CSV file; code is the error and its reason.
func (u *user) upload(path, csv string, fields ...string) (importResult, string) {
	u.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for i := 0; i+1 < len(fields); i += 2 {
		_ = w.WriteField(fields[i], fields[i+1])
	}
	part, _ := w.CreateFormFile("file", "data.csv")
	_, _ = part.Write([]byte(csv))
	_ = w.Close()
	req, _ := http.NewRequest("POST", u.url+"/v1/admin"+path, &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(u.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		u.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out struct {
		Data  importResult
		Error struct {
			Code    string
			Details map[string]string
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		u.t.Fatalf("%s: %s", path, raw)
	}
	return out.Data, strings.TrimSpace(out.Error.Code + " " + out.Error.Details["reason"])
}

// states is "2:new 3:error price number".
func (r importResult) states() string {
	var out []string
	for _, x := range r.Rows {
		s := fmt.Sprintf("%d:%s", x.Line, x.Status)
		if x.Status == "error" {
			s += " " + x.Column + "=" + x.Reason
		}
		if x.Note != "" {
			s += " " + x.Note
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func (s *site) count(query string, args ...any) (n int) {
	s.t.Helper()
	if err := s.db.Raw(query, args...).Scan(&n).Error; err != nil {
		s.t.Fatal(err)
	}
	return n
}

// both previews and then imports, and checks that they say the same and that
// the preview changed nothing.
func (u *user) both(path, csv, want string, fields ...string) importResult {
	u.t.Helper()
	tables := `SELECT (SELECT count(*) FROM categories) + (SELECT count(*) FROM products) + (SELECT count(*) FROM product_variants)
		+ (SELECT count(*) FROM suppliers) + (SELECT count(*) FROM stock_adjustments) + (SELECT count(*) FROM stock_opnames)
		+ (SELECT count(*) FROM stock_opname_lines) + (SELECT count(*) FROM stock_batches) + (SELECT count(*) FROM stock_movements)`
	before := u.count(tables)
	pre, code := u.upload(path+"/preview", csv, fields...)
	if code != "" || pre.states() != want {
		u.t.Fatalf("preview %s: %s\n got %s\nwant %s", path, code, pre.states(), want)
	}
	if after := u.count(tables); after != before || pre.Saved {
		u.t.Fatalf("preview %s changed something", path)
	}
	got, code := u.upload(path, csv, fields...)
	if code != "" || got.states() != want {
		u.t.Fatalf("import %s: %s\n got %s\nwant %s", path, code, got.states(), want)
	}
	return got
}

func TestImportMasterData(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	cats := s.count("SELECT count(*) FROM categories")

	owner.both("/categories/import", "Name;Parent;Name_EN;Is_Active;Warna\n"+
		"Minuman;;Drinks;ya;x\nKopi;Minuman;Coffee;;\nTeh;Nggak Ada;;;\nKopi;;;;\n;;;ya;\nSusu;;;mungkin;\n",
		"2:new | 3:new | 4:error parent=not_found | 5:error name=duplicate | 6:error name=required | 7:error is_active=yes_no")
	if n := s.count("SELECT count(*) FROM categories"); n != cats+2 {
		t.Errorf("%d categories, want 2 more than %d", n, cats)
	}
	// Again, by name: only what the file says changes.
	owner.both("/categories/import", "name,sort_order\nKopi,7\n", "2:update")
	if s.count(`SELECT count(*) FROM categories c JOIN categories p ON p.id = c.parent_id
		WHERE c.slug = 'kopi' AND c.sort_order = 7 AND c.translations->'en'->>'name' = 'Coffee' AND p.slug = 'minuman' AND c.is_active`) != 1 {
		t.Error("the category lost something")
	}

	got := owner.both("/suppliers/import", "code,name,phone,payment_term_days,email\nsup-a,CV Satu,0812,30,a@b.id\n,CV Dua,,,\n"+
		",cv dua,,,\nSUP-A,Lagi,,,\nSUP-C,Tiga,,400,\nSUP-D,Empat,,,bukan-email\n",
		"2:new | 3:new | 4:error code=name_exists | 5:error code=duplicate | 6:error payment_term_days=invalid | 7:error email=invalid")
	if got.Rows[0].Code != "SUP-A" || got.Rows[1].Code == "" {
		t.Errorf("codes: %+v", got.Rows[:2])
	}
	owner.both("/suppliers/import", "code,name,phone\nSUP-A,CV Satu Baru,\n", "2:update")
	if s.count(`SELECT count(*) FROM suppliers WHERE code = 'SUP-A' AND name = 'CV Satu Baru' AND phone = '0812' AND payment_term_days = 30`) != 1 {
		t.Error("the supplier lost something")
	}

	head := "sku;name;category;price;weight_gram;option1_name;option1_value;initial_stock;initial_cost;barcode\n"
	owner.both("/products/import", head+
		"KP-1;Kopi Bubuk;Kopi;Rp 45.000;270;;;20;30.000;8998866200011\n"+
		"KS-M;Kaos;kopi;75000;200;Ukuran;M;5;40000;\n"+
		"KS-L;;;80000;200;;L;;;\n"+
		"TH-1;Teh;Teh;5000;10;;;;;\n"+
		"X-1;Satu;Kopi;1000;10;Ukuran;S;;;\n"+
		"X-2;Satu;Kopi;abc;10;;M;;;\n"+
		"Y-1;Dua;Kopi;1000;10;;;;;8,99887E+12\n"+
		"Y-2;Tiga;Kopi;1000;10;;;;;8998866200011\n"+
		"KP-1;Empat;Kopi;1000;10;;;;;\n",
		"2:new | 3:new | 4:new | 5:error category=not_found | 6:error =same_product | 7:error price=number | "+
			"8:error barcode=scientific | 9:error barcode=taken | 10:error sku=duplicate")
	if s.count(`SELECT count(*) FROM products p JOIN product_variants v ON v.product_id = p.id
		WHERE p.name = 'Kaos' AND p.status = 'draft' AND p.option_names = '["Ukuran"]' AND v.options->>'Ukuran' IN ('M','L')`) != 2 {
		t.Error("variants")
	}
	if n := s.count(`SELECT sum(qty_on_hand)::int FROM stock_balances b JOIN product_variants v ON v.id = b.variant_id WHERE v.sku IN ('KP-1','KS-M')`); n != 25 {
		t.Errorf("opening stock %d", n)
	}
	// The same SKU changes its product: a new price, no second opening stock; a variant is added, none removed.
	slugBefore := s.count(`SELECT count(*) FROM products WHERE slug = 'kopi-bubuk'`)
	owner.both("/products/import", head+
		"KP-1;Kopi Bubuk Robusta;;46000;;;;20;;\nKS-XL;Kaos;;85000;210;;XL;3;1000;\nKS-S;Kaos;;1;1;Warna;S;;;\n",
		"2:update stock_skipped | 3:error option1_name=options_differ | 4:error =same_product")
	owner.both("/products/import", head+"KS-XL;Kaos;;85000;210;;XL;3;1000;\nKP-2;Kopi Bubuk;;1000;1;;;;;\n",
		"2:new | 3:error name=name_exists")
	if s.count(`SELECT count(*) FROM product_variants v JOIN products p ON p.id = v.product_id WHERE p.name = 'Kaos'`) != 3 ||
		s.count(`SELECT count(*) FROM products p JOIN product_variants v ON v.product_id = p.id WHERE p.name = 'Kopi Bubuk Robusta'
			AND p.slug = 'kopi-bubuk' AND v.price = 46000 AND v.weight_gram = 270 AND v.barcode = '8998866200011'`) != slugBefore {
		t.Error("changing products")
	}

	for csv, want := range map[string]string{
		"": "IMPORT_INVALID empty", "sku;price\nA;1\n": "IMPORT_INVALID missing_column", "PK\x03\x04": "IMPORT_INVALID not_csv",
		strings.Repeat("x", 3<<20): "IMPORT_INVALID too_large",
	} {
		if _, code := owner.upload("/products/import", csv); code != want {
			t.Errorf("%.10q: %q, want %q", csv, code, want)
		}
	}
	res, _ := owner.upload("/categories/import/preview", "name,harga\nA,1\n")
	if len(res.Ignored) != 1 || res.Ignored[0] != "harga" {
		t.Errorf("ignored = %v", res.Ignored)
	}

	// Imports are in the audit log, previews are not.
	logs := owner.ok("GET", "/audit-logs?limit=100", nil).(obj)["list"].([]any)
	n := map[string]int{}
	for _, l := range logs {
		n[l.(obj)["action"].(string)]++
	}
	if n["category.import"] != 2 || n["supplier.import"] != 2 || n["product.import"] != 3 {
		t.Errorf("logged %v", n)
	}

	// The template can be imported as it is once its categories exist.
	for _, path := range []string{"/categories/import", "/suppliers/import"} {
		if r, code := owner.upload(path+"/preview", s.template(owner, path)); code != "" || r.Failed > 0 || len(r.Ignored) > 0 {
			t.Errorf("template %s: %s %s", path, code, r.states())
		}
	}
	owner.both("/categories/import", "name\nKaos\n", "2:new")
	if r, code := owner.upload("/products/import/preview", s.template(owner, "/products/import")); code != "" || r.Rows[0].Status != "new" || len(r.Ignored) > 0 {
		t.Errorf("template of products: %s %s", code, r.states())
	}
}

func (s *site) template(u *user, path string) string {
	t := u.ok("GET", path, nil).(obj)
	var lines []string
	var head []string
	for _, c := range t["columns"].([]any) {
		head = append(head, c.(obj)["name"].(string))
	}
	lines = append(lines, strings.Join(head, ";"))
	for _, r := range t["rows"].([]any) {
		var cells []string
		for _, c := range r.([]any) {
			cells = append(cells, c.(string))
		}
		lines = append(lines, strings.Join(cells, ";"))
	}
	return strings.Join(lines, "\n")
}

func TestImportStockDocuments(t *testing.T) {
	s := openSite(t)
	owner := s.signIn(ownerEmail)
	owner.upload("/categories/import", "name\nKopi\nSusu\n")
	if r, code := owner.upload("/products/import", "sku;name;category;price;weight_gram;is_lot_tracked;barcode\n"+
		"KP-1;Kopi;Kopi;45000;270;;8998866200011\nKP-2;Kopi Dua;Kopi;45000;270;;\nSU-1;Susu;Susu;20000;1000;ya;\n"); code != "" || r.Failed > 0 {
		t.Fatal(code, r.states())
	}
	var wh, kopi string
	s.db.Raw("SELECT id FROM warehouses WHERE is_online").Scan(&wh)
	s.db.Raw("SELECT id FROM categories WHERE slug = 'kopi'").Scan(&kopi)
	in := []string{"warehouse_id", wh, "notes", "Dari CSV"}

	// One bad line and there is no draft.
	bad := owner.both("/stock-adjustments/import", "sku;qty;unit;reason;unit_cost;batch_code;expiry_date\n"+
		"KP-1;20;PCS;stok awal;30.000;;\nNOPE;1;;;;;\nKP-1;1.000;;;;;\nKP-1;1,5;;;;;\nKP-1;1;DUSX;;;;\nKP-1;1;;dicuri;;;\n"+
		"KP-1;1;;rusak;500;;\nSU-1;6;;;14000;;\nSU-1;6;;;14000;B-1;31/31/2027\nKP-1;0;;;;;\nKP-1;-2;;hilang;;;\nKP-1;-2;;;;;\n",
		"2:new | 3:error sku=not_found | 4:error qty=ambiguous_number | 5:error qty=invalid | 6:error unit=not_found | "+
			"7:error reason=invalid | 8:error unit_cost=invalid | 9:error batch_code=batch_required | 10:error expiry_date=date | 11:error qty=invalid | 12:new | 13:error qty=invalid", in...)
	if q := bad.Rows[10].Values["qty"]; q != "-2" {
		t.Errorf("two lost = %q, want -2", q)
	}
	if bad.Saved || s.count("SELECT count(*) FROM stock_adjustments") != 0 {
		t.Error("a bad file made a draft")
	}
	got := owner.both("/stock-adjustments/import", "sku;qty;reason;unit_cost;batch_code;expiry_date\n"+
		"8998866200011;20;;30.000;;\nSU-1;6;opening;14000;B-1;30/06/2027\n", "2:new | 3:new", in...)
	if !got.Saved || got.Rows[0].Name != "Kopi" || got.Rows[0].Values["unit_cost"] != "30000" || got.Rows[1].Values["expiry_date"] != "2027-06-30" {
		t.Errorf("import: %+v", got)
	}
	doc := owner.ok("GET", "/stock-adjustments/"+got.DocumentID, nil).(obj)
	if doc["status"] != "draft" || doc["notes"] != "Dari CSV" || len(doc["lines"].([]any)) != 2 {
		t.Errorf("draft: %v", doc)
	}
	owner.ok("POST", "/stock-adjustments/"+got.DocumentID+"/post", obj{})
	owner.refused("VALIDATION_FAILED", "POST", "/stock-adjustments", obj{})

	// A new opname from a file; empty quantities were not counted, zero was.
	sheet := "sku;name;qty;batch_code\nKP-1;Kopi;18;\nKP-2;Kopi Dua;;\nSU-1;Susu;0;B-1\n"
	op := owner.both("/stock-opnames/import", sheet, "2:new | 4:new", in...)
	if op.Blank != 1 || op.Rows[0].Values["system"] != "20" || op.Rows[0].Values["diff"] != "-2" || op.Rows[1].Values["diff"] != "-6" {
		t.Errorf("opname: %+v", op)
	}
	// Into the same draft: counting again replaces.
	path := "/stock-opnames/" + op.DocumentID + "/import"
	if tpl := s.template(owner, path); !strings.Contains(tpl, "KP-2;Kopi Dua;;PCS") || strings.Contains(tpl, "KP-1") {
		t.Errorf("count sheet: %s", tpl)
	}
	owner.both(path, "sku;qty\nKP-1;19\nKP-2;1\n", "2:update | 3:new")
	owner.both(path, "sku;qty\nKP-1;19\nKP-1;1\nSU-1;1\n", "2:update | 3:error sku=duplicate | 4:error batch_code=batch_required")
	owner.ok("POST", "/stock-opnames/"+op.DocumentID+"/post", obj{})
	if n := s.count(`SELECT sum(qty_on_hand)::int FROM stock_balances`); n != 20 {
		t.Errorf("stock after posting = %d, want 19 + 1 + 0", n)
	}
	if _, code := owner.upload(path, "sku;qty\nKP-1;19\n"); code != "DOCUMENT_NOT_DRAFT" {
		t.Errorf("posted opname: %q", code)
	}
	cat := owner.ok("POST", "/stock-opnames", obj{"warehouse_id": wh, "scope": "category", "category_id": kopi}).(obj)["id"].(string)
	owner.both("/stock-opnames/"+cat+"/import", "sku;qty;batch_code\nKP-1;1;\nSU-1;1;B-1\nKP-2;-1;\n", "2:new | 3:error sku=out_of_scope | 4:error qty=invalid")

	if n := s.count("SELECT count(*) FROM audit_logs WHERE action = 'stock_adjustment.import' AND entity_id = ?", got.DocumentID); n != 1 {
		t.Errorf("%d adjustment imports logged", n)
	}
}
