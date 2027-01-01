package main

import (
	"reflect"
	"testing"
)

func TestCheckSource(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		src      string
		expected []Finding
	}{
		{
			name: "http client without timeout - should report http-client-timeout",
			path: "client.go",
			src: `package client
import "net/http"
func newHTTP() *http.Client {
	return &http.Client{}
}`,
			expected: []Finding{{
				File:        "client.go",
				Line:        4,
				Rule:        "http-client-timeout",
				Message:     "http.Client literal without Timeout",
				Remediation: "set Timeout on http.Client (defaulting opts.Timeout in NewClient)",
			}},
		},
		{
			name: "http client with timeout - should report nothing",
			path: "client.go",
			src: `package client
import (
	"net/http"
	"time"
)
func newHTTP() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}`,
		},
		{
			name: "http.Get shortcut - should report http-client-timeout",
			path: "client.go",
			src: `package client
import "net/http"
func fetch(u string) (*http.Response, error) {
	return http.Get(u)
}`,
			expected: []Finding{{
				File:        "client.go",
				Line:        4,
				Rule:        "http-client-timeout",
				Message:     "http.Get uses http.DefaultClient with no timeout",
				Remediation: "use an http.Client with an explicit Timeout",
			}},
		},
		{
			name: "unbounded io.ReadAll on r.Body - should report unbounded-read",
			path: "handler.go",
			src: `package handler
import (
	"io"
	"net/http"
)
func read(r *http.Request) ([]byte, error) {
	return io.ReadAll(r.Body)
}`,
			expected: []Finding{{
				File:        "handler.go",
				Line:        7,
				Rule:        "unbounded-read",
				Message:     "io.ReadAll reads .Body without a size limit",
				Remediation: "wrap with http.MaxBytesReader or io.LimitReader",
			}},
		},
		{
			name: "limited io.ReadAll on r.Body - should report nothing",
			path: "handler.go",
			src: `package handler
import (
	"io"
	"net/http"
)
func read(r *http.Request) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r.Body, 1024))
}`,
		},
		{
			name: "log and return in same err branch - should report log-and-return",
			path: "worker.go",
			src: `package worker
import "log/slog"
func run(log *slog.Logger, err error) error {
	if err != nil {
		log.Error("sync", "error", err)
		return err
	}
	return nil
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        5,
				Rule:        "log-and-return",
				Message:     "logs an error and also returns it in the same branch",
				Remediation: "either log and handle the error, or return it to the boundary",
			}},
		},
		{
			name: "log and continue without returning error - should report nothing",
			path: "worker.go",
			src: `package worker
import "log/slog"
func run(log *slog.Logger, err error) error {
	if err != nil {
		log.Warn("deferred", "error", err)
		return nil
	}
	return nil
}`,
		},
		{
			name: "defer Close on os.Create file - should report close-error-unused",
			path: "export.go",
			src: `package export
import "os"
func write(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString("ok")
	return err
}`,
			expected: []Finding{{
				File:        "export.go",
				Line:        8,
				Rule:        "close-error-unused",
				Message:     "the error of f.Close() is not used, and f was written to",
				Remediation: "use the error of f.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead",
			}},
		},
		{
			name: "defer Close on read-only os.Open file - should report nothing",
			path: "export.go",
			src: `package export
import "os"
func read(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return nil
}`,
		},
		{
			name: "layer-named package - should report layer-package-name",
			path: "models/user.go",
			src:  `package models`,
			expected: []Finding{{
				File:        "models/user.go",
				Line:        1,
				Rule:        "layer-package-name",
				Message:     `package "models" is named after a layer`,
				Remediation: "name the package after what it provides",
			}},
		},
		{
			name: "panic, init, package clock, and I-prefix interface - should report all four",
			path: "bad.go",
			src: `package bad
import "time"
var now = time.Now
type IStore interface{ Get() }
func init() {}
func boom() { panic("no") }`,
			expected: []Finding{
				{
					File:        "bad.go",
					Line:        3,
					Rule:        "package-logger-or-clock",
					Message:     "package-level logger or clock variable",
					Remediation: "inject logger or Now func through options or parameters",
				},
				{
					File:        "bad.go",
					Line:        4,
					Rule:        "interface-i-prefix",
					Message:     `interface "IStore" uses an I-prefix`,
					Remediation: "drop the I-prefix and declare small interfaces at the consumer",
				},
				{
					File:        "bad.go",
					Line:        5,
					Rule:        "init-func",
					Message:     "func init() hides startup work",
					Remediation: "move initialization into a constructor or main",
				},
				{
					File:        "bad.go",
					Line:        6,
					Rule:        "panic",
					Message:     "panic() in non-test code",
					Remediation: "return an error instead",
				},
			},
		},
		{
			name: "package-level error in uppercase - should report error-uppercase",
			path: "open.go",
			src: `package open
import "errors"
var errOpen = errors.New("Open the file")`,
			expected: []Finding{{
				File:        "open.go",
				Line:        3,
				Rule:        "error-uppercase",
				Message:     `error message "Open the file" starts with uppercase`,
				Remediation: "use lowercase without a trailing period",
			}},
		},
		{
			name: "package-level error that is fine, client without a timeout - should report the client",
			path: "open.go",
			src: `package open
import (
	"errors"
	"net/http"
)
var errOpen = errors.New("file is not open")
var client = &http.Client{}`,
			expected: []Finding{{
				File:        "open.go",
				Line:        7,
				Rule:        "http-client-timeout",
				Message:     "http.Client literal without Timeout",
				Remediation: "set Timeout on http.Client (defaulting opts.Timeout in NewClient)",
			}},
		},
		{
			name: "package-level func that sets the timeout later - should report nothing",
			path: "open.go",
			src: `package open
import (
	"net/http"
	"time"
)
var client = func() *http.Client { c := &http.Client{}; c.Timeout = time.Second; return c }()`,
		},
		{
			name: "package-level func that loses the error of Close - should report close-error-unused",
			path: "open.go",
			src: `package open
import "os"
var save = func(b []byte) error {
	f, err := os.Create("x")
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	f.Close()
	return nil
}`,
			expected: []Finding{{
				File:        "open.go",
				Line:        11,
				Rule:        "close-error-unused",
				Message:     "the error of f.Close() is not used, and f was written to",
				Remediation: "use the error of f.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead",
			}},
		},
		{
			name: "error message prefixes and unwrapped err - should report both",
			path: "err.go",
			src: `package errpkg
import "fmt"
func wrap(err error) error {
	return fmt.Errorf("failed to open: %v", err)
}`,
			expected: []Finding{
				{
					File:        "err.go",
					Line:        4,
					Rule:        "error-failed-to",
					Message:     `error message "failed to open: %v" starts with filler prefix`,
					Remediation: `state the operation directly, e.g. "open config: %w"`,
				},
				{
					File:        "err.go",
					Line:        4,
					Rule:        "error-not-wrapped",
					Message:     "fmt.Errorf formats err with %v/%s instead of %w",
					Remediation: "use %w so errors.Is and errors.As preserve the cause",
				},
			},
		},
		{
			name: "logger with an err attribute - should report log-error-key",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger, err error) {
	log.With("err", err).Warn("deferred")
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        3,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}},
		},
		{
			name: "slog.Any with err key - should report log-error-key",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger, err error) {
	log.Warn("deferred", slog.Any("err", err))
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        3,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}},
		},
		{
			name: "Log with err key - should report log-error-key",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger, err error) {
	log.Log(ctx, slog.LevelWarn, "deferred", "err", err)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        3,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}},
		},
		{
			name: "err as a value and as an HTTP error text - should pass",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger) {
	log.Warn("deferred", "kind", "err")
	http.Error(w, "err", 500)
}`,
		},
		{
			name: "deferred Close on a new writer - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	w := object.NewWriter(ctx)
	defer w.Close()
	return write(w)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of w.Close() is not used, and w was written to`,
				Remediation: `use the error of w.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "bare Close on a new writer - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() string {
	w := gzip.NewWriter(out)
	write(w)
	w.Close()
	return name
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        5,
				Rule:        "close-error-unused",
				Message:     `the error of w.Close() is not used, and w was written to`,
				Remediation: `use the error of w.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "Close in a deferred function with its error dropped - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Create(name)
	defer func() { f.Close() }()
	return write(f)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of f.Close() is not used, and f was written to`,
				Remediation: `use the error of f.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "deferred Close beside one whose error is returned - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	w := object.NewWriter(ctx)
	defer w.Close()
	if err := write(w); err != nil {
		return err
	}
	return w.Close()
}`,
		},
		{
			name: "Close of a writer on the way out with an error - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	w := object.NewWriter(ctx)
	if err := write(w); err != nil {
		w.Close()
		return err
	}
	err := w.Close()
	return err
}`,
		},
		{
			name: "deferred Close on what was only read - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Open(name)
	defer f.Close()
	return read(f)
}`,
		},
		{
			name: "deferred Close on what a write function was given - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	stream := store.OpenStream(ctx, name)
	defer stream.Close()
	return s.writeRows(ctx, stream, rows)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of stream.Close() is not used, and stream was written to`,
				Remediation: `use the error of stream.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "deferred Close on what was written to directly - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	part := store.Start(ctx, name)
	defer part.Close()
	_, err := part.Write(row)
	return err
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of part.Close() is not used, and part was written to`,
				Remediation: `use the error of part.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "deferred Close on a connection and a pool - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	conn, err := net.Dial("tcp", addr)
	defer conn.Close()
	pool, err := pgxpool.New(ctx, dsn)
	defer pool.Close()
	conn.Write(hello)
	return writeRows(ctx, pool, rows)
}`,
		},
		{
			name: "deferred Close on a parameter - should leave it to who made it",
			path: "worker.go",
			src: `package worker
func run(w io.WriteCloser) error {
	defer w.Close()
	return write(w)
}`,
		},
		{
			name: "file that is only copied into - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Create(name)
	defer f.Close()
	_, err = io.Copy(f, from)
	return err
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of f.Close() is not used, and f was written to`,
				Remediation: `use the error of f.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "new writer that is only copied into - should report close-error-unused",
			path: "worker.go",
			src: `package worker
func run() error {
	w := gzip.NewWriter(out)
	defer w.Close()
	_, err := io.Copy(w, from)
	return err
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "close-error-unused",
				Message:     `the error of w.Close() is not used, and w was written to`,
				Remediation: `use the error of w.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "err key behind an attribute and in a group - should report log-error-key",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger, err error) {
	log.Warn("deferred", slog.Int("try", 1), slog.Group("cause", "err", err))
	log.Warn("deferred", slog.Int("try", 1), "err", err)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        3,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}, {
				File:        "worker.go",
				Line:        4,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}},
		},
		{
			name: "err as a flag and as a value behind an attribute - should pass",
			path: "worker.go",
			src: `package worker
func run(log *slog.Logger) {
	flag.String("err", "", "where errors go")
	log.Warn("deferred", slog.Int("try", 1), "kind", "err")
}`,
		},
		{
			name: "Close of what a write function only reads from - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	rows, err := db.QueryContext(ctx, all)
	defer rows.Close()
	input := archive.Entry(name)
	defer input.Close()
	if err := writeCopy(out, input); err != nil {
		return err
	}
	return writeCSV(rows, out)
}`,
		},
		{
			name: "deferred Close beside one set aside with a blank - should report the deferred one",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Create(name)
	err = write(f)
	defer f.Close()
	_ = f.Close()
	return err
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        5,
				Rule:        "close-error-unused",
				Message:     `the error of f.Close() is not used, and f was written to`,
				Remediation: `use the error of f.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead`,
			}},
		},
		{
			name: "Close only set aside with a blank - should leave it, somebody chose so",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Create(name)
	err = write(f)
	_ = f.Close()
	return err
}`,
		},
		{
			name: "deferred Close after Sync - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	f, err := os.Create(name)
	defer f.Close()
	write(f)
	return f.Sync()
}`,
		},
		{
			name: "upgraded connection and a generic pool - should pass",
			path: "worker.go",
			src: `package worker
func run() error {
	c, err := upgrader.Upgrade(w, r, nil)
	defer c.Close()
	c.WriteMessage(1, hello)
	pool := NewPool[int]()
	defer pool.Close()
	return writeRows(ctx, pool)
}`,
		},
		{
			name: "two writers closed on one line - should report them in order",
			path: "worker.go",
			src: `package worker
func run() { a, b := 1, 2; a = gzip.NewWriter(x); b = gzip.NewWriter(y); defer b.Close(); defer a.Close() }`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        2,
				Rule:        "close-error-unused",
				Message:     "the error of a.Close() is not used, and a was written to",
				Remediation: "use the error of a.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead",
			}, {
				File:        "worker.go",
				Line:        2,
				Rule:        "close-error-unused",
				Message:     "the error of b.Close() is not used, and b was written to",
				Remediation: "use the error of b.Close(): return it, or log it where nothing can be returned; if writing failed and Close would publish the output, abort instead",
			}},
		},
		{
			name: "structured log with err key - should report log-error-key",
			path: "worker.go",
			src: `package worker
import "log/slog"
func run(log *slog.Logger, err error) {
	log.Warn("deferred", "err", err)
}`,
			expected: []Finding{{
				File:        "worker.go",
				Line:        4,
				Rule:        "log-error-key",
				Message:     `structured log uses "err" instead of "error"`,
				Remediation: `use "error" as the structured log key`,
			}},
		},
		{
			name: "test case without should phrasing - should report test-case-name",
			path: "foo_test.go",
			src: `package foo
import "testing"
func TestFoo(t *testing.T) {
	cases := []struct{ name string }{{name: "sorts the list"}}
	_ = cases
}`,
			expected: []Finding{{
				File:        "foo_test.go",
				Line:        4,
				Rule:        "test-case-name",
				Message:     `test case "sorts the list" does not match "<scenario> - should <expectation>"`,
				Remediation: `rename to "<scenario> - should <expectation>"`,
			}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CheckSource(tc.path, tc.src)
			if err != nil {
				t.Fatalf("CheckSource: %v", err)
			}
			if !reflect.DeepEqual(tc.expected, got) {
				t.Errorf("mismatch\nwant: %#v\ngot:  %#v", tc.expected, got)
			}
		})
	}
}
