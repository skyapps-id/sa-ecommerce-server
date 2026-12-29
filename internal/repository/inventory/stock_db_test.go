package inventory_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/migration"
	"sa-ecommerce/server/internal/repository/inventory"
	"sa-ecommerce/server/internal/utils"
)

// The filters are SQL and the totals are triggers, so they run on a real,
// throwaway database: TEST_DATABASE_URL=postgres://...
func TestStockFilters(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	root, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "stock_test_" + strings.ReplaceAll(utils.NewID(), "-", "")
	if _, err := root.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := driver.NewPostgresDB(u.String(), "silent")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if _, err := root.Exec("DROP DATABASE " + name + " WITH (FORCE)"); err != nil {
			t.Log(err)
		}
		_ = root.Close()
	})
	m := migration.NewMigrator(sqlDB)
	migration.RegisterAll(m)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}

	wh := []string{utils.NewID(), utils.NewID(), utils.NewID()}
	for i, id := range wh {
		exec("INSERT INTO warehouses (id, code, name) VALUES (?, ?, ?)", id, "W"+string(rune('0'+i)), "W"+string(rune('0'+i)))
	}
	category, product := utils.NewID(), utils.NewID()
	exec("INSERT INTO categories (id, name, slug) VALUES (?, 'Dapur', 'dapur')", category)
	exec("INSERT INTO products (id, name, slug, category_id, min_stock_qty) VALUES (?, 'Panci', 'panci', ?, 5)", product, category)
	// SKU: on hand and reserved in W0, then on hand in W1; each unit costs 1000.
	for i, v := range []struct {
		sku                string
		hand0, held, hand1 int
	}{{"FULL", 20, 0, 4}, {"LOW", 3, 0, 10}, {"HELD", 2, 2, 0}, {"NONE", 0, 0, 0}} {
		id := utils.NewID()
		exec(`INSERT INTO product_variants (id, product_id, sku, options, price, weight_gram, uom_id, sort_order)
			SELECT ?, ?, ?, jsonb_build_object('v', ?::text), 1, 1, id, ? FROM units_of_measure WHERE code = 'PCS'`, id, product, v.sku, v.sku, i)
		for w, q := range [][2]int{{v.hand0, v.held}, {v.hand1, 0}} {
			if q[0] == 0 {
				continue
			}
			exec(`INSERT INTO stock_balances (id, variant_id, warehouse_id, qty_on_hand, qty_reserved, avg_cost) VALUES (?, ?, ?, ?, 0, 1000)`,
				utils.NewID(), id, wh[w], q[0])
			exec("UPDATE stock_balances SET qty_reserved = ? WHERE variant_id = ? AND warehouse_id = ?", q[1], id, wh[w])
		}
	}

	const in, low, out = entity.StockLevelIn, entity.StockLevelLow, entity.StockLevelOut
	repo := inventory.NewRepository(db)
	check := func(t *testing.T) {
		for name, c := range map[string]struct {
			warehouses []string
			levels     []entity.StockLevel
			search     string
			want       string
			value      int64
		}{
			"everything":                {nil, nil, "", "FULL LOW HELD NONE", 39000},
			"in stock, held or not":     {nil, []entity.StockLevel{in}, "", "FULL LOW HELD", 39000},
			"low or out in a warehouse": {wh[:1], []entity.StockLevel{low, out}, "", "LOW HELD NONE", 25000},
			"low in another warehouse":  {wh[1:2], []entity.StockLevel{low}, "", "FULL", 14000},
			"two warehouses are summed": {wh[:2], []entity.StockLevel{low}, "", "", 39000},
			"two warehouses, out":       {wh[:2], []entity.StockLevel{out}, "", "HELD NONE", 39000},
			"an empty warehouse":        {wh[2:], []entity.StockLevel{in}, "", "", 0},
			"a search leaves the value": {wh[1:], nil, "ful", "FULL", 14000},
		} {
			got, err := repo.Stock(context.Background(), entity.StockFilter{WarehouseIDs: c.warehouses, Levels: c.levels,
				Search: c.search, Sort: entity.StockSortName, Page: 1, Limit: 20})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var skus []string
			for _, r := range got.Items {
				skus = append(skus, r.SKU)
			}
			if !slices.Equal(skus, strings.Fields(c.want)) || !got.TotalValue.Equal(decimal.NewFromInt(c.value)) {
				t.Errorf("%s: %v worth %s, want %s worth %d", name, skus, got.TotalValue, c.want, c.value)
			}
		}
	}
	t.Run("kept by triggers", check)
	exec("SELECT stock_counters_rebuild()")
	t.Run("rebuilt", check)
}
