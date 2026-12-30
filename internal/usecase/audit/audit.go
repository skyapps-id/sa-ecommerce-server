// Package audit keeps the log of changes made from the dashboard (RFC 0021).
package audit

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.AuditUsecase = (*Usecase)(nil)

const (
	maxQueryLen = 100
	maxTextLen  = 300
	// writeFor bounds a write that no longer hangs on the request.
	writeFor = 5 * time.Second
)

type Usecase struct {
	repo repository.AuditRepository
}

func NewUsecase(repo repository.AuditRepository) *Usecase { return &Usecase{repo: repo} }

func (u *Usecase) Record(ctx context.Context, l entity.AuditLog) {
	// The change is made: a reader who left must not keep it out of the log.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeFor)
	defer cancel()
	l.OccurredAt = clock.Now()
	l.Label, l.UserAgent = cut(l.Label), cut(l.UserAgent)
	if err := u.repo.Create(ctx, &l); err != nil {
		logger.ErrorCtx(ctx, "failed to write audit log", "action", l.Action, "entity_id", l.EntityID,
			"admin_id", l.AdminID, "error", err)
	}
}

// cut keeps text the database takes: not too long, and valid.
func cut(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if utf8.RuneCountInString(s) > maxTextLen {
		s = string([]rune(s)[:maxTextLen])
	}
	return s
}

func (u *Usecase) List(ctx context.Context, f entity.AuditFilter) ([]entity.AuditLog, bool, error) {
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Query = strings.TrimSpace(f.Query); utf8.RuneCountInString(f.Query) > maxQueryLen {
		return nil, false, invalid("q", "at most 100 characters")
	}
	if slices.ContainsFunc(f.Users, func(id string) bool { return uuid.Validate(id) != nil }) {
		return nil, false, invalid("user", "unknown user")
	}
	rows, more, err := u.repo.List(ctx, f)
	if err != nil {
		logger.ErrorCtx(ctx, "failed to list audit logs", "error", err)
		return nil, false, apperror.New(apperror.InternalError, "failed to list audit logs").WithCause(err)
	}
	return rows, more, nil
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
