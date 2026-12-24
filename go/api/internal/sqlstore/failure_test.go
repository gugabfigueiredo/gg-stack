package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
)

func TestOpen_Failures(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing", "bookmarks.db")
	s, err := Open(context.Background(), missing)
	assert.ErrorContains(t, err, "ping "+missing+": ")
	assert.Nil(t, s)
}

func TestStore_Ping(t *testing.T) {
	s := openWith(t, nil)
	assert.NoError(t, s.Ping(context.Background()))
	require.NoError(t, s.Close())
	assert.EqualError(t, s.Ping(context.Background()), "ping database: sql: database is closed")
}

func TestStore_DatabaseGone(t *testing.T) {
	tt := []struct {
		name          string
		call          func(context.Context, *Store) (any, error)
		expectedOut   any
		expectedError string
	}{
		{
			name:          "insert - should return the error and no id",
			call:          func(ctx context.Context, s *Store) (any, error) { return s.Insert(ctx, bookmark.Bookmark{}) },
			expectedOut:   int64(0),
			expectedError: "insert bookmark: sql: database is closed",
		},
		{
			name:          "get - should not take it for a missing bookmark",
			call:          func(ctx context.Context, s *Store) (any, error) { return s.Get(ctx, 1) },
			expectedOut:   bookmark.Bookmark{},
			expectedError: "select bookmark: sql: database is closed",
		},
		{
			name:          "list - should not take it for an empty one",
			call:          func(ctx context.Context, s *Store) (any, error) { return s.List(ctx, 0, 10) },
			expectedOut:   []bookmark.Bookmark(nil),
			expectedError: "select bookmarks: sql: database is closed",
		},
		{
			name:          "set a title - should not take it for a missing bookmark",
			call:          func(ctx context.Context, s *Store) (any, error) { return nil, s.SetTitle(ctx, 1, "Go", day(1)) },
			expectedError: "update bookmark 1: sql: database is closed",
		},
		{
			name:          "migrate up - should report nothing applied",
			call:          func(ctx context.Context, s *Store) (any, error) { return s.MigrateUp(ctx) },
			expectedOut:   []string(nil),
			expectedError: "create schema_migrations: sql: database is closed",
		},
		{
			name:          "migrate down - should report nothing reverted",
			call:          func(ctx context.Context, s *Store) (any, error) { return s.MigrateDown(ctx) },
			expectedOut:   "",
			expectedError: "create schema_migrations: sql: database is closed",
		},
		{
			name:          "check the schema - should not take it for a current one",
			call:          func(ctx context.Context, s *Store) (any, error) { return nil, s.RequireCurrent(ctx) },
			expectedError: "create schema_migrations: sql: database is closed",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, nil)
			require.NoError(t, s.Close())
			output, err := tc.call(context.Background(), s)
			assert.EqualError(t, err, tc.expectedError)
			assert.Equal(t, tc.expectedOut, output)
		})
	}
}

func TestStore_CorruptRows(t *testing.T) {
	const unreadableTitle = `
		ALTER TABLE bookmarks RENAME TO stored;
		CREATE VIEW bookmarks AS
		SELECT id, url, CASE id WHEN 1 THEN json('{') ELSE title END AS title, title_fetched_at, title_tries, created_at
		FROM stored`

	tt := []struct {
		name          string
		corrupt       string
		expectedError string
	}{
		{
			name:          "creation time isn't one - should return the error",
			corrupt:       `UPDATE bookmarks SET created_at = 'yesterday' WHERE id = 1`,
			expectedError: `scan bookmark: parse created_at "yesterday": parsing time "yesterday" as "2006-01-02T15:04:05Z07:00": cannot parse "yesterday" as "2006"`,
		},
		{
			name:          "fetch time isn't one - should return the error",
			corrupt:       `UPDATE bookmarks SET title_fetched_at = 'soon' WHERE id = 1`,
			expectedError: `scan bookmark: parse title_fetched_at "soon": parsing time "soon" as "2006-01-02T15:04:05Z07:00": cannot parse "soon" as "2006"`,
		},
		{
			name:          "reading breaks off at the second row - should not return the first alone",
			corrupt:       unreadableTitle,
			expectedError: "iterate bookmarks: SQL logic error: malformed JSON (1)",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, []bookmark.Bookmark{
				{URL: "https://a.test", Title: "A", CreatedAt: day(1)},
				{URL: "https://b.test", Title: "B", CreatedAt: day(2)},
			})
			execute(t, s, tc.corrupt)
			output, err := s.List(context.Background(), 0, 10)
			assert.EqualError(t, err, tc.expectedError)
			assert.Empty(t, output)
		})
	}
}

func TestStore_MigrateUp_Failures(t *testing.T) {
	tt := []struct {
		name          string
		before        string
		expectedOut   []string
		expectedError string
	}{
		{
			name:          "a migration doesn't apply - should keep and name the ones before it",
			before:        `CREATE TABLE bookmarks (id INTEGER PRIMARY KEY, created_at TEXT, title_fetched_at TEXT)`,
			expectedOut:   []string{"0001_create_bookmarks"},
			expectedError: "migrate 0002_add_title_fetched_at up: SQL logic error: duplicate column name: title_fetched_at (1)",
		},
		{
			name:          "recording it fails - should not keep the migration",
			before:        `CREATE TABLE schema_migrations (version TEXT CHECK (version <> '0001_create_bookmarks'))`,
			expectedOut:   []string{},
			expectedError: "record migration 0001_create_bookmarks up: constraint failed: CHECK constraint failed: version <> '0001_create_bookmarks' (275)",
		},
		{
			name: "committing fails - should not keep the migration",
			before: `
				PRAGMA foreign_keys = ON;
				CREATE TABLE known (version TEXT PRIMARY KEY);
				CREATE TABLE schema_migrations (version TEXT REFERENCES known DEFERRABLE INITIALLY DEFERRED)`,
			expectedOut:   []string{},
			expectedError: "commit migration 0001_create_bookmarks up: constraint failed: FOREIGN KEY constraint failed (787)",
		},
		{
			name:          "table of another program - should return the error",
			before:        `CREATE TABLE schema_migrations (id INTEGER)`,
			expectedError: "select applied migrations: SQL logic error: no such column: version (1)",
		},
		{
			name:          "a version is null - should return the error",
			before:        `CREATE TABLE schema_migrations (version TEXT); INSERT INTO schema_migrations VALUES (NULL)`,
			expectedError: `scan migration version: sql: Scan error on column index 0, name "version": converting NULL to string is unsupported`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openFresh(t)
			execute(t, s, tc.before)
			output, err := s.MigrateUp(context.Background())
			assert.EqualError(t, err, tc.expectedError)
			assert.Equal(t, tc.expectedOut, output)

			if tc.expectedOut != nil {
				applied, err := s.appliedVersions(context.Background())
				assert.NoError(t, err)
				assert.Len(t, applied, len(tc.expectedOut))
			}
		})
	}
}

func TestStore_MigrateDown_Failures(t *testing.T) {
	tt := []struct {
		name          string
		before        string
		expectedError string
	}{
		{
			name:          "applied by a newer version - should refuse to guess how to revert it",
			before:        `INSERT INTO schema_migrations VALUES ('9999_from_the_future')`,
			expectedError: "read migration 9999_from_the_future down: open migrations/9999_from_the_future.down.sql: file does not exist",
		},
		{
			name:          "table of another program - should return the error",
			before:        `DROP TABLE schema_migrations; CREATE TABLE schema_migrations (id INTEGER)`,
			expectedError: "select last migration: SQL logic error: no such column: version (1)",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, nil)
			execute(t, s, tc.before)
			output, err := s.MigrateDown(context.Background())
			assert.EqualError(t, err, tc.expectedError)
			assert.Empty(t, output)
		})
	}
}

func TestStore_Apply_Cancelled(t *testing.T) {
	s := openFresh(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.EqualError(t, s.apply(ctx, "0001_create_bookmarks", "up", ""), "begin migration 0001_create_bookmarks up: context canceled")
}

func TestMigrationVersions(t *testing.T) {
	tt := []struct {
		name           string
		files          fstest.MapFS
		expectedOutput []string
		expectedError  string
	}{
		{
			name: "every migration has both directions - should return them in order",
			files: fstest.MapFS{
				"migrations/0002_b.up.sql": {}, "migrations/0002_b.down.sql": {},
				"migrations/0001_a.up.sql": {}, "migrations/0001_a.down.sql": {},
			},
			expectedOutput: []string{"0001_a", "0002_b"},
		},
		{
			name:          "one can't be reverted - should name it",
			files:         fstest.MapFS{"migrations/0001_a.up.sql": {}},
			expectedError: "migration 0001_a has no down: open migrations/0001_a.down.sql: file does not exist",
		},
		{
			name:          "no migrations - should return the error",
			files:         fstest.MapFS{},
			expectedError: "list migrations: open migrations: file does not exist",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := migrationVersions(tc.files)
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func openFresh(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "bookmarks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	s.db.SetMaxOpenConns(1)
	return s
}

func execute(t *testing.T, s *Store, query string) {
	t.Helper()
	_, err := s.db.Exec(query)
	require.NoError(t, err)
}
