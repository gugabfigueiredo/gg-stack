package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

type config struct {
	Addr            string
	DBPath          string
	LogLevel        slog.Level
	FetchTimeout    time.Duration
	ShutdownTimeout time.Duration
	MaxLimit        int
}

func loadConfig() (config, error) {
	cfg := config{
		Addr:   env("BOOKMARKS_ADDR", ":8080"),
		DBPath: os.Getenv("BOOKMARKS_DB"),
	}

	var errs []error
	if cfg.DBPath == "" {
		errs = append(errs, errors.New("BOOKMARKS_DB is required"))
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(env("BOOKMARKS_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("BOOKMARKS_LOG_LEVEL: %w", err))
	}

	var err error
	if cfg.FetchTimeout, err = time.ParseDuration(env("BOOKMARKS_FETCH_TIMEOUT", "5s")); err != nil || cfg.FetchTimeout <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got %q", os.Getenv("BOOKMARKS_FETCH_TIMEOUT")))
	}
	if cfg.ShutdownTimeout, err = time.ParseDuration(env("BOOKMARKS_SHUTDOWN_TIMEOUT", "10s")); err != nil || cfg.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_SHUTDOWN_TIMEOUT must be a positive duration, got %q", os.Getenv("BOOKMARKS_SHUTDOWN_TIMEOUT")))
	}
	if cfg.MaxLimit, err = strconv.Atoi(env("BOOKMARKS_MAX_LIMIT", "100")); err != nil || cfg.MaxLimit <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_MAX_LIMIT must be a positive integer, got %q", os.Getenv("BOOKMARKS_MAX_LIMIT")))
	}

	return cfg, errors.Join(errs...)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
