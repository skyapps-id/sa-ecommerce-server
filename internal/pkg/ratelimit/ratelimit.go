// Package ratelimit counts attempts per key in fixed windows, in memory. It is
// per process: run one server instance, or move the counts to Redis (RFC 0006).
package ratelimit

import (
	"sync"
	"time"

	"sa-ecommerce/server/internal/pkg/clock"
)

// Limiter allows Max hits per key within Window.
type Limiter struct {
	Max    int
	Window time.Duration

	mu      sync.Mutex
	entries map[string]entry
	sweep   time.Time
}

type entry struct {
	count int
	reset time.Time
}

func New(max int, window time.Duration) *Limiter {
	return &Limiter{Max: max, Window: window, entries: map[string]entry{}}
}

// Blocked reports whether key used up its window, and how long until it resets.
func (l *Limiter) Blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := clock.Now()
	e, ok := l.entries[key]
	if !ok || !now.Before(e.reset) {
		return false, 0
	}
	if e.count >= l.Max {
		return true, e.reset.Sub(now)
	}
	return false, 0
}

// Hit counts one attempt for key.
func (l *Limiter) Hit(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := clock.Now()
	l.prune(now)
	e, ok := l.entries[key]
	if !ok || !now.Before(e.reset) {
		e = entry{reset: now.Add(l.Window)}
	}
	e.count++
	l.entries[key] = e
}

// Reset forgets key, e.g. after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// prune drops expired windows at most once per Window, so memory stays bounded.
func (l *Limiter) prune(now time.Time) {
	if now.Before(l.sweep) {
		return
	}
	for k, e := range l.entries {
		if !now.Before(e.reset) {
			delete(l.entries, k)
		}
	}
	l.sweep = now.Add(l.Window)
}
