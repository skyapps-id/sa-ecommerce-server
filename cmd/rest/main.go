package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/server"
)

func main() {
	cfg := config.Load()
	logger.Init(os.Stdout, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := server.Run(ctx, cfg); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
