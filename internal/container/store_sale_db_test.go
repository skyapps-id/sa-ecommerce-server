package container_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/utils"
)

// account opens a cash account holding nothing.
func (s *shop) account(code string, kind entity.CashAccountType) string {
	s.t.Helper()
	a, err := s.c.CashUsecase.SaveAccount(ctx, s.admin, "", entity.CashAccountInput{Code: code, Name: code, Type: kind})
	if err != nil {
		s.t.Fatal(err)
	}
	return a.ID
}

// sale is qty of each variant at price, paid in cash into till.
func (s *shop) sale(till string, price int64, qty int64, variants ...string) entity.StoreSaleInput {
	in := entity.StoreSaleInput{WarehouseID: s.online, PaymentMethod: entity.StorePayCash, CashAccountID: till}
	for _, v := range variants {
		in.Lines = append(in.Lines, entity.StoreSaleLineInput{VariantID: v, Qty: decimal.NewFromInt(qty), UnitPrice: decimal.NewFromInt(price)})
	}
	return in
}

func (s *shop) sell(in entity.StoreSaleInput) (*entity.StoreSale, error) {
	d, err := s.c.StoreSaleUsecase.Save(ctx, s.admin, "", in)
	if err != nil {
		return nil, err
	}
	return s.c.StoreSaleUsecase.Post(ctx, s.admin, d.ID)
}

func (s *shop) number(q string, args ...any) string {
	s.t.Helper()
	var d decimal.Decimal
	s.get(&d, q, args...)
	return d.String()
}

func TestStoreSale(t *testing.T) {
	s := openShop(t)
	uc := s.c.StoreSaleUsecase
	till, bank := s.account("LACI", entity.CashTypeCash), s.account("BCA", entity.CashTypeBank)
	refused := func(what, code string, err error) {
		t.Helper()
		if got := bizCode(err); got != code {
			t.Errorf("%s: %q (%v), want %q", what, got, err, code)
		}
	}
	onHand := func(v string) string {
		return s.number("SELECT COALESCE(sum(qty_on_hand), 0) FROM stock_balances WHERE variant_id = ? AND warehouse_id = ?", v, s.online)
	}
	money := func(a string) string { return s.number("SELECT balance FROM cash_accounts WHERE id = ?", a) }

	// What goes where: cash not to a bank, the rest not to a till.
	in := s.sale(bank, 10000, 1, s.variants[0])
	_, err := s.sell(in)
	refused("cash into a bank", apperror.ValidationFailed, err)
	in.PaymentMethod = entity.StorePayQRIS
	in.CashAccountID = till
	_, err = s.sell(in)
	refused("QRIS into a till", apperror.ValidationFailed, err)
	in = s.sale(till, 10000, 1, s.variants[0])
	in.BusinessDate = new(clock.Today().AddDate(0, 0, 1))
	_, err = s.sell(in)
	refused("tomorrow", apperror.ValidationFailed, err)
	in = s.sale(till, 10000, 3, s.variants[0])
	in.ReceivedAmount = new(decimal.NewFromInt(29999))
	_, err = s.sell(in)
	refused("too little cash", apperror.ValidationFailed, err)

	// A draft moves nothing; posting does, without a buyer's name.
	in.ReceivedAmount = new(decimal.NewFromInt(50000))
	in.DiscountKind, in.DiscountValue = entity.DiscountAmount, decimal.NewFromInt(1000)
	d, err := uc.Save(ctx, s.admin, "", in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Number != nil || onHand(s.variants[0]) != "5000" || money(till) != "0" {
		t.Errorf("a draft moved something: %+v", d)
	}
	sold, err := uc.Post(ctx, s.admin, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("SO-%d-00001", clock.Today().Year()); sold.Number == nil || *sold.Number != want {
		t.Errorf("number = %v, want %s", sold.Number, want)
	}
	if onHand(s.variants[0]) != "4997" || money(till) != "29000" || sold.CogsAmount.String() != "21000" || sold.Change().String() != "21000" {
		t.Errorf("stock %s, till %s, sale %+v", onHand(s.variants[0]), money(till), sold)
	}
	_, err = uc.Post(ctx, s.admin, d.ID)
	if err == nil {
		t.Error("posted twice")
	}

	// Three pieces for 29,000: the rounding goes to the last one.
	line := sold.Lines[0].ID
	back := func(qty int64, restock bool, client string) (*entity.StoreSale, error) {
		return uc.Return(ctx, s.admin, sold.ID, entity.StoreSaleReturnInput{ClientID: client, CashAccountID: till, Reason: "Rusak",
			Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: line, Qty: decimal.NewFromInt(qty), Restock: restock}}})
	}
	_, err = back(4, true, utils.NewID())
	refused("more than sold", apperror.ReturnQtyExceeded, err)
	once := utils.NewID()
	for range 2 {
		got, err := back(1, true, once)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Returns) != 1 || got.ReturnedAmount.String() != "9667" {
			t.Fatalf("returned %s in %d returns", got.ReturnedAmount, len(got.Returns))
		}
	}
	if onHand(s.variants[0]) != "4998" || money(till) != "19333" {
		t.Errorf("after a return: stock %s, till %s", onHand(s.variants[0]), money(till))
	}
	_, err = uc.Void(ctx, s.admin, sold.ID, "salah")
	refused("void after a return", apperror.StoreSaleHasReturns, err)
	got, err := back(2, false, utils.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if got.ReturnedAmount.String() != "29000" || onHand(s.variants[0]) != "4998" || money(till) != "0" {
		t.Errorf("all back: %s, stock %s, till %s", got.ReturnedAmount, onHand(s.variants[0]), money(till))
	}
	_, err = back(1, true, utils.NewID())
	refused("nothing left", apperror.ReturnQtyExceeded, err)

	// What online orders hold is not for sale.
	s.exec("UPDATE stock_balances SET qty_on_hand = 3 WHERE variant_id = ? AND warehouse_id = ?", s.variants[1], s.online)
	s.exec("UPDATE stock_balances SET qty_reserved = 2 WHERE variant_id = ? AND warehouse_id = ?", s.variants[1], s.online)
	_, err = s.sell(s.sale(till, 10000, 2, s.variants[1]))
	refused("held by an order", apperror.InsufficientStock, err)
	items, err := uc.Items(ctx, s.online, "SKU-1")
	if err != nil || len(items) != 1 || items[0].Available().String() != "1" {
		t.Errorf("items = %+v, %v", items, err)
	}
	if _, err = s.sell(s.sale(till, 10000, 1, s.variants[1])); err != nil {
		t.Error(err)
	}

	// A void puts everything back, batches too.
	batches := func() (out []string) {
		s.db.Raw(`SELECT batch_id || ' ' || qty_on_hand FROM stock_balances WHERE variant_id = ? AND warehouse_id = ? AND qty_on_hand > 0 ORDER BY 1`,
			s.variants[2], s.online).Scan(&out)
		return out
	}
	if err := s.adjust(s.online, 5, entity.ReasonFound); err != nil {
		t.Fatal(err)
	}
	before, had := batches(), money(till)
	lots, err := s.sell(s.sale(till, 10000, 5003, s.variants[2]))
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 2 || slices.Equal(batches(), before) {
		t.Fatalf("batches %v, then %v", before, batches())
	}
	void, err := uc.Void(ctx, s.admin, lots.ID, "salah ketik")
	if err != nil {
		t.Fatal(err)
	}
	if void.Status != entity.StoreSaleVoided || !slices.Equal(batches(), before) || money(till) != had {
		t.Errorf("void: %s, batches %v, till %s", void.Status, batches(), money(till))
	}

	// The same through partial returns.
	lots, err = s.sell(s.sale(till, 10000, 5003, s.variants[2]))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int64{2, 4999, 2} {
		if _, err := uc.Return(ctx, s.admin, lots.ID, entity.StoreSaleReturnInput{ClientID: utils.NewID(), CashAccountID: till, Reason: "Batal",
			Lines: []entity.StoreSaleReturnLineInput{{SaleLineID: lots.Lines[0].ID, Qty: decimal.NewFromInt(n), Restock: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(batches(), before) || money(till) != had {
		t.Errorf("returned: batches %v, want %v; till %s", batches(), before, money(till))
	}
}
