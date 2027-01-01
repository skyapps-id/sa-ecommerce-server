package loyalty

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.LoyaltyRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) AddPoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error {
	return tx.WithContext(ctx).Exec(`
WITH added AS (
    INSERT INTO point_entries (id, customer_id, order_id, year, points) VALUES (?, ?, ?, ?, ?)
    ON CONFLICT (order_id) DO NOTHING
    RETURNING customer_id, year, points
)
INSERT INTO customer_points AS p (customer_id, year, points)
SELECT customer_id, year, points FROM added
ON CONFLICT (customer_id, year) DO UPDATE SET points = p.points + EXCLUDED.points`,
		utils.NewID(), e.CustomerID, e.OrderID, e.Year, e.Points).Error
}

func (r *Repository) SalePoints(ctx context.Context, tx *gorm.DB, saleID string) (entity.SalePoints, error) {
	var p entity.SalePoints
	err := tx.WithContext(ctx).Raw(`
SELECT sum(points) OVER () AS points, rate, year FROM point_entries WHERE store_sale_id = ?
ORDER BY points > 0 DESC, created_at DESC, id DESC LIMIT 1`, saleID).Scan(&p).Error
	return p, err
}

func (r *Repository) AddSalePoints(ctx context.Context, tx *gorm.DB, e entity.PointEntry) error {
	db := tx.WithContext(ctx)
	if err := db.Exec("INSERT INTO point_entries (id, customer_id, store_sale_id, rate, year, points, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		utils.NewID(), e.CustomerID, e.StoreSaleID, e.Rate, e.Year, e.Points, clock.Now()).Error; err != nil {
		return err
	}
	if e.Points < 0 {
		// Inserting a negative total would break its check before the conflict is seen.
		return db.Exec("UPDATE customer_points SET points = points + ? WHERE customer_id = ? AND year = ?", e.Points, e.CustomerID, e.Year).Error
	}
	return db.Exec(`
INSERT INTO customer_points AS p (customer_id, year, points) VALUES (?, ?, ?)
ON CONFLICT (customer_id, year) DO UPDATE SET points = p.points + EXCLUDED.points`, e.CustomerID, e.Year, e.Points).Error
}

func (r *Repository) Points(ctx context.Context, customerID string, year int) (int, error) {
	var n int
	err := r.db.WithContext(ctx).
		Raw("SELECT points FROM customer_points WHERE customer_id = ? AND year = ?", customerID, year).Scan(&n).Error
	return n, err
}
