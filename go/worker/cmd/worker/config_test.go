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
			env:  map[string]string{},
			expectedOutput: config{
				APIURL:       "http://localhost:8080",
				LogLevel:     slog.LevelInfo,
				FetchTimeout: 5 * time.Second,
				Interval:     time.Minute,
				Batch:        20,
				FirstRetry:   time.Minute,
				MaxRetry:     24 * time.Hour,
			},
		},
		{
			name: "everything set - should use it",
			env: map[string]string{
				"BOOKMARKS_API_URL":          "http://api.test",
				"BOOKMARKS_LOG_LEVEL":        "debug",
				"BOOKMARKS_FETCH_TIMEOUT":    "2s",
				"BOOKMARKS_REFRESH_INTERVAL": "3s",
				"BOOKMARKS_REFRESH_BATCH":    "4",
				"BOOKMARKS_FIRST_RETRY":      "5s",
				"BOOKMARKS_MAX_RETRY":        "6s",
			},
			expectedOutput: config{
				APIURL:       "http://api.test",
				LogLevel:     slog.LevelDebug,
				FetchTimeout: 2 * time.Second,
				Interval:     3 * time.Second,
				Batch:        4,
				FirstRetry:   5 * time.Second,
				MaxRetry:     6 * time.Second,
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
			name:          "log level isn't one - should name the setting",
			env:           map[string]string{"BOOKMARKS_LOG_LEVEL": "loud"},
			expectedError: `BOOKMARKS_LOG_LEVEL: slog: level string "loud": unknown name`,
		},
		{
			name:          "fetch timeout isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_FETCH_TIMEOUT": "soon"},
			expectedError: `BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got "soon"`,
		},
		{
			name:          "fetch timeout is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_FETCH_TIMEOUT": "0s"},
			expectedError: `BOOKMARKS_FETCH_TIMEOUT must be a positive duration, got "0s"`,
		},
		{
			name:          "refresh interval isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_REFRESH_INTERVAL": "soon"},
			expectedError: `BOOKMARKS_REFRESH_INTERVAL must be a positive duration, got "soon"`,
		},
		{
			name:          "refresh interval is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_REFRESH_INTERVAL": "0s"},
			expectedError: `BOOKMARKS_REFRESH_INTERVAL must be a positive duration, got "0s"`,
		},
		{
			name:          "batch isn't a number - should say what it must be",
			env:           map[string]string{"BOOKMARKS_REFRESH_BATCH": "many"},
			expectedError: `BOOKMARKS_REFRESH_BATCH must be a positive integer, got "many"`,
		},
		{
			name:          "batch is negative - should say what it must be",
			env:           map[string]string{"BOOKMARKS_REFRESH_BATCH": "-1"},
			expectedError: `BOOKMARKS_REFRESH_BATCH must be a positive integer, got "-1"`,
		},
		{
			name:          "first retry isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_FIRST_RETRY": "soon"},
			expectedError: `BOOKMARKS_FIRST_RETRY must be a positive duration, got "soon"`,
		},
		{
			name:          "first retry is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_FIRST_RETRY": "0s"},
			expectedError: `BOOKMARKS_FIRST_RETRY must be a positive duration, got "0s"`,
		},
		{
			name:          "longest retry isn't a duration - should say what it must be",
			env:           map[string]string{"BOOKMARKS_MAX_RETRY": "soon"},
			expectedError: `BOOKMARKS_MAX_RETRY must be a positive duration, got "soon"`,
		},
		{
			name:          "longest retry is zero - should not fall back to a default",
			env:           map[string]string{"BOOKMARKS_MAX_RETRY": "0s"},
			expectedError: `BOOKMARKS_MAX_RETRY must be a positive duration, got "0s"`,
		},
		{
			name:          "several are wrong - should report them all at once",
			env:           map[string]string{"BOOKMARKS_REFRESH_BATCH": "0", "BOOKMARKS_MAX_RETRY": "-1h"},
			expectedError: "BOOKMARKS_REFRESH_BATCH must be a positive integer, got \"0\"\nBOOKMARKS_MAX_RETRY must be a positive duration, got \"-1h\"",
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
		"BOOKMARKS_API_URL",
		"BOOKMARKS_LOG_LEVEL",
		"BOOKMARKS_FETCH_TIMEOUT",
		"BOOKMARKS_REFRESH_INTERVAL",
		"BOOKMARKS_REFRESH_BATCH",
		"BOOKMARKS_FIRST_RETRY",
		"BOOKMARKS_MAX_RETRY",
	} {
		t.Setenv(key, env[key])
	}
}
