package migration

import "database/sql"

func productReviewsMigration() Migration {
	return Migration{
		Version:     "2026122916",
		Description: "create product reviews and their trigger-maintained rating totals",
		Up: func(tx *sql.Tx) error {
			return exec(tx, `
-- What a shopper thinks of one ordered item (RFC 0016). Who wrote it, the
-- options and the order number are read from the order. A sold product cannot
-- be deleted, so reviews never lose theirs.
CREATE TABLE product_reviews (
    id            uuid        PRIMARY KEY,
    order_item_id uuid        NOT NULL UNIQUE REFERENCES order_items (id) ON DELETE CASCADE,
    product_id    uuid        NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
    rating        smallint    NOT NULL CHECK (rating BETWEEN 1 AND 5),
    comment       text        NOT NULL DEFAULT '',
    -- The store took it off the product page; it no longer counts either.
    is_hidden     boolean     NOT NULL DEFAULT false,
    reply         text        NOT NULL DEFAULT '',
    replied_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
-- The product page: newest first, all stars, one of them, or sorted by stars.
CREATE INDEX idx_product_reviews_shown ON product_reviews (product_id, created_at DESC, id DESC) WHERE NOT is_hidden;
CREATE INDEX idx_product_reviews_shown_rating ON product_reviews (product_id, rating, created_at DESC, id DESC) WHERE NOT is_hidden;
CREATE INDEX idx_product_reviews_created ON product_reviews (created_at DESC, id DESC);

-- Visible reviews per product and star, so no page counts them.
CREATE TABLE product_rating_totals (
    product_id uuid   PRIMARY KEY REFERENCES products (id) ON DELETE CASCADE,
    star1      bigint NOT NULL DEFAULT 0,
    star2      bigint NOT NULL DEFAULT 0,
    star3      bigint NOT NULL DEFAULT 0,
    star4      bigint NOT NULL DEFAULT 0,
    star5      bigint NOT NULL DEFAULT 0
);

CREATE FUNCTION product_reviews_count() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'INSERT' AND NOT OLD.is_hidden THEN
        UPDATE product_rating_totals
        SET star1 = star1 - (OLD.rating = 1)::int, star2 = star2 - (OLD.rating = 2)::int,
            star3 = star3 - (OLD.rating = 3)::int, star4 = star4 - (OLD.rating = 4)::int,
            star5 = star5 - (OLD.rating = 5)::int
        WHERE product_id = OLD.product_id;
    END IF;
    IF TG_OP <> 'DELETE' AND NOT NEW.is_hidden THEN
        INSERT INTO product_rating_totals AS t (product_id, star1, star2, star3, star4, star5)
        VALUES (NEW.product_id, (NEW.rating = 1)::int, (NEW.rating = 2)::int, (NEW.rating = 3)::int,
                (NEW.rating = 4)::int, (NEW.rating = 5)::int)
        ON CONFLICT (product_id) DO UPDATE
            SET star1 = t.star1 + EXCLUDED.star1, star2 = t.star2 + EXCLUDED.star2,
                star3 = t.star3 + EXCLUDED.star3, star4 = t.star4 + EXCLUDED.star4,
                star5 = t.star5 + EXCLUDED.star5;
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER trg_product_reviews_count AFTER INSERT OR DELETE OR UPDATE OF rating, is_hidden ON product_reviews
    FOR EACH ROW EXECUTE FUNCTION product_reviews_count();
`)
		},
		Down: func(tx *sql.Tx) error {
			return exec(tx, `
DROP TABLE IF EXISTS product_reviews;
DROP TABLE IF EXISTS product_rating_totals;
DROP FUNCTION IF EXISTS product_reviews_count();
`)
		},
	}
}
