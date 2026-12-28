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

	ctn := container.New(cfg, db)
	e := router.NewWithEcho(cfg, ctn)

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
