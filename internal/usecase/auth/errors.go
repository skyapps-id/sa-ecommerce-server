package auth

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
)

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func errUnauthorized() error {
	return apperror.New(apperror.Unauthorized, "sign in required")
}

// errBadCredentials never says which part was wrong.
func errBadCredentials() error {
	return apperror.New(apperror.InvalidCredentials, "email or password is incorrect")
}

func errEmailTaken() error {
	return apperror.New(apperror.EmailTaken, "email is already registered").
		WithDetails(map[string]string{"email": "taken"})
}

// errTooMany carries retry_after (seconds) for the Retry-After header.
func errTooMany(wait time.Duration) error {
	secs := int(math.Ceil(wait.Seconds()))
	return apperror.New(apperror.TooManyAttempts, "too many attempts, try again later").
		WithDetails(map[string]string{"retry_after": strconv.Itoa(max(secs, 1))})
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

func notFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// touch runs a best-effort bookkeeping write; failure never blocks sign-in.
func (u *Usecase) touch(ctx context.Context, fn func() error) {
	if err := fn(); err != nil {
		logger.WarnCtx(ctx, "failed to record login time", "error", err)
	}
}
