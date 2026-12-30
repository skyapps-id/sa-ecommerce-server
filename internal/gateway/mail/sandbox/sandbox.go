// Package sandbox keeps emails in memory instead of sending them, to read at
// /v1/sandbox/emails (development only: they hold links into accounts).
package sandbox

import (
	"context"
	"sync"
	"time"

	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/mail"
)

// keep is how many emails the mailbox holds.
const keep = 100

var _ mail.Sender = (*Mailbox)(nil)

type Item struct {
	mail.Message
	At time.Time
}

type Mailbox struct {
	mu    sync.Mutex
	items []Item
}

func New() *Mailbox { return &Mailbox{} }

func (*Mailbox) Name() string { return "sandbox" }

func (b *Mailbox) Send(_ context.Context, m mail.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.items = append([]Item{{m, clock.Now()}}, b.items[:min(len(b.items), keep-1)]...)
	return nil
}

// List is newest first; to keeps one address's, empty keeps all.
func (b *Mailbox) List(to string) []Item {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Item{}
	for _, it := range b.items {
		if to == "" || it.To == to {
			out = append(out, it)
		}
	}
	return out
}

func (b *Mailbox) Find(id string) (Item, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, it := range b.items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}
