package report

import (
	"context"
	"regexp"

	"sa-ecommerce/server/internal/pkg/branch"
)

// marker is where a query keeps to the branches the request may see (RFC 0027 §7):
//
//	{in o.branch_id}   the column is one of them
//	{at warehouse_id}  the warehouse is in one of them
//	{totals}           stock by variant, all their warehouses together
//	{outside}          a stock movement that is not a transfer among them
//	{company}          only for everyone together: it belongs to no branch
var marker = regexp.MustCompile(`\{(in|at|totals|outside|company)(?: ([a-z_.]+))?\}`)

func scoped(ctx context.Context, query string) string {
	all := branch.Cond(ctx, "x") == "TRUE"
	return marker.ReplaceAllStringFunc(query, func(m string) string {
		p := marker.FindStringSubmatch(m)
		if all {
			switch p[1] {
			case "totals":
				return `(SELECT * FROM stock_variant_totals WHERE scope_id = '00000000-0000-0000-0000-000000000000')`
			case "outside":
				return `movement_type NOT IN ('transfer_in', 'transfer_out')`
			}
			return "TRUE"
		}
		switch p[1] {
		case "in":
			return branch.Cond(ctx, p[2])
		case "at":
			return p[2] + ` IN (SELECT id FROM warehouses WHERE ` + branch.Cond(ctx, "branch_id") + `)`
		case "totals":
			// A branch is a scope of its own; an admin may have several.
			return `(SELECT variant_id, sum(on_hand) AS on_hand, sum(reserved) AS reserved, sum(value) AS value
        FROM stock_variant_totals WHERE ` + branch.Cond(ctx, "scope_id") + ` GROUP BY variant_id)`
		case "outside":
			return `(movement_type NOT IN ('transfer_in', 'transfer_out') OR NOT EXISTS (SELECT 1 FROM stock_transfers st
        WHERE st.id = reference_id AND ` + branch.Cond(ctx, "st.source_branch_id") + ` AND ` + branch.Cond(ctx, "st.dest_branch_id") + `))`
		}
		return "FALSE"
	})
}
