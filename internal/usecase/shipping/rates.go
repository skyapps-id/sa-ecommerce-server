package shipping

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	portshipping "sa-ecommerce/server/internal/ports/shipping"
)

const (
	// rateTTL: the price shown at checkout is the one charged when the shopper
	// orders a little later, and the provider is asked once.
	rateTTL = 5 * time.Minute
	// rateTimeout: checkout goes on with the other options after this.
	rateTimeout = 12 * time.Second
	maxQuotes   = 5000
)

type quoted struct {
	rates []entity.ShippingRate
	until time.Time
}

// rateCache holds recent quotes in memory.
type rateCache struct {
	mu sync.Mutex
	m  map[string]quoted
}

func (c *rateCache) get(key string) ([]entity.ShippingRate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	q, ok := c.m[key]
	if !ok || !clock.Now().Before(q.until) {
		return nil, false
	}
	return slices.Clone(q.rates), true
}

func (c *rateCache) put(key string, rates []entity.ShippingRate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := clock.Now()
	if len(c.m) >= maxQuotes {
		for k, q := range c.m {
			if !now.Before(q.until) {
				delete(c.m, k)
			}
		}
	}
	// Still full of fresh ones: start over rather than grow.
	if c.m == nil || len(c.m) >= maxQuotes {
		c.m = map[string]quoted{}
	}
	c.m[key] = quoted{rates: slices.Clone(rates), until: now.Add(rateTTL)}
}

// quote asks the provider, or repeats its answer to the same question.
func (u *Usecase) quote(ctx context.Context, req portshipping.RateRequest) ([]entity.ShippingRate, error) {
	key := strings.Join([]string{place(req.Origin), place(req.Destination), fmt.Sprint(req.WeightGram),
		req.Value.String(), strings.Join(req.Couriers, ",")}, "|")
	if r, ok := u.rates.get(key); ok {
		return r, nil
	}
	ctx, cancel := context.WithTimeout(ctx, rateTimeout)
	defer cancel()
	r, err := u.carrier.Rates(ctx, req)
	if err != nil {
		return nil, err
	}
	u.rates.put(key, r)
	return r, nil
}

func place(l portshipping.Location) string {
	s := l.PostalCode + "/" + l.RegionCode
	if l.Latitude != nil && l.Longitude != nil {
		s += fmt.Sprintf("/%.5f,%.5f", *l.Latitude, *l.Longitude)
	}
	return s
}
