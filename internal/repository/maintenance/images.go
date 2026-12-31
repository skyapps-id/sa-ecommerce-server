package maintenance

import (
	"context"
	"regexp"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/ports/repository"
)

var _ repository.ImageLinkRepository = (*Repository)(nil)

// imageColumns hold image links. Logs and sent emails keep the ones they had.
var imageColumns = []struct {
	table, column string
	json          bool
}{
	{"product_images", "url", false},
	{"banners", "image_url", false},
	{"banners", "mobile_image_url", false},
	{"banners", "translations", true},
	{"store_settings", "value", true},
	{"delivery_stops", "photo_url", false},
	{"order_items", "image_url", false},
}

func (r *Repository) ImageKeys(ctx context.Context, base string) ([]string, error) {
	pattern := regexp.QuoteMeta(base) + `/(products/[0-9a-z/-]+\.[a-z]+)`
	seen := map[string]bool{}
	var out []string
	for _, c := range append(imageColumns[:len(imageColumns):len(imageColumns)], struct {
		table, column string
		json          bool
	}{"product_snapshots", "content", true}) {
		var keys []string
		if err := r.db.WithContext(ctx).Raw("SELECT DISTINCT (regexp_matches("+c.column+"::text, ?, 'g'))[1] FROM "+c.table+
			" WHERE strpos("+c.column+"::text, ?) > 0", pattern, base+"/products/").Scan(&keys).Error; err != nil {
			return nil, err
		}
		for _, k := range keys {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out, nil
}

func (r *Repository) Rebase(ctx context.Context, from, to string) error {
	from, to = from+"/products/", to+"/products/"
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, c := range imageColumns {
			set := "replace(" + c.column + ", ?, ?)"
			if c.json {
				set = "replace(" + c.column + "::text, ?, ?)::jsonb"
			}
			if err := tx.Exec("UPDATE "+c.table+" SET "+c.column+" = "+set+" WHERE strpos("+c.column+"::text, ?) > 0",
				from, to, from).Error; err != nil {
				return err
			}
		}
		// A product may have this very snapshot with the new links already: its
		// orders then share that one.
		if err := tx.Exec(`
WITH twins AS (
  SELECT old.id AS old_id, twin.id AS new_id FROM product_snapshots old
  JOIN product_snapshots twin ON twin.product_id = old.product_id
   AND twin.content_hash = md5((replace(old.content::text, ?, ?)::jsonb)::text)
  WHERE strpos(old.content::text, ?) > 0)
UPDATE order_item_snapshots s SET snapshot_id = twins.new_id FROM twins WHERE s.snapshot_id = twins.old_id`,
			from, to, from).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
DELETE FROM product_snapshots old USING product_snapshots twin
WHERE strpos(old.content::text, ?) > 0 AND twin.product_id = old.product_id AND twin.id <> old.id
  AND twin.content_hash = md5((replace(old.content::text, ?, ?)::jsonb)::text)
  AND NOT EXISTS (SELECT 1 FROM order_item_snapshots s WHERE s.snapshot_id = old.id)`, from, from, to).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE product_snapshots SET content = replace(content::text, ?, ?)::jsonb WHERE strpos(content::text, ?) > 0",
			from, to, from).Error
	})
}
