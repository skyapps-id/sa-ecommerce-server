package order

import (
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// loadBranches says where each order ships from. A store with one branch says
// nothing: there is nothing to tell apart.
func loadBranches(db *gorm.DB, orders []*entity.Order) error {
	if len(orders) == 0 {
		return nil
	}
	var rows []struct {
		ID, Name, City string
	}
	if err := db.Raw("SELECT id, name, city FROM branches").Scan(&rows).Error; err != nil || len(rows) < 2 {
		return err
	}
	byID := make(map[string]*entity.OrderBranch, len(rows))
	for _, r := range rows {
		byID[r.ID] = &entity.OrderBranch{ID: r.ID, Name: r.Name, City: r.City}
	}
	for _, o := range orders {
		o.Branch = byID[o.BranchID]
	}
	return nil
}

func loadSiblings(db *gorm.DB, o *entity.Order) error {
	return db.Raw(`
SELECT o.id, o.order_no, o.status, o.total, COALESCE(NULLIF(b.city, ''), b.name) AS place
FROM orders o JOIN branches b ON b.id = o.branch_id
WHERE o.checkout_id = ? AND o.id <> ? ORDER BY o.id`, o.CheckoutID, o.ID).Scan(&o.Siblings).Error
}
