package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestLoadConfig(t *testing.T) {
	tt := []struct {
		name           string
		env            map[string]string
		expectedOutput config
	}{
		{
			name: "only what is required - should fill in the defaults",
			env:  map[string]string{"BOOKMARKS_DB": "bookmarks.db"},
			expectedOutput: config{
				Addr:            ":8080",
				DBPath:          "bookmarks.db",
				LogLevel:        slog.LevelInfo,
				FetchTimeout:    5 * time.Second,
				ShutdownTimeout: 10 * time.Second,
				MaxLimit:        100,
			},
		},
		{
			name: "everything set - should use it",
			env: map[string]string{
				"BOOKMARKS_ADDR":             ":9090",
				"BOOKMARKS_DB":               "other.db",
				"BOOKMARKS_LOG_LEVEL":        "debug",
				"BOOKMARKS_FETCH_TIMEOUT":    "2s",
				"BOOKMARKS_SHUTDOWN_TIMEOUT": "3s",
				"BOOKMARKS_MAX_LIMIT":        "4",
			},
			expectedOutput: config{
				Addr:            ":9090",
				DBPath:          "other.db",
				LogLevel:        slog.LevelDebug,
				FetchTimeout:    2 * time.Second,
				ShutdownTimeout: 3 * time.Second,
				MaxLimit:        4,
			},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			setenv(t, tc.env)
			output, err := loadConfig()
			assert.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestLoadConfig_Invalid(t *testing.T) {
	tt := []struct {
		name          string
		env           map[string]string
		expectedError string
	}{
		{
			name:          "no database - should say it is required",
			env:           map[string]string{},
			expectedError: "BOOKMARKS_DB is required",
		},
		{
			name:          "log level isn't one - should name the setting",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_LOG_LEVEL": "loud"},
			expectedError: `BOOKMARKS_LOG_LEVEL: slog: level string "loud": unknown name`,
		},
		{
			name:          "fetch timeout isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_FETCH_TIMEOUT": "soon"},
			expectedError: `BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got "soon"`,
		},
		{
			name:          "fetch timeout is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_FETCH_TIMEOUT": "0s"},
			expectedError: `BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got "0s"`,
		},
		{
			name:          "shutdown timeout isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_SHUTDOWN_TIMEOUT": "soon"},
			expectedError: `BOOKMARKS_SHUTDOWN_TIMEOUT must be a positive duration, got "soon"`,
		},
		{
			name:          "shutdown timeout is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_SHUTDOWN_TIMEOUT": "0s"},
			expectedError: `BOOKMARKS_SHUTDOWN_TIMEOUT must be a positive duration, got "0s"`,
		},
		{
			name:          "limit isn't a number - should say what it must be",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_MAX_LIMIT": "many"},
			expectedError: `BOOKMARKS_MAX_LIMIT must be a positive integer, got "many"`,
		},
		{
			name:          "limit is negative - should say what it must be",
			env:           map[string]string{"BOOKMARKS_DB": "bookmarks.db", "BOOKMARKS_MAX_LIMIT": "-1"},
			expectedError: `BOOKMARKS_MAX_LIMIT must be a positive integer, got "-1"`,
		},
		{
			name:          "several are wrong - should report them all at once",
			env:           map[string]string{"BOOKMARKS_DB": "", "BOOKMARKS_MAX_LIMIT": "0"},
			expectedError: "BOOKMARKS_DB is required\nBOOKMARKS_MAX_LIMIT must be a positive integer, got \"0\"",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			setenv(t, tc.env)
			_, err := loadConfig()
			assert.EqualError(t, err, tc.expectedError)
		})
	}
}

func setenv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, key := range []string{
		"BOOKMARKS_ADDR",
		"BOOKMARKS_DB",
		"BOOKMARKS_LOG_LEVEL",
		"BOOKMARKS_FETCH_TIMEOUT",
		"BOOKMARKS_SHUTDOWN_TIMEOUT",
		"BOOKMARKS_MAX_LIMIT",
	} {
		t.Setenv(key, env[key])
	}
}
