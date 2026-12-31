package stockdoc

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/barcode"
	"sa-ecommerce/server/internal/repository/model"
)

func (r *Repository) ItemsByCode(ctx context.Context, tx *gorm.DB, codes []string) (map[string]entity.StockItem, error) {
	out := map[string]entity.StockItem{}
	if len(codes) == 0 {
		return out, nil
	}
	barcodes := []string{""}
	for _, c := range codes {
		if barcode.Is(c) {
			barcodes = append(barcodes, barcode.Forms(c)...)
		}
	}
	var rows []struct {
		ID, SKU, Barcode, Name, Label, CategoryID string
	}
	if err := r.conn(ctx, tx).Table("product_variants v").
		Select("v.id, v.sku, COALESCE(v.barcode, '') AS barcode, p.name, p.category_id, "+model.VariantLabelSQL+" AS label").
		Joins("JOIN products p ON p.id = v.product_id").
		Where("v.sku IN ? OR v.barcode IN ?", codes, barcodes).Scan(&rows).Error; err != nil {
		return nil, err
	}
	bySKU, byBarcode := map[string]entity.StockItem{}, map[string]entity.StockItem{}
	for _, x := range rows {
		item := entity.StockItem{VariantID: x.ID, SKU: x.SKU, Name: x.Name, CategoryID: x.CategoryID}
		if x.Label != "" {
			item.Name += " · " + x.Label
		}
		bySKU[x.SKU] = item
		if x.Barcode != "" {
			byBarcode[x.Barcode] = item
		}
	}
	for _, c := range codes {
		if item, ok := bySKU[c]; ok {
			out[c] = item
			continue
		}
		for _, form := range barcode.Forms(c) {
			if item, ok := byBarcode[form]; ok {
				out[c] = item
				break
			}
		}
	}
	return out, nil
}
