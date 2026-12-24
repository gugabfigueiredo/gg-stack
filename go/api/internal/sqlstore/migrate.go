package sqlstore

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	errNothingToRevert = errors.New("no migration to revert")
	errSchemaBehind    = errors.New("schema has pending migrations")
)

// MigrateUp applies what is pending and returns what it applied, up to the one that failed.
func (s *Store) MigrateUp(ctx context.Context) ([]string, error) {
	pending, err := s.pending(ctx)
	if err != nil {
		return nil, err
	}
	for i, v := range pending {
		if err := s.apply(ctx, v, "up", `INSERT INTO schema_migrations (version) VALUES (?)`); err != nil {
			return pending[:i], err
		}
	}
	return pending, nil
}

func (s *Store) RequireCurrent(ctx context.Context) error {
	pending, err := s.pending(ctx)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("%w: %s", errSchemaBehind, strings.Join(pending, ", "))
	}
	return nil
}

func (s *Store) pending(ctx context.Context) ([]string, error) {
	if err := s.ensureMigrationsTable(ctx); err != nil {
		return nil, err
	}
	versions, err := migrationVersions(migrations)
	if err != nil {
		return nil, err
	}
	applied, err := s.appliedVersions(ctx)
	if err != nil {
		return nil, err
	}

	var pending []string
	for _, v := range versions {
		if !applied[v] {
			pending = append(pending, v)
		}
	}
	return pending, nil
}

func (s *Store) MigrateDown(ctx context.Context) (string, error) {
	if err := s.ensureMigrationsTable(ctx); err != nil {
		return "", err
	}

	var v string
	err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", errNothingToRevert
	case err != nil:
		return "", fmt.Errorf("select last migration: %w", err)
	}

	if err := s.apply(ctx, v, "down", `DELETE FROM schema_migrations WHERE version = ?`); err != nil {
		return "", err
	}
	return v, nil
}

func (s *Store) ensureMigrationsTable(ctx context.Context) error {
	const q = `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)`
	if _, err := s.db.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	return nil
}

func (s *Store) appliedVersions(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("select applied migrations: %w", err)
	}
	defer rows.Close()

	applied := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scan migration version: %w", err)
		}
		applied[v] = true
	}
	return applied, rows.Err()
}

func (s *Store) apply(ctx context.Context, version, direction, record string) error {
	body, err := migrations.ReadFile("migrations/" + version + "." + direction + ".sql")
	if err != nil {
		return fmt.Errorf("read migration %s %s: %w", version, direction, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s %s: %w", version, direction, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return fmt.Errorf("migrate %s %s: %w", version, direction, err)
	}
	if _, err := tx.ExecContext(ctx, record, version); err != nil {
		return fmt.Errorf("record migration %s %s: %w", version, direction, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s %s: %w", version, direction, err)
	}
	return nil
}

func migrationVersions(files fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}

	var versions []string
	for _, entry := range entries {
		v, isUp := strings.CutSuffix(entry.Name(), ".up.sql")
		if !isUp {
			continue
		}
		if _, err := fs.Stat(files, "migrations/"+v+".down.sql"); err != nil {
			return nil, fmt.Errorf("migration %s has no down: %w", v, err)
		}
		versions = append(versions, v)
	}
	return versions, nil
}
