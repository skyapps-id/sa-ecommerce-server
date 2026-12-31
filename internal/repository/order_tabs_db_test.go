package repository_test

import (
	"context"
	"testing"

	"sa-ecommerce/server/internal/entity"
	repoorder "sa-ecommerce/server/internal/repository/order"
	"sa-ecommerce/server/internal/testsql"
	"sa-ecommerce/server/internal/utils"
)

// A tab's number must equal the orders the tab lists, with a search as well.
func TestOrderTabCountsFollowSearch(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	customer := utils.NewID()
	if err := db.Exec(`INSERT INTO customers (id, name, email) VALUES (?, 'Siti', 'siti@example.test')`, customer).Error; err != nil {
		t.Fatal(err)
	}
	for no, status := range map[string]string{"SA-1": "SHIPPED", "SA-2": "DELIVERED", "SA-3": "COMPLETED"} {
		if err := db.Exec(testsql.Checkout+`INSERT INTO orders (id, order_no, customer_id, status, checkout_id, branch_id, contact_name, email, phone,
 courier_code, courier_name, courier_service, service_name, subtotal, shipping_cost, total, total_weight_gram, expires_at)
VALUES (?, ?, ?, ?, `+testsql.OrderKeys+`, 'Siti', 'siti@example.test', '0812', 'c', 'c', 's', 's', 1000, 0, 1000, 1, now())`, utils.NewID(), no, customer, status).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := repoorder.NewRepository(db)
	for query, receive := range map[string]int{"": 2, "sa-1": 1, "SA-3": 0, "%": 0} {
		counts, err := repo.CountByTab(ctx, customer, query)
		if err != nil {
			t.Fatal(err)
		}
		if counts[entity.TabToReceive] != receive {
			t.Errorf("q=%q: to_receive = %d, want %d", query, counts[entity.TabToReceive], receive)
		}
		for _, tab := range entity.OrderTabs {
			list, _, err := repo.ListByCustomer(ctx, entity.CustomerOrderFilter{CustomerID: customer, Tab: tab, Query: query, Page: 1, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != counts[tab] {
				t.Errorf("q=%q tab=%s: %d listed, %d counted", query, tab, len(list), counts[tab])
			}
		}
	}
}
