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
		log.Error("sync", "err", err)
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
		log.Warn("deferred", "err", err)
		return nil
	}
	return nil
}`,
		},
		{
			name: "defer Close on os.Create file - should report defer-close-write",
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
				Rule:        "defer-close-write",
				Message:     "defer f.Close() discards write-flush errors on a writable file",
				Remediation: "return errors.Join(writeErr, f.Close()) instead",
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
