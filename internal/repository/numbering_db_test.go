package repository_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/stock"
	"sa-ecommerce/server/internal/usecase"
	"sa-ecommerce/server/internal/usecase/numbering"
	"sa-ecommerce/server/internal/utils"
)

func TestNumberSettings(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	repo, tm := stock.NewNumbering(), usecase.NewTransactionManager(db)
	numbers, settings := numbering.New(repo), numbering.NewSettings(repo, tm)
	day := clock.Today()
	year := day.Format("2006")

	issue := func() (string, error) {
		var n string
		err := tm.WithTransaction(ctx, func(tx *gorm.DB) (err error) {
			if n, err = numbers.Next(ctx, tx, entity.DocStockAdjustment, day); err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO stock_adjustments (id, number, warehouse_id, business_date, status)
				SELECT ?, ?, id, ?, 'posted' FROM warehouses LIMIT 1`, utils.NewID(), n, day).Error
		})
		return n, err
	}
	want := func(number string) {
		t.Helper()
		if n, err := issue(); err != nil || n != number {
			t.Fatalf("issued %q %v, want %q", n, err, number)
		}
	}
	save := func(c entity.NumberConfig) *entity.NumberConfigView {
		t.Helper()
		v, err := settings.Update(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	refused := func(c entity.NumberConfig, last string) {
		t.Helper()
		_, err := settings.Update(ctx, c)
		var ae *apperror.AppError
		if !errors.As(err, &ae) || ae.BizCode != apperror.StartNumberUsed || ae.Details["last_used"] != last {
			t.Fatalf("got %v, want START_NUMBER_USED above %s", err, last)
		}
	}

	list, err := settings.List(ctx)
	if err != nil || len(list) != len(entity.DocTypes) {
		t.Fatalf("list: %+v %v", list, err)
	}
	at := slices.Index(entity.DocTypes, entity.DocStockAdjustment)
	if v := list[at]; v.DocType != entity.DocStockAdjustment || v.NextPreview != "ADJ-"+year+"-00001" || v.LastNumber != nil {
		t.Fatalf("stock adjustment: %+v", v)
	}
	c := list[at].NumberConfig
	want("ADJ-" + year + "-00001")
	want("ADJ-" + year + "-00002")

	// A new look carries the counter on.
	c.Prefix, c.Padding = "SA", 3
	if v := save(c); v.NextPreview != "SA-"+year+"-003" || *v.LastNumber != 2 {
		t.Fatalf("view %+v", v)
	}
	want("SA-" + year + "-003")

	// The start number moves the counter forward, never back.
	c.StartNumber = 3
	refused(c, "3")
	c.StartNumber, c.IncrementBy = 50, 10
	save(c)
	want("SA-" + year + "-050")
	want("SA-" + year + "-060")

	// Another counter in the same look would repeat 003, 050 and 060.
	c.ResetPeriod, c.StartNumber, c.IncrementBy = "never", 51, 1
	refused(c, "60")
	c.StartNumber = 61
	save(c)
	want("SA-" + year + "-061")
	// Back to the yearly counter, which stopped at 60: the unchanged start is no way out.
	c.ResetPeriod = "yearly"
	refused(c, "61")
	c.StartNumber = 62
	save(c)
	want("SA-" + year + "-062")

	if _, err := settings.Update(ctx, entity.NumberConfig{DocType: "NOPE", Format: "{SEQ}", Padding: 1, StartNumber: 1, IncrementBy: 1, ResetPeriod: "never"}); err == nil {
		t.Fatal("unknown type saved")
	}
	// Codes typed by hand count too, in any case.
	db.Exec("INSERT INTO suppliers (id, code, name) VALUES (?, 'sup-0007', 'A')", utils.NewID())
	refused(entity.NumberConfig{DocType: entity.DocSupplier, Prefix: "SUP", Format: "{PREFIX}-{SEQ}", Padding: 4, StartNumber: 1, IncrementBy: 1, ResetPeriod: "never"}, "7")

	// Documents posted while the owner keeps moving the counter never collide.
	var wg sync.WaitGroup
	fails := make(chan error, 100)
	for range 60 {
		wg.Go(func() {
			if _, err := issue(); err != nil {
				fails <- err
			}
		})
	}
	for i := range 20 {
		wg.Go(func() {
			x := c
			x.StartNumber = 70 + 2*i
			_, err := settings.Update(ctx, x)
			var ae *apperror.AppError
			if err != nil && (!errors.As(err, &ae) || ae.BizCode != apperror.StartNumberUsed) {
				fails <- err
			}
		})
	}
	wg.Wait()
	close(fails)
	for err := range fails {
		t.Error(err)
	}
}
