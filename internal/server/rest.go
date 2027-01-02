package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/driver"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/router"
)

const shutdownTimeout = 10 * time.Second

// Run serves the API until ctx is cancelled, then drains open requests.
// Call logger.Init first.
func Run(ctx context.Context, cfg *config.Config) error {
	db, err := driver.NewPostgresDB(cfg.DatabaseURL(), cfg.DB.LogLevel)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}

	ctn, err := container.New(cfg, db)
	if err != nil {
		return err
	}
	e := router.NewWithEcho(cfg, ctn)

	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	go runOrderWorker(workerCtx, ctn)
	go runProviderWorker(workerCtx, ctn)
	go runMarketplaceWorker(workerCtx, ctn)
	go runLedgerWorker(workerCtx, ctn)
	go runMailWorker(workerCtx, ctn)
	go runBackupWorker(workerCtx, ctn)
	// Ends with ctx, before Shutdown waits for open requests: that closes the
	// order pages' event streams.
	go ctn.OrderEvents.Run(workerCtx)

	addr := ":" + cfg.ServerPort
	logger.Info("server starting", "app", cfg.AppName, "addr", addr)

	errCh := make(chan error, 1)
	go func() { errCh <- e.Start(addr) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("server shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return e.Shutdown(shutdownCtx)
	}
}

// workerInterval is how often unpaid orders are checked for expiry, and
// delivered ones for completion (RFC 0004 §4).
const workerInterval = time.Minute

// runOrderWorker expires unpaid orders and completes delivered ones until ctx
// ends. It runs inside the API process; several instances are safe because
// rows are taken with SKIP LOCKED.
func runOrderWorker(ctx context.Context, ctn *container.Container) {
	t := time.NewTicker(workerInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// Errors are logged where they happen; the next minute tries again.
			if n, _ := ctn.OrderUsecase.ExpireDue(ctx); n > 0 {
				logger.Info("orders expired", "count", n)
			}
			if n, _ := ctn.OrderUsecase.CompleteDue(ctx); n > 0 {
				logger.Info("orders completed", "count", n)
			}
		}
	}
}

// runProviderWorker asks the payment gateway and the courier about what their
// callbacks may have missed (RFC 0022), until ctx ends. It is apart from the
// order worker: a slow provider must not hold up expiry.
func runProviderWorker(ctx context.Context, ctn *container.Container) {
	t := time.NewTicker(workerInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// Errors are logged where they happen; the next minute tries again.
			// Another server may have changed the providers.
			_ = ctn.ProviderUsecase.Load(ctx)
			_ = ctn.StorageUsecase.Load(ctx)
			_, _ = ctn.OrderUsecase.CheckPayments(ctx)
			_, _ = ctn.OrderUsecase.CheckCouriers(ctx)
		}
	}
}

// marketplaceInterval is how soon an order a marketplace told of is taken, and
// stock that changed is sent there (RFC 0031).
const marketplaceInterval = 5 * time.Second

func runMarketplaceWorker(ctx context.Context, ctn *container.Container) {
	t := time.NewTicker(marketplaceInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			// Errors are logged where they happen, and tried again.
			ctn.MarketplaceUsecase.Work(ctx)
		}
	}
}

// ledgerInterval is how soon a document's journal follows it (RFC 0017 §3).
const ledgerInterval = 5 * time.Second

// runLedgerWorker writes the journals of new documents until ctx ends; with
// several instances, one works at a time.
func runLedgerWorker(ctx context.Context, ctn *container.Container) {
	t := time.NewTicker(ledgerInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for {
				_, more, err := ctn.LedgerUsecase.Sync(ctx)
				if err != nil || !more || ctx.Err() != nil {
					break
				}
			}
		}
	}
}

// mailInterval is how soon a queued email is sent (RFC 0020).
const mailInterval = 5 * time.Second

// runMailWorker sends queued emails until ctx ends; several instances share
// the queue.
func runMailWorker(ctx context.Context, ctn *container.Container) {
	t := time.NewTicker(mailInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for {
				n, err := ctn.MailUsecase.Deliver(ctx)
				if err != nil || n == 0 || ctx.Err() != nil {
					break
				}
			}
		}
	}
}

// backupInterval is how often the daily backup is checked for (RFC 0025).
const backupInterval = 10 * time.Minute

func runBackupWorker(ctx context.Context, ctn *container.Container) {
	if ctn.MaintenanceUsecase == nil {
		return
	}
	t := time.NewTicker(backupInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ctn.MaintenanceUsecase.RunDaily(ctx)
		}
	}
}
