package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
	"github.com/gugabfigueiredo/gg-stack/go/library/titlefetch"
	"github.com/gugabfigueiredo/gg-stack/go/worker/internal/titles"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	work(ctx, cfg, log)
	return nil
}

func work(ctx context.Context, cfg config, log *slog.Logger) {
	bookmarks := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: cfg.APIURL})
	fetcher := titlefetch.NewClient(titlefetch.Options{Timeout: cfg.FetchTimeout})
	refresher := titles.NewRefresher(bookmarks, fetcher, log, titles.Options{FirstRetry: cfg.FirstRetry, MaxRetry: cfg.MaxRetry})

	log.InfoContext(ctx, "worker started", "apiUrl", cfg.APIURL, "interval", cfg.Interval, "batch", cfg.Batch)

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		n, err := refresher.Refresh(ctx, cfg.Batch)
		switch {
		case err != nil && ctx.Err() == nil:
			log.ErrorContext(ctx, "title refresh failed", "error", err)
		case n > 0:
			log.InfoContext(ctx, "titles refreshed", "count", n)
		}

		select {
		case <-ctx.Done():
			log.InfoContext(ctx, "worker stopping")
			return
		case <-ticker.C:
		}
	}
}
