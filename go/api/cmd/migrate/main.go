package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/sqlstore"
)

const usage = `usage: migrate <command>

  up    apply every pending migration
  down  revert the most recent migration

Reads the database path from BOOKMARKS_DB.`

var errUsage = errors.New("usage")

func main() {
	err := run(os.Args[1:], os.Stdout)
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "migrate: %v\n%s\n", err, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: expected one command, got %d", errUsage, len(args))
	}

	var command func(context.Context, string, io.Writer) error
	switch args[0] {
	case "up":
		command = migrateUp
	case "down":
		command = migrateDown
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}

	dbPath := os.Getenv("BOOKMARKS_DB")
	if dbPath == "" {
		return errors.New("BOOKMARKS_DB is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return command(ctx, dbPath, out)
}

func migrateUp(ctx context.Context, dbPath string, out io.Writer) error {
	store, err := sqlstore.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()

	applied, err := store.MigrateUp(ctx)
	for _, v := range applied {
		fmt.Fprintln(out, "applied", v)
	}
	if err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	if len(applied) == 0 {
		fmt.Fprintln(out, "schema is current")
	}
	return nil
}

func migrateDown(ctx context.Context, dbPath string, out io.Writer) error {
	store, err := sqlstore.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer store.Close()

	version, err := store.MigrateDown(ctx)
	if err != nil {
		return fmt.Errorf("migrate down: %w", err)
	}
	fmt.Fprintln(out, "reverted", version)
	return nil
}
