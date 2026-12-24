package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/sqlstore"
)

func TestRun_InvalidConfig(t *testing.T) {
	t.Setenv("BOOKMARKS_DB", "")
	assert.EqualError(t, run(), "config: BOOKMARKS_DB is required")
}

func TestServe_DoesNotStart(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer taken.Close()

	tt := []struct {
		name          string
		dbPath        string
		expectedError string
	}{
		{
			name:          "database can't be opened - should return the error",
			dbPath:        filepath.Join(t.TempDir(), "missing", "bookmarks.db"),
			expectedError: "open store: ping ",
		},
		{
			name:          "database not migrated - should refuse to serve it",
			dbPath:        filepath.Join(t.TempDir(), "bookmarks.db"),
			expectedError: "check schema: schema has pending migrations: 0001_create_bookmarks",
		},
		{
			name:          "address taken - should return the error",
			dbPath:        migrated(t),
			expectedError: "serve " + taken.Addr().String() + ": listen tcp " + taken.Addr().String() + ": bind: address already in use",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config{Addr: taken.Addr().String(), DBPath: tc.dbPath, ShutdownTimeout: time.Second}
			err := serve(context.Background(), cfg, slog.New(slog.DiscardHandler))
			assert.ErrorContains(t, err, tc.expectedError)
		})
	}
}

func TestServe_Shutdown(t *testing.T) {
	tt := []struct {
		name            string
		openConnection  bool
		shutdownTimeout time.Duration
		expectedError   string
	}{
		{
			name:            "nothing in flight - should stop without an error",
			shutdownTimeout: 5 * time.Second,
		},
		{
			name:            "a request never finishes - should give up after the timeout",
			openConnection:  true,
			shutdownTimeout: 50 * time.Millisecond,
			expectedError:   "shutdown: context deadline exceeded",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := config{Addr: freeAddr(t), DBPath: migrated(t), ShutdownTimeout: tc.shutdownTimeout}
			served := make(chan error, 1)
			go func() { served <- serve(ctx, cfg, slog.New(slog.DiscardHandler)) }()
			require.Eventually(t, func() bool { return ready(cfg.Addr) }, 5*time.Second, 10*time.Millisecond)

			if tc.openConnection {
				conn, err := net.Dial("tcp", cfg.Addr)
				require.NoError(t, err)
				defer conn.Close()
				_, err = conn.Write([]byte("POST /bookmarks HTTP/1.1\r\nHost: test\r\nContent-Length: 10\r\nExpect: 100-continue\r\n\r\n"))
				require.NoError(t, err)
				// WHY: the server answers this only once the handler reads the body, so the request is known to be in flight.
				_, err = conn.Read(make([]byte, 1))
				require.NoError(t, err)
			}

			cancel()
			err := <-served
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.False(t, ready(cfg.Addr))
		})
	}
}

func migrated(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "bookmarks.db")
	store, err := sqlstore.Open(context.Background(), dbPath)
	require.NoError(t, err)
	defer store.Close()
	_, err = store.MigrateUp(context.Background())
	require.NoError(t, err)
	return dbPath
}

func freeAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	return listener.Addr().String()
}

func ready(addr string) bool {
	resp, err := http.Get("http://" + addr + "/ready")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNoContent
}
