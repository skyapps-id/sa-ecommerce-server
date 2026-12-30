// Package auth signs admins and customers in with opaque database sessions
// (RFC 0006).
package auth

import (
	"time"

	"sa-ecommerce/server/internal/pkg/ratelimit"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.AuthUsecase = (*Usecase)(nil)

// Limits throttles sign-in (RFC 0006 S7). Counts live in this process only.
type Limits struct {
	LoginPerEmail *ratelimit.Limiter
	LoginPerIP    *ratelimit.Limiter
	RegisterPerIP *ratelimit.Limiter
	// Emails with a link, per address and per client.
	LinkPerEmail *ratelimit.Limiter
	LinkPerIP    *ratelimit.Limiter
}

func DefaultLimits() Limits {
	return Limits{
		LoginPerEmail: ratelimit.New(5, 15*time.Minute),
		LoginPerIP:    ratelimit.New(20, 15*time.Minute),
		RegisterPerIP: ratelimit.New(10, time.Hour),
		LinkPerEmail:  ratelimit.New(3, time.Hour),
		LinkPerIP:     ratelimit.New(10, time.Hour),
	}
}

type TTL struct {
	Admin    time.Duration
	Customer time.Duration
}

// LinkDeps is what the links sent by email need (RFC 0020).
type LinkDeps struct {
	Repo repository.CustomerLinkRepository
	Mail usecase.AccountMail
	// Secret signs the links.
	Secret []byte
}

type Usecase struct {
	admins    repository.AdminRepository
	customers repository.CustomerRepository
	sessions  repository.SessionRepository
	tm        usecase.TransactionManager
	ttl       TTL
	limits    Limits
	links     repository.CustomerLinkRepository
	mail      usecase.AccountMail
	secret    []byte
}

func NewUsecase(admins repository.AdminRepository, customers repository.CustomerRepository,
	sessions repository.SessionRepository, tm usecase.TransactionManager, ttl TTL, limits Limits, l LinkDeps) *Usecase {
	return &Usecase{admins: admins, customers: customers, sessions: sessions, tm: tm, ttl: ttl, limits: limits,
		links: l.Repo, mail: l.Mail, secret: l.Secret}
}
