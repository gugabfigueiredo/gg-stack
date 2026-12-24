package main

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const everyApplied = "applied 0001_create_bookmarks\napplied 0002_add_title_fetched_at\napplied 0003_add_title_tried_at\n" +
	"applied 0004_add_title_next_try\napplied 0005_drop_created_at_idx\n"

func TestRun(t *testing.T) {
	tt := []struct {
		name           string
		before         []string
		conflict       string
		args           []string
		expectedOutput string
		expectedError  string
	}{
		{
			name:           "up on a fresh database - should print every migration it applied",
			args:           []string{"up"},
			expectedOutput: everyApplied,
		},
		{
			name:           "up on a current database - should say there was nothing to do",
			before:         []string{"up"},
			args:           []string{"up"},
			expectedOutput: "schema is current\n",
		},
		{
			name:           "up fails halfway - should print what it applied, then the error",
			conflict:       `CREATE TABLE bookmarks (id INTEGER PRIMARY KEY, created_at TEXT, title_fetched_at TEXT)`,
			args:           []string{"up"},
			expectedOutput: "applied 0001_create_bookmarks\n",
			expectedError:  "migrate up: migrate 0002_add_title_fetched_at up: SQL logic error: duplicate column name: title_fetched_at (1)",
		},
		{
			name:           "down - should revert the latest and print it",
			before:         []string{"up"},
			args:           []string{"down"},
			expectedOutput: "reverted 0005_drop_created_at_idx\n",
		},
		{
			name:          "down on a fresh database - should say there is nothing to revert",
			args:          []string{"down"},
			expectedError: "migrate down: no migration to revert",
		},
		{
			name:          "no command - should return a usage error",
			expectedError: "usage: expected one command, got 0",
		},
		{
			name:          "two commands - should return a usage error",
			args:          []string{"up", "down"},
			expectedError: "usage: expected one command, got 2",
		},
		{
			name:          "unknown command - should return a usage error",
			args:          []string{"sideways"},
			expectedError: `usage: unknown command "sideways"`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "bookmarks.db")
			t.Setenv("BOOKMARKS_DB", dbPath)
			if tc.conflict != "" {
				execute(t, dbPath, tc.conflict)
			}
			for _, command := range tc.before {
				require.NoError(t, run([]string{command}, &bytes.Buffer{}))
			}

			var output bytes.Buffer
			err := run(tc.args, &output)
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output.String())
		})
	}
}

func TestRun_Database(t *testing.T) {
	tt := []struct {
		name          string
		dbPath        string
		command       string
		expectedError string
	}{
		{
			name:          "up without a path - should say which setting is missing",
			command:       "up",
			expectedError: "BOOKMARKS_DB is required",
		},
		{
			name:          "up on a path that can't be opened - should return the error",
			dbPath:        filepath.Join(t.TempDir(), "missing", "bookmarks.db"),
			command:       "up",
			expectedError: "open store: ping ",
		},
		{
			name:          "down on a path that can't be opened - should return the error",
			dbPath:        filepath.Join(t.TempDir(), "missing", "bookmarks.db"),
			command:       "down",
			expectedError: "open store: ping ",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BOOKMARKS_DB", tc.dbPath)
			var output bytes.Buffer
			assert.ErrorContains(t, run([]string{tc.command}, &output), tc.expectedError)
			assert.Empty(t, output.String())
		})
	}
}

func execute(t *testing.T, dbPath, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(query)
	require.NoError(t, err)
}
