package maintenance

import (
	"slices"

	"sa-ecommerce/server/internal/entity"
)

// category is what a purge does with a table (RFC 0025 §3).
type category int

const (
	// system tables are never touched.
	system category = iota + 1
	// account tables: users, roles and sessions. PurgeAll keeps the Owners.
	account
	// seeded tables come filled; PurgeAll deletes what was added to them.
	seeded
	// master data goes with PurgeAll only.
	master
	// transaction data goes with every purge.
	transaction
)

// tables names every table of the schema. A new one must be added here: a purge
// refuses to run otherwise, and so do its tests.
var tables = map[string]category{
	"migrations": system,
	"regions":    system,

	"admins":         account,
	"admin_roles":    account,
	"admin_branches": account,
	"roles":          account,
	"sessions":       account,
	"audit_logs":     account,

	"units_of_measure":        seeded,
	"branches":                seeded,
	"warehouses":              seeded,
	"cash_accounts":           seeded,
	"expense_categories":      seeded,
	"document_number_configs": seeded,
	"ledger_accounts":         seeded,
	"ledger_links":            seeded,
	"ledger_state":            seeded,
	"ledger_fiscal_year":      seeded,
	// Emptied with care: see StartOver and DropEmptyBatches.
	"document_sequences": seeded,
	"stock_batches":      seeded,

	"store_settings":               master,
	"branch_shipping":              master,
	"payment_channels":             master,
	"banners":                      master,
	"categories":                   master,
	"category_specs":               master,
	"products":                     master,
	"product_images":               master,
	"product_specs":                master,
	"product_variants":             master,
	"product_variant_units":        master,
	"suppliers":                    master,
	"customers":                    master,
	"customer_addresses":           master,
	"customer_bank_accounts":       master,
	"customer_identities":          master,
	"customer_links":               master,
	"customer_vouchers":            master,
	"promotions":                   master,
	"promotion_categories":         master,
	"promotion_customers":          master,
	"promotion_products":           master,
	"promotion_vouchers":           master,
	"flash_sales":                  master,
	"flash_sale_items":             master,
	"delivery_drivers":             master,
	"marketplace_shops":            master,
	"marketplace_listings":         master,
	"marketplace_publish_settings": master,

	"carts":                        transaction,
	"cart_items":                   transaction,
	"checkouts":                    transaction,
	"orders":                       transaction,
	"order_items":                  transaction,
	"order_item_allocations":       transaction,
	"order_item_discounts":         transaction,
	"order_item_snapshots":         transaction,
	"order_locales":                transaction,
	"order_promotions":             transaction,
	"order_cancel_requests":        transaction,
	"order_cods":                   transaction,
	"order_refund_accounts":        transaction,
	"order_refunds":                transaction,
	"order_shipping_providers":     transaction,
	"order_status_counts":          transaction,
	"order_status_histories":       transaction,
	"invoices":                     transaction,
	"payments":                     transaction,
	"payment_codes":                transaction,
	"bank_transfers":               transaction,
	"transfer_proofs":              transaction,
	"payment_orders":               transaction,
	"payment_notifications":        transaction,
	"shipments":                    transaction,
	"shipment_bookings":            transaction,
	"shipment_events":              transaction,
	"delivery_trips":               transaction,
	"delivery_stops":               transaction,
	"delivery_positions":           transaction,
	"emails":                       transaction,
	"customer_points":              transaction,
	"point_entries":                transaction,
	"promotion_customer_usage":     transaction,
	"product_reviews":              transaction,
	"product_rating_totals":        transaction,
	"product_snapshots":            transaction,
	"purchases":                    transaction,
	"purchase_lines":               transaction,
	"purchase_returns":             transaction,
	"purchase_return_lines":        transaction,
	"store_sales":                  transaction,
	"store_sale_lines":             transaction,
	"store_sale_returns":           transaction,
	"store_sale_return_lines":      transaction,
	"marketplace_orders":           transaction,
	"marketplace_order_lines":      transaction,
	"marketplace_allocations":      transaction,
	"marketplace_returns":          transaction,
	"marketplace_return_lines":     transaction,
	"marketplace_order_events":     transaction,
	"marketplace_wallet_entries":   transaction,
	"marketplace_jobs":             transaction,
	"receivable_payments":          transaction,
	"receivable_allocations":       transaction,
	"supplier_payments":            transaction,
	"supplier_payment_allocations": transaction,
	"stock_adjustments":            transaction,
	"stock_adjustment_lines":       transaction,
	"stock_opnames":                transaction,
	"stock_opname_lines":           transaction,
	"stock_transfers":              transaction,
	"stock_transfer_lines":         transaction,
	"stock_balances":               transaction,
	"stock_variant_totals":         transaction,
	"stock_movements":              transaction,
	// Only in databases from before RFC 0010.
	"stock_movements_legacy":    transaction,
	"stock_cost_layers":         transaction,
	"stock_layer_consumptions":  transaction,
	"cash_account_entries":      transaction,
	"cash_transactions":         transaction,
	"cash_transaction_accounts": transaction,
	"clearing_settlements":      transaction,
	"clearing_settlement_lines": transaction,
	"bank_reconciliations":      transaction,
	"ledger_queue":              transaction,
	"ledger_journals":           transaction,
	"ledger_lines":              transaction,
	"ledger_daily":              transaction,
	"ledger_years":              transaction,
}

func of(cs ...category) []string {
	var out []string
	for t, c := range tables {
		if slices.Contains(cs, c) {
			out = append(out, t)
		}
	}
	// Sorted: locks are always taken in the same order.
	slices.Sort(out)
	return out
}

// emptied are the tables a purge truncates.
func emptied(scope entity.PurgeScope) []string {
	if scope == entity.PurgeAll {
		// Batches belong to products, so they go along.
		return append(of(transaction, master), "stock_batches")
	}
	return of(transaction)
}

// frozen are the tables nobody else may write to meanwhile. Users and sessions
// are left out, so the dashboard keeps answering.
func frozen() []string { return of(transaction, master, seeded) }

// unknown are tables this package does not know.
func unknown(schema []string) []string {
	var out []string
	for _, t := range schema {
		if tables[t] == 0 {
			out = append(out, t)
		}
	}
	return out
}

// among drops the names that this database does not have.
func among(schema, names []string) []string {
	return slices.DeleteFunc(names, func(t string) bool { return !slices.Contains(schema, t) })
}
