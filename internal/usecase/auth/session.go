package auth

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/token"
)

const maxUserAgentLen = 300

// newSession stores a session and returns the raw token, shown once.
func (u *Usecase) newSession(ctx context.Context, tx *gorm.DB, subjectType, subjectID string,
	ttl time.Duration, client entity.Client) (*entity.SessionToken, error) {
	raw, hash, err := token.New()
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	ua := client.UserAgent
	if len(ua) > maxUserAgentLen {
		ua = ua[:maxUserAgentLen]
	}
	s := &entity.Session{TokenHash: hash, SubjectType: subjectType, SubjectID: subjectID,
		UserAgent: ua, IP: client.IP, ExpiresAt: now.Add(ttl), LastUsedAt: now}
	if err := u.sessions.Create(ctx, tx, s); err != nil {
		return nil, err
	}
	return &entity.SessionToken{Token: raw, ExpiresAt: s.ExpiresAt}, nil
}

// session finds a live session of subjectType and slides its expiry forward
// once less than half of ttl is left (RFC 0006 S5).
func (u *Usecase) session(ctx context.Context, raw, subjectType string, ttl time.Duration) (*entity.Session, bool, error) {
	if raw == "" {
		return nil, false, errUnauthorized()
	}
	s, err := u.sessions.FindByHash(ctx, token.Hash(raw))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, errUnauthorized()
	}
	if err != nil {
		return nil, false, internal(ctx, "failed to load session", err)
	}
	if s.SubjectType != subjectType {
		return nil, false, errUnauthorized()
	}
	now := clock.Now()
	if !now.Before(s.ExpiresAt) {
		if err := u.sessions.DeleteByHash(ctx, s.TokenHash); err != nil {
			logger.WarnCtx(ctx, "failed to delete expired session", "error", err)
		}
		return nil, false, errUnauthorized()
	}
	if s.ExpiresAt.Sub(now) >= ttl/2 {
		return s, false, nil
	}
	s.ExpiresAt, s.LastUsedAt = now.Add(ttl), now
	if err := u.sessions.Extend(ctx, s.ID, s.ExpiresAt, s.LastUsedAt); err != nil {
		return nil, false, internal(ctx, "failed to extend session", err)
	}
	return s, true, nil
}

// signedIn finishes a successful login: old sessions go, a new one starts.
func (u *Usecase) signedIn(ctx context.Context, subjectType, subjectID string, ttl time.Duration,
	client entity.Client) (*entity.SessionToken, error) {
	now := clock.Now()
	if err := u.sessions.DeleteExpired(ctx, subjectType, subjectID, now); err != nil {
		logger.WarnCtx(ctx, "failed to delete expired sessions", "error", err)
	}
	tok, err := u.newSession(ctx, nil, subjectType, subjectID, ttl, client)
	if err != nil {
		return nil, internal(ctx, "failed to create session", err)
	}
	return tok, nil
}

func (u *Usecase) Logout(ctx context.Context, raw string) error {
	if raw == "" {
		return nil
	}
	if err := u.sessions.DeleteByHash(ctx, token.Hash(raw)); err != nil {
		return internal(ctx, "failed to delete session", err)
	}
	return nil
}
