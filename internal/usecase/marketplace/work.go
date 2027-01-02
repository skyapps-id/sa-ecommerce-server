package marketplace

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/marketplace"
	"sa-ecommerce/server/internal/ports/repository"
)

const (
	// pullEvery finds the orders whose push never came.
	pullEvery    = 5 * time.Minute
	pullOverlap  = 10 * time.Minute
	firstPull    = 15 * 24 * time.Hour
	productEvery = 24 * time.Hour
	// tokenMargin gets a new token before the old one ends.
	tokenMargin = 10 * time.Minute

	jobBatch = 20
	jobLease = 3 * time.Minute

	stockBatch = 200
	stockRetry = time.Hour
)

// --- Access ------------------------------------------------------------------------

// access is a connected shop with a token that works.
func (u *Usecase) access(ctx context.Context, shopID string) (*entity.MarketplaceShop, marketplace.Client, marketplace.Access, error) {
	var a marketplace.Access
	c, mode, err := u.client(ctx)
	if err != nil {
		return nil, nil, a, err
	}
	s, err := u.shop(ctx, nil, shopID, false)
	if err != nil {
		return nil, nil, a, err
	}
	gone := apperror.New(apperror.MarketplaceNotConnected, "the shop is not connected")
	if c == nil || s.Mode != mode || s.Status != entity.MarketConnected {
		return nil, nil, a, gone
	}
	valid := func() bool {
		if s.AccessExpiresAt == nil || s.AccessExpiresAt.Before(clock.Now().Add(tokenMargin)) {
			return false
		}
		a.Token, err = u.box.Open(tokenField("access", s.ExternalID), s.AccessToken)
		return err == nil
	}
	a.ShopID = s.ExternalID
	if valid() {
		return s, c, a, nil
	}
	// A refresh token works once, so only one may use it: the shop stays locked
	// until the new one is saved.
	var refusal error
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if s, err = u.shop(ctx, tx, shopID, true); err != nil {
			return err
		}
		if s.Status != entity.MarketConnected {
			return gone
		}
		if valid() {
			return nil
		}
		refresh, err := u.box.Open(tokenField("refresh", s.ExternalID), s.RefreshToken)
		if err != nil {
			// Sealed with another SETTINGS_SECRET.
			refusal = &marketplace.Error{Code: "token_unreadable", Message: "connect the shop again", Revoked: true}
			return nil
		}
		t, err := c.Refresh(ctx, s.ExternalID, refresh)
		if err != nil {
			refusal = err
			return nil
		}
		u.seal(s, t)
		a.Token = t.Access
		return u.Repo.UpdateShop(ctx, tx, s.ID, map[string]any{"access_token": s.AccessToken, "refresh_token": s.RefreshToken,
			"access_expires_at": s.AccessExpiresAt})
	})
	if err != nil {
		return nil, nil, a, err
	}
	if refusal != nil {
		return nil, nil, a, u.failed(ctx, s, refusal)
	}
	return s, c, a, nil
}

// failed looks at what the platform answered and passes it on: a shop whose
// permission is gone stops until it is connected again.
func (u *Usecase) failed(ctx context.Context, s *entity.MarketplaceShop, err error) error {
	var no *marketplace.Error
	if !errors.As(err, &no) {
		return err
	}
	switch {
	case no.Revoked:
		u.note(ctx, s.ID, map[string]any{"status": string(entity.MarketExpired), "last_error": no.Error(), "last_error_at": clock.Now()})
	case no.Stale:
		u.note(ctx, s.ID, map[string]any{"access_expires_at": nil})
	}
	return err
}

func (u *Usecase) note(ctx context.Context, shopID string, fields map[string]any) {
	if err := u.Repo.UpdateShop(ctx, nil, shopID, fields); err != nil {
		logger.ErrorCtx(ctx, "failed to save the shop's state", "shop", shopID, "error", err)
	}
}

// --- Push --------------------------------------------------------------------------

func (u *Usecase) Push(ctx context.Context, signature string, body []byte) (bool, error) {
	ctx = branch.Everywhere(ctx)
	c, mode, err := u.client(ctx)
	if err != nil {
		return false, err
	}
	if c == nil {
		return false, nil
	}
	p, err := c.ReadPush(signature, u.cfg.PublicURL+PushPath, body)
	if errors.Is(err, marketplace.ErrSignature) {
		return false, nil
	}
	if err != nil || p == nil {
		return true, err
	}
	shops, err := u.Repo.ConnectedIDs(ctx, mode)
	if err != nil {
		return true, internal(ctx, "failed to read shops", err)
	}
	for _, external := range p.ShopIDs {
		id := shops[external]
		if id == "" {
			continue
		}
		if p.Revoked {
			u.note(ctx, id, map[string]any{"status": string(entity.MarketExpired), "last_error": "shop_deauthorized: the owner took the permission back",
				"last_error_at": clock.Now()})
			continue
		}
		// Only which order: what became of it is read from the platform.
		if err := u.Repo.Enqueue(ctx, nil, id, []string{p.Number}, clock.Now()); err != nil {
			return true, internal(ctx, "failed to queue the order", err)
		}
	}
	return true, nil
}

// --- Worker ------------------------------------------------------------------------

func (u *Usecase) Work(ctx context.Context) {
	ctx = branch.Everywhere(ctx)
	c, mode, err := u.client(ctx)
	if err != nil || c == nil {
		return
	}
	u.syncProducts(ctx, mode)
	u.pullOrders(ctx, mode)
	u.runJobs(ctx, mode)
	u.readWallets(ctx, mode)
	_ = u.retryHeld(ctx, "")
	u.sendStock(ctx, mode)
}

// shopFailed keeps the error for the dashboard; the shop rests a while.
func (u *Usecase) shopFailed(ctx context.Context, s *entity.MarketplaceShop, what string, err error, fields map[string]any) {
	logger.WarnCtx(ctx, what, "shop", s.ExternalID, "error", err)
	fields["last_error"], fields["last_error_at"] = err.Error(), clock.Now()
	u.note(ctx, s.ID, fields)
}

func (u *Usecase) syncProducts(ctx context.Context, mode string) {
	now := clock.Now()
	shops, err := u.Repo.WantProducts(ctx, mode, now.Add(-productEvery), now)
	if err != nil {
		_ = internal(ctx, "failed to read shops", err)
		return
	}
	for i := range shops {
		if err := u.syncShopProducts(ctx, &shops[i]); err != nil {
			u.shopFailed(ctx, &shops[i], "failed to read marketplace products", err, map[string]any{"products_wanted": true})
		}
	}
}

func (u *Usecase) syncShopProducts(ctx context.Context, s *entity.MarketplaceShop) error {
	s, c, a, err := u.access(ctx, s.ID)
	if err != nil {
		return err
	}
	at := clock.Now()
	list, err := c.Listings(ctx, a)
	if err != nil {
		return u.failed(ctx, s, err)
	}
	rows := make([]entity.MarketplaceListing, len(list))
	for i, l := range list {
		rows[i] = entity.MarketplaceListing{ItemID: l.ItemID, ModelID: l.ModelID, Name: l.Name, Variation: l.Variation, SKU: l.SKU,
			ImageURL: l.ImageURL, Status: l.Status, Price: l.Price, Stock: l.Stock}
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error { return u.Repo.SaveListings(ctx, tx, s.ID, at, rows) })
}

func (u *Usecase) pullOrders(ctx context.Context, mode string) {
	now := clock.Now()
	shops, err := u.Repo.WantOrders(ctx, mode, now.Add(-pullEvery), now)
	if err != nil {
		_ = internal(ctx, "failed to read shops", err)
		return
	}
	for i := range shops {
		if err := u.pullShop(ctx, shops[i].ID, now); err != nil {
			u.shopFailed(ctx, &shops[i], "failed to read marketplace orders", err, map[string]any{})
		}
	}
}

func (u *Usecase) pullShop(ctx context.Context, id string, now time.Time) error {
	s, c, a, err := u.access(ctx, id)
	if err != nil {
		return err
	}
	from := s.ConnectedAt.Add(-firstPull)
	if s.OrdersSyncedAt != nil {
		from = s.OrdersSyncedAt.Add(-pullOverlap)
	}
	numbers, err := c.Changed(ctx, a, from, now)
	if err != nil {
		return u.failed(ctx, s, err)
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.Repo.Enqueue(ctx, tx, id, numbers, now); err != nil {
			return err
		}
		return u.Repo.UpdateShop(ctx, tx, id, map[string]any{"orders_synced_at": now, "last_error": "", "last_error_at": nil})
	})
}

func (u *Usecase) runJobs(ctx context.Context, mode string) {
	for ctx.Err() == nil {
		now := clock.Now()
		jobs, err := u.Repo.Jobs(ctx, mode, now, now.Add(jobLease), jobBatch)
		if err != nil {
			_ = internal(ctx, "failed to read marketplace jobs", err)
			return
		}
		for _, j := range jobs {
			if err := u.runJob(ctx, j); err != nil {
				_ = internal(ctx, "failed to save a marketplace job", err)
			}
		}
		if len(jobs) < jobBatch {
			return
		}
	}
}

func (u *Usecase) runJob(ctx context.Context, j repository.MarketplaceJob) error {
	err := u.refresh(ctx, j.ShopID, j.Number)
	if err == nil || errors.Is(err, marketplace.ErrNotFound) {
		return u.Repo.JobDone(ctx, j)
	}
	// 1, 2, 4 … minutes, up to 2 hours.
	wait := min(time.Minute<<min(j.Attempts, 7), 2*time.Hour)
	if !errors.Is(err, errNotPaid) {
		logger.WarnCtx(ctx, "failed to take a marketplace order", "number", j.Number, "attempt", j.Attempts+1, "error", err)
	}
	return u.Repo.JobFailed(ctx, j, err.Error(), clock.Now().Add(wait))
}

// sendStock gives the marketplace the stock that changed, for the shops that
// asked for it.
func (u *Usecase) sendStock(ctx context.Context, mode string) {
	shops, err := u.Repo.Shops(ctx)
	if err != nil {
		_ = internal(ctx, "failed to read shops", err)
		return
	}
	for i := range shops {
		s := &shops[i]
		if s.Mode != mode || s.Status != entity.MarketConnected || !s.PushStock {
			continue
		}
		if err := u.sendShopStock(ctx, s); err != nil {
			u.shopFailed(ctx, s, "failed to send stock to the marketplace", err, map[string]any{})
		}
	}
}

func (u *Usecase) sendShopStock(ctx context.Context, s *entity.MarketplaceShop) error {
	now := clock.Now()
	list, err := u.Repo.StockToSend(ctx, s.ID, now, stockBatch)
	if err != nil || len(list) == 0 {
		return err
	}
	_, c, a, err := u.access(ctx, s.ID)
	if err != nil {
		return err
	}
	for len(list) > 0 {
		n := 1
		for n < len(list) && list[n].ItemID == list[0].ItemID {
			n++
		}
		item := list[:n]
		list = list[n:]
		levels := make([]marketplace.StockLevel, n)
		for i, l := range item {
			levels[i] = marketplace.StockLevel{ModelID: l.ModelID, Stock: l.Available}
		}
		refused, err := c.SetStock(ctx, a, item[0].ItemID, levels)
		if err != nil {
			var no *marketplace.Error
			if !errors.As(err, &no) || no.Limited || no.Revoked || no.Stale {
				return u.failed(ctx, s, err)
			}
			// This item only; the others go on.
			refused = map[string]string{}
			for _, l := range item {
				refused[l.ModelID] = no.Error()
			}
		}
		for _, l := range item {
			stock, retry := &l.Available, (*time.Time)(nil)
			reason := refused[l.ModelID]
			if reason != "" {
				at := now.Add(stockRetry)
				stock, retry = nil, &at
			}
			if err := u.Repo.SetListingStock(ctx, l.ListingID, stock, reason, retry); err != nil {
				return err
			}
		}
	}
	return nil
}
