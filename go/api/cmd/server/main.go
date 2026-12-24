package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
	"github.com/gugabfigueiredo/gg-stack/go/api/internal/httpapi"
	"github.com/gugabfigueiredo/gg-stack/go/api/internal/sqlstore"
	"github.com/gugabfigueiredo/gg-stack/go/library/titlefetch"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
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

	return serve(ctx, cfg, log)
}

func serve(ctx context.Context, cfg config, log *slog.Logger) error {
	store, err := sqlstore.Open(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()
	if err := store.RequireCurrent(ctx); err != nil {
		return fmt.Errorf("check schema: %w", err)
	}

	fetcher := titlefetch.NewClient(titlefetch.Options{Timeout: cfg.FetchTimeout})
	bookmarks := bookmark.NewService(store, fetcher, log, bookmark.Options{MaxLimit: cfg.MaxLimit})
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.NewHandler(bookmarks, store, log).Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.InfoContext(ctx, "server listening", "addr", cfg.Addr, "dbPath", cfg.DBPath)

	select {
	case err := <-errc:
		return fmt.Errorf("serve %s: %w", cfg.Addr, err)
	case <-ctx.Done():
	}

	log.InfoContext(ctx, "server shutting down", "shutdownTimeout", cfg.ShutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
