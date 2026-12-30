package order

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/payment"
)

// Asking the gateway (RFC 0022 §2): callbacks get lost, and a development
// server has no public address to receive them.

const (
	// payCheckFrom: DOKU knows a payment's state a minute after it was made.
	payCheckFrom = time.Minute
	payCheckFor  = 48 * time.Hour
	// payCheckAfterExpiry: money sent in the last moments still arrives.
	payCheckAfterExpiry = time.Hour
	payCheckBatch       = 200
	payCheckPerRound    = 30
)

// payCheckEvery is often while the shopper is likely paying, then seldom.
func payCheckEvery(age time.Duration) time.Duration {
	if age < 15*time.Minute {
		return 2 * time.Minute
	}
	return 15 * time.Minute
}

// checkTimes remembers when each attempt was asked about. It is lost on a
// restart and not shared between servers: that only asks once more.
type checkTimes struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// due keeps the attempts whose turn it is and forgets the ones gone from the list.
func (c *checkTimes) due(list []entity.Payment, now time.Time, limit int) []entity.Payment {
	c.mu.Lock()
	defer c.mu.Unlock()
	keep, out := make(map[string]time.Time, len(list)), []entity.Payment{}
	for _, p := range list {
		at := c.last[p.ID]
		if len(out) < limit && now.Sub(at) >= payCheckEvery(now.Sub(p.CreatedAt)) {
			at = now
			out = append(out, p)
		}
		keep[p.ID] = at
	}
	c.last = keep
	return out
}

func (u *Usecase) CheckPayments(ctx context.Context) (int, error) {
	now := clock.Now()
	askers, list := map[string]payment.StatusChecker{}, []entity.Payment{}
	for _, g := range u.Gateways.All() {
		asker, ok := g.(payment.StatusChecker)
		if !ok {
			continue
		}
		open, err := u.Payments.Unsettled(ctx, g.Name(), now.Add(-payCheckFor), now.Add(-payCheckFrom),
			now.Add(-payCheckAfterExpiry), payCheckBatch)
		if err != nil {
			return 0, internal(ctx, "failed to list open payments", err)
		}
		askers[g.Name()], list = asker, append(list, open...)
	}
	due := u.checks.due(list, now, payCheckPerRound)
	for _, p := range due {
		ev, err := askers[p.Provider].CheckStatus(ctx, p.InvoiceNo)
		if errors.Is(err, payment.ErrUnknownInvoice) {
			continue // The shopper has not chosen a channel on the gateway's page.
		}
		if err != nil {
			logger.WarnCtx(ctx, "asking about a payment failed", "invoice", p.InvoiceNo, "error", err)
			continue
		}
		if ev.Status == payment.StatusPending || ev.Status == payment.StatusExpired && p.Status == entity.PaymentExpired {
			continue
		}
		u.applyAnswer(ctx, p.Provider, ev)
	}
	return len(due), nil
}

// applyAnswer keeps the answer beside the callbacks, then applies it like one.
func (u *Usecase) applyAnswer(ctx context.Context, provider string, ev *payment.Event) {
	raw, _ := json.Marshal(map[string]string{"source": "status_check", "invoice_no": ev.InvoiceNo, "status": ev.Status,
		"amount": ev.Amount.String(), "method": ev.Method})
	// It came over our own connection to the gateway: as good as signed.
	note := &entity.PaymentNotification{Provider: provider, InvoiceNo: ev.InvoiceNo, Payload: raw, SignatureValid: true}
	if err := u.Payments.RecordNotification(ctx, note); err != nil {
		logger.ErrorCtx(ctx, "failed to record payment answer", "error", err)
		return
	}
	msg := ""
	if err := u.inTx(ctx, func(tx *gorm.DB) error { return u.apply(ctx, tx, provider, ev) }); err != nil {
		msg = err.Error()
		logger.ErrorCtx(ctx, "failed to apply payment answer", "invoice", ev.InvoiceNo, "error", err)
	}
	if err := u.Payments.FinishNotification(ctx, note.ID, clock.Now(), msg); err != nil {
		logger.ErrorCtx(ctx, "failed to mark notification", "error", err)
	}
}
