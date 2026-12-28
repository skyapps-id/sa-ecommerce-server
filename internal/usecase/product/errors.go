package product

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
)

func errNotFound() error { return apperror.New(apperror.ProductNotFound, "product not found") }

func errVariantNotFound() error {
	return apperror.New(apperror.VariantNotFound, "variant not found")
}

func errSlugTaken() error {
	return apperror.New(apperror.ProductSlugTaken, "product slug already used").
		WithDetails(map[string]string{"slug": "taken"})
}

func errSKUTaken(field string) error {
	return apperror.New(apperror.VariantSKUTaken, "variant sku already used").
		WithDetails(map[string]string{field: "taken"})
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

// isForeignKeyViolation detects deletes of rows still referenced (SQLSTATE 23503).
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// uniqueViolation returns the violated constraint (SQLSTATE 23505), or "".
func uniqueViolation(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName
	}
	return ""
}

// saveError turns a write that lost a race with another request into the
// answer the earlier checks would have given.
func saveError(ctx context.Context, msg string, err error) error {
	switch uniqueViolation(err) {
	case "uq_products_slug":
		return errSlugTaken()
	case "uq_product_variants_sku":
		return errSKUTaken("variants")
	case "uq_product_variants_options":
		return invalid("variants", "two variants have the same options")
	}
	return internal(ctx, msg, err)
}
