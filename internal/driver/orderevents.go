package driver

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/usecase"
)

// orderChannel is what the notify_order_event trigger sends on.
const orderChannel = "order_events"

var _ usecase.OrderEvents = (*OrderEvents)(nil)

// OrderEvents passes PostgreSQL's order notifications on to whoever watches
// the order. One connection of its own listens for the whole process, so
// open order pages cost no database connections, and every API instance hears
// about every change.
type OrderEvents struct {
	dsn string

	mu       sync.Mutex
	watchers map[string]map[chan struct{}]struct{}
	all      map[chan string]struct{}
	closed   bool
}

func NewOrderEvents(dsn string) *OrderEvents {
	return &OrderEvents{dsn: dsn, watchers: map[string]map[chan struct{}]struct{}{}, all: map[chan string]struct{}{}}
}

func (e *OrderEvents) Watch(orderID string) (<-chan struct{}, func()) {
	// One waiting signal is enough: it says "look again", not what changed.
	ch := make(chan struct{}, 1)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		close(ch)
		return ch, func() {}
	}
	if e.watchers[orderID] == nil {
		e.watchers[orderID] = map[chan struct{}]struct{}{}
	}
	e.watchers[orderID][ch] = struct{}{}
	return ch, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.watchers[orderID], ch)
		if len(e.watchers[orderID]) == 0 {
			delete(e.watchers, orderID)
		}
	}
}

// allBuffer is how many changes a slow reader of WatchAll may fall behind.
const allBuffer = 64

func (e *OrderEvents) WatchAll() (<-chan string, func()) {
	// One place more than tell uses: the "missed some" mark always fits.
	ch := make(chan string, allBuffer+1)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		close(ch)
		return ch, func() {}
	}
	e.all[ch] = struct{}{}
	return ch, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.all, ch)
	}
}

// tell never blocks; the lock makes it the only sender. Once the buffer is
// full the reader is told to look again, and hears nothing more until it reads.
func tell(ch chan string, orderID string) {
	switch n := len(ch); {
	case n < allBuffer:
		ch <- orderID
	case n == allBuffer:
		ch <- ""
	}
}

// Run listens until ctx ends, reconnecting when the connection drops, then
// closes every watcher's channel so open streams do not hold up a shutdown.
func (e *OrderEvents) Run(ctx context.Context) {
	defer e.close()
	const minWait, maxWait = time.Second, 30 * time.Second
	wait := minWait
	for ctx.Err() == nil {
		connected, err := e.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			wait = minWait
		}
		logger.Warn("order events: listening stopped, reconnecting", "error", err, "wait", wait.String())
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(wait*2, maxWait)
	}
}

func (e *OrderEvents) listen(ctx context.Context) (connected bool, err error) {
	conn, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		return false, err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+orderChannel); err != nil {
		return false, err
	}
	// Whatever happened while nobody listened: everyone looks again.
	e.signalAll()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return true, err
		}
		e.signal(n.Payload)
	}
}

func (e *OrderEvents) signal(orderID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for ch := range e.watchers[orderID] {
		poke(ch)
	}
	for ch := range e.all {
		tell(ch, orderID)
	}
}

func (e *OrderEvents) signalAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, set := range e.watchers {
		for ch := range set {
			poke(ch)
		}
	}
	for ch := range e.all {
		tell(ch, "")
	}
}

// poke never blocks: a watcher that has not looked yet will see this change too.
func poke(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (e *OrderEvents) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	for _, set := range e.watchers {
		for ch := range set {
			close(ch)
		}
	}
	for ch := range e.all {
		close(ch)
	}
	e.watchers, e.all = map[string]map[chan struct{}]struct{}{}, map[chan string]struct{}{}
}
