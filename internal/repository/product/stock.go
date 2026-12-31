package product

import (
	"context"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

// attachStock sets each variant's sellable stock from the online warehouse
// (RFC 0010 §8), in whole base units, plus its base and extra units.
func attachStock(db *gorm.DB, variants []entity.ProductVariant) error {
	if len(variants) == 0 {
		return nil
	}
	ids := make([]string, len(variants))
	for i, v := range variants {
		ids[i] = v.ID
	}
	var stock []struct {
		VariantID string
		OnHand    decimal.Decimal
		Reserved  decimal.Decimal
	}
	// variant_online_stock is a view, not a table (migration 2026122811).
	if err := db.Raw(`SELECT variant_id, on_hand, reserved FROM variant_online_stock WHERE variant_id IN ?`, ids).
		Scan(&stock).Error; err != nil {
		return err
	}
	var base []struct {
		VariantID string
		Code      string
	}
	if err := db.Raw(`SELECT v.id AS variant_id, u.code FROM product_variants v
JOIN units_of_measure u ON u.id = v.uom_id WHERE v.id IN ?`, ids).Scan(&base).Error; err != nil {
		return err
	}
	var extra []struct {
		ID           string
		VariantID    string
		UomID        string
		Code         string
		Name         string
		AllowDecimal bool
		Factor       decimal.Decimal
	}
	if err := db.Raw(`SELECT vu.id, vu.variant_id, vu.uom_id, u.code, u.name, u.allow_decimal, vu.factor
FROM product_variant_units vu JOIN units_of_measure u ON u.id = vu.uom_id
WHERE vu.variant_id IN ? ORDER BY vu.factor, u.code`, ids).Scan(&extra).Error; err != nil {
		return err
	}
	byID := make(map[string]*entity.ProductVariant, len(variants))
	for i := range variants {
		v := &variants[i]
		v.StockOnHand, v.StockReserved, v.Units = 0, 0, []entity.VariantUnit{}
		byID[v.ID] = v
	}
	for _, s := range stock {
		if v := byID[s.VariantID]; v != nil {
			// Online sales are in whole base units.
			v.StockOnHand = int(s.OnHand.Floor().IntPart())
			v.StockReserved = int(s.Reserved.Ceil().IntPart())
		}
	}
	for _, b := range base {
		if v := byID[b.VariantID]; v != nil {
			v.UnitCode = b.Code
		}
	}
	for _, x := range extra {
		if v := byID[x.VariantID]; v != nil {
			v.Units = append(v.Units, entity.VariantUnit{ID: x.ID, UnitID: x.UomID, UnitCode: x.Code, UnitName: x.Name,
				AllowDecimal: x.AllowDecimal, Factor: x.Factor})
		}
	}
	return nil
}

func hasMovements(db *gorm.DB, productID string) (bool, error) {
	var ok bool
	err := db.Raw(`SELECT EXISTS (SELECT 1 FROM stock_movements m JOIN product_variants v ON v.id = m.variant_id
WHERE v.product_id = ?)`, productID).Scan(&ok).Error
	return ok, err
}

// baseUnit is the unit a variant counts in when none is given.
func baseUnit(db *gorm.DB) (string, error) {
	var ids []string
	err := db.Model(&model.Unit{}).Where("upper(code) = 'PCS'").Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return "", gorm.ErrRecordNotFound
	}
	return ids[0], nil
}

func (r *Repository) ReplaceVariantUnits(ctx context.Context, tx *gorm.DB, variantID string, units []entity.VariantUnit) error {
	db := tx.WithContext(ctx)
	if err := db.Where("variant_id = ?", variantID).Delete(&model.VariantUnit{}).Error; err != nil {
		return err
	}
	if len(units) == 0 {
		return nil
	}
	now := clock.Now()
	rows := make([]model.VariantUnit, len(units))
	for i, u := range units {
		rows[i] = model.VariantUnit{ID: utils.NewID(), VariantID: variantID, UomID: u.UnitID, Factor: u.Factor,
			CreatedAt: now, UpdatedAt: now}
	}
	return db.Create(&rows).Error
}
