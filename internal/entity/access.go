package entity

import (
	"slices"
	"strings"
	"time"
)

// Permission is one thing a role may do (RFC 0021). Needs are the permissions
// it is useless without; saving a role adds them.
type Permission struct {
	Code  string
	Group string
	Needs []string
}

const (
	PermOrderView    = "order.view"
	PermOrderProcess = "order.process"
	PermOrderCancel  = "order.cancel"
	PermOrderRefund  = "order.refund"
	// PermOrderPayment confirms bank transfers against the statement.
	PermOrderPayment      = "order.payment"
	PermStoreSaleView     = "store_sale.view"
	PermStoreSaleManage   = "store_sale.manage"
	PermStoreSaleVoid     = "store_sale.void"
	PermReceivableView    = "receivable.view"
	PermReceivablePay     = "receivable.pay"
	PermReceivableManage  = "receivable.manage"
	PermMarketplaceView   = "marketplace.view"
	PermMarketplaceManage = "marketplace.manage"
	PermDeliveryManage    = "delivery.manage"
	PermDeliveryDrive     = "delivery.drive"
	PermDeliveryDeposit   = "delivery.deposit"
	PermCustomerView      = "customer.view"
	PermBannerManage      = "banner.manage"
	PermPromotionView     = "promotion.view"
	PermPromotionManage   = "promotion.manage"
	PermReviewManage      = "review.manage"
	PermProductView       = "product.view"
	PermProductManage     = "product.manage"
	PermBranchManage      = "branch.manage"
	PermWarehouseManage   = "warehouse.manage"
	PermSupplierManage    = "supplier.manage"
	PermStockView         = "stock.view"
	PermStockAdjust       = "stock.adjust"
	PermStockOpname       = "stock.opname"
	PermStockTransfer     = "stock.transfer"
	PermPurchaseView      = "purchase.view"
	PermPurchaseManage    = "purchase.manage"
	PermPurchasePay       = "purchase.pay"
	PermPurchaseVoid      = "purchase.void"
	PermCashView          = "cash.view"
	PermCashManage        = "cash.manage"
	PermCashVoid          = "cash.void"
	PermCashAccount       = "cash.account"
	PermLedgerView        = "ledger.view"
	PermLedgerManage      = "ledger.manage"
	PermLedgerClose       = "ledger.close"
	PermReportSales       = "report.sales"
	PermReportFinance     = "report.finance"
	PermReportStock       = "report.stock"
	PermReportPurchase    = "report.purchase"
	PermSettingsManage    = "settings.manage"
	PermIntegration       = "integration.manage"
	PermUserManage        = "user.manage"
	PermRoleManage        = "role.manage"
	PermAuditView         = "audit.view"
)

// Permissions in the order the role page shows them. A new one also needs its
// texts in the admin UI, and the migration's built-in roles are not changed.
var Permissions = []Permission{
	{PermOrderView, "sales", nil},
	{PermOrderProcess, "sales", []string{PermOrderView}},
	{PermOrderCancel, "sales", []string{PermOrderView}},
	{PermOrderRefund, "sales", []string{PermOrderView}},
	{PermOrderPayment, "sales", []string{PermOrderView}},
	{PermStoreSaleView, "sales", nil},
	{PermStoreSaleManage, "sales", []string{PermStoreSaleView}},
	{PermStoreSaleVoid, "sales", []string{PermStoreSaleView}},
	{PermReceivableView, "sales", nil},
	{PermReceivablePay, "sales", []string{PermReceivableView}},
	{PermReceivableManage, "sales", []string{PermReceivableView}},
	{PermMarketplaceView, "sales", nil},
	{PermMarketplaceManage, "sales", []string{PermMarketplaceView}},
	{PermDeliveryManage, "sales", []string{PermOrderView}},
	{PermDeliveryDrive, "sales", nil},
	{PermDeliveryDeposit, "sales", nil},
	{PermCustomerView, "sales", nil},
	{PermBannerManage, "storefront", nil},
	{PermPromotionView, "storefront", nil},
	{PermPromotionManage, "storefront", []string{PermPromotionView}},
	{PermReviewManage, "storefront", nil},
	{PermProductView, "masterData", nil},
	{PermProductManage, "masterData", []string{PermProductView}},
	{PermBranchManage, "masterData", nil},
	{PermWarehouseManage, "masterData", nil},
	{PermSupplierManage, "masterData", nil},
	{PermStockView, "inventory", nil},
	{PermStockAdjust, "inventory", []string{PermStockView}},
	{PermStockOpname, "inventory", []string{PermStockView}},
	{PermStockTransfer, "inventory", []string{PermStockView}},
	{PermPurchaseView, "purchasing", nil},
	{PermPurchaseManage, "purchasing", []string{PermPurchaseView}},
	{PermPurchasePay, "purchasing", []string{PermPurchaseView}},
	{PermPurchaseVoid, "purchasing", []string{PermPurchaseView}},
	{PermCashView, "finance", nil},
	{PermCashManage, "finance", []string{PermCashView}},
	{PermCashVoid, "finance", []string{PermCashView}},
	{PermCashAccount, "finance", []string{PermCashView}},
	{PermLedgerView, "accounting", nil},
	{PermLedgerManage, "accounting", []string{PermLedgerView}},
	{PermLedgerClose, "accounting", []string{PermLedgerView}},
	{PermReportSales, "reports", nil},
	{PermReportFinance, "reports", nil},
	{PermReportStock, "reports", nil},
	{PermReportPurchase, "reports", nil},
	{PermSettingsManage, "administration", nil},
	{PermIntegration, "administration", []string{PermSettingsManage}},
	{PermUserManage, "administration", nil},
	{PermRoleManage, "administration", nil},
	{PermAuditView, "administration", nil},
}

// AllPermissions are the codes of every permission.
func AllPermissions() []string {
	out := make([]string, len(Permissions))
	for i, p := range Permissions {
		out[i] = p.Code
	}
	return out
}

// CompletePermissions adds what codes need and puts them in catalog order;
// unknown is the first code that does not exist.
func CompletePermissions(codes []string) (out []string, unknown string) {
	want := map[string]bool{}
	for _, c := range codes {
		i := slices.IndexFunc(Permissions, func(p Permission) bool { return p.Code == c })
		if i < 0 {
			return nil, c
		}
		want[c] = true
		for _, n := range Permissions[i].Needs {
			want[n] = true
		}
	}
	out = []string{}
	for _, p := range Permissions {
		if want[p.Code] {
			out = append(out, p.Code)
		}
	}
	return out, ""
}

// ReportPermission is what a table report needs (RFC 0014), by its code.
func ReportPermission(code string) string {
	switch code {
	case "payments", "cash-book", "cash-flow", "expenses", "tax-vat", "receivable-aging", "receivable-payments", "refunds":
		return PermReportFinance
	}
	switch {
	case strings.HasPrefix(code, "stock-"):
		return PermReportStock
	case strings.HasPrefix(code, "purchases-"):
		return PermReportPurchase
	}
	return PermReportSales
}

// RoleOwner holds every permission and cannot be changed.
const RoleOwner = "owner"

// RoleDemo is for showing the store to strangers: it sees what an Owner sees,
// but changes only what the router lists for it. Only cmd/admin makes it, so
// other stores never have the role.
const RoleDemo = "demo"

// Role is what its users may do. Code is set for the built-in ones only: the
// UI translates their names.
type Role struct {
	ID          string
	Code        string
	Name        string
	Permissions []string
	Users       int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (r *Role) IsOwner() bool { return r.Code == RoleOwner }
func (r *Role) IsDemo() bool  { return r.Code == RoleDemo }

// Allowed is every permission the role gives.
func (r *Role) Allowed() []string {
	if r.IsOwner() || r.IsDemo() {
		return AllPermissions()
	}
	return r.Permissions
}

// Can is true when the admin's role gives any of perms.
func (a *Admin) Can(perms ...string) bool {
	if a.Role == nil {
		return false
	}
	return a.Role.IsOwner() || slices.ContainsFunc(perms, func(p string) bool { return slices.Contains(a.Role.Allowed(), p) })
}

// Covers is true when the admin holds everything r gives, so they may hand it
// out or change who has it.
func (a *Admin) Covers(r *Role) bool {
	if a.Role != nil && a.Role.IsOwner() {
		return true
	}
	if r == nil {
		return true
	}
	return !r.IsOwner() && !slices.ContainsFunc(r.Allowed(), func(p string) bool { return !a.Can(p) })
}

type AdminFilter struct {
	Query string
	Roles []string
	// Active is nil for both.
	Active *bool
	Page   int
	Limit  int
}

// Reaches is true when the admin works in branch id, or in all of them.
func (a *Admin) Reaches(id string) bool { return a.AllBranches || slices.Contains(a.BranchIDs, id) }

// AuditChange is one field before and after; nil when there was none.
type AuditChange struct {
	Field string `json:"field"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

// AuditLog is one change made from the dashboard.
type AuditLog struct {
	ID         string
	OccurredAt time.Time
	// AdminID is empty for a failed sign-in and the command line.
	AdminID string
	// Actor is their name at the time.
	Actor string
	// Action is "<entity>.<verb>".
	Action   string
	Entity   string
	EntityID string
	// Label is what people call the entity: a number, name or code.
	Label     string
	Changes   []AuditChange
	IP        string
	UserAgent string
}

type AuditFilter struct {
	Query    string
	Users    []string
	Entities []string
	// From and To are times, To excluded.
	From  *time.Time
	To    *time.Time
	Page  int
	Limit int
}
