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
	APIURL       string
	LogLevel     slog.Level
	FetchTimeout time.Duration
	Interval     time.Duration
	Batch        int
	FirstRetry   time.Duration
	MaxRetry     time.Duration
}

func loadConfig() (config, error) {
	cfg := config{APIURL: env("BOOKMARKS_API_URL", "http://localhost:8080")}

	var errs []error
	if err := cfg.LogLevel.UnmarshalText([]byte(env("BOOKMARKS_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("BOOKMARKS_LOG_LEVEL: %w", err))
	}

	var err error
	if cfg.FetchTimeout, err = time.ParseDuration(env("BOOKMARKS_FETCH_TIMEOUT", "5s")); err != nil || cfg.FetchTimeout <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got %q", os.Getenv("BOOKMARKS_FETCH_TIMEOUT")))
	}
	if cfg.Interval, err = time.ParseDuration(env("BOOKMARKS_REFRESH_INTERVAL", "1m")); err != nil || cfg.Interval <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_REFRESH_INTERVAL must be a positive duration, got %q", os.Getenv("BOOKMARKS_REFRESH_INTERVAL")))
	}
	if cfg.Batch, err = strconv.Atoi(env("BOOKMARKS_REFRESH_BATCH", "20")); err != nil || cfg.Batch <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_REFRESH_BATCH must be a positive integer, got %q", os.Getenv("BOOKMARKS_REFRESH_BATCH")))
	}
	if cfg.FirstRetry, err = time.ParseDuration(env("BOOKMARKS_FIRST_RETRY", "1m")); err != nil || cfg.FirstRetry <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_FIRST_RETRY must be a positive duration, got %q", os.Getenv("BOOKMARKS_FIRST_RETRY")))
	}
	if cfg.MaxRetry, err = time.ParseDuration(env("BOOKMARKS_MAX_RETRY", "24h")); err != nil || cfg.MaxRetry <= 0 {
		errs = append(errs, fmt.Errorf("BOOKMARKS_MAX_RETRY must be a positive duration, got %q", os.Getenv("BOOKMARKS_MAX_RETRY")))
	}

	return cfg, errors.Join(errs...)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
