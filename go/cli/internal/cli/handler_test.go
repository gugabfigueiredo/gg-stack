package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
)

func TestHandler(t *testing.T) {
	tt := []struct {
		name            string
		command         func(h *Handler, ctx context.Context, args []string) error
		args            []string
		status          int
		body            string
		expectedOutput  string
		expectedRequest string
		expectedError   string
	}{
		{
			name:            "add a url - should print the new bookmark",
			command:         (*Handler).Add,
			args:            []string{"https://go.dev"},
			status:          http.StatusCreated,
			body:            `{"id":1,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "1\tGo\thttps://go.dev\n",
			expectedRequest: "POST /bookmarks",
		},
		{
			name:            "add a url already saved - should return the reason the api gave",
			command:         (*Handler).Add,
			args:            []string{"https://go.dev"},
			status:          http.StatusConflict,
			body:            `{"error":"bookmark already exists"}`,
			expectedRequest: "POST /bookmarks",
			expectedError:   "add https://go.dev: already exists: bookmark already exists",
		},
		{
			name:            "get an id - should print that bookmark",
			command:         (*Handler).Get,
			args:            []string{"7"},
			status:          http.StatusOK,
			body:            `{"id":7,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "7\tGo\thttps://go.dev\n",
			expectedRequest: "GET /bookmarks/7",
		},
		{
			name:            "list with a limit - should print one bookmark per line",
			command:         (*Handler).List,
			args:            []string{"-limit", "2"},
			status:          http.StatusOK,
			body:            `[{"id":2,"url":"https://b.test","title":"B"},{"id":1,"url":"https://a.test","title":"A"}]`,
			expectedOutput:  "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
			expectedRequest: "GET /bookmarks?limit=2",
		},
		{
			name:          "get a non-numeric id - should return a usage error",
			command:       (*Handler).Get,
			args:          []string{"abc"},
			expectedError: "usage: id \"abc\" is not a number",
		},
		{
			name:          "list with an unknown flag - should return a usage error",
			command:       (*Handler).List,
			args:          []string{"-all"},
			expectedError: "usage: list: flag provided but not defined: -all",
		},
		{
			name:    "add without a url - should return a usage error",
			command: (*Handler).Add,

			expectedError: "usage: add takes one url, got 0",
		},
		{
			name:          "get two ids - should return a usage error",
			command:       (*Handler).Get,
			args:          []string{"1", "2"},
			expectedError: "usage: get takes one id, got 2",
		},
		{
			name:          "export without a file - should return a usage error",
			command:       (*Handler).Export,
			expectedError: "usage: export takes one file, got 0",
		},
		{
			name:          "list with an argument - should return a usage error",
			command:       (*Handler).List,
			args:          []string{"all"},
			expectedError: "usage: list takes no arguments, got \"all\"",
		},
		{
			name:            "get an unknown id - should return the reason the api gave",
			command:         (*Handler).Get,
			args:            []string{"9"},
			status:          http.StatusNotFound,
			body:            `{"error":"bookmark not found"}`,
			expectedRequest: "GET /bookmarks/9",
			expectedError:   "get 9: not found: bookmark not found",
		},
		{
			name:    "list while the api fails - should return the error",
			command: (*Handler).List,

			status:          http.StatusBadGateway,
			body:            `upstream down`,
			expectedRequest: "GET /bookmarks?limit=0",
			expectedError:   "list: status 502: upstream down",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				request = r.Method + " " + r.URL.RequestURI()
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			var output bytes.Buffer
			err := tc.command(NewHandler(clientOf(srv), &output), t.Context(), tc.args)
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output.String())
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestHandler_List_OutputClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":2,"url":"https://b.test","title":"B"}]`)
	}))
	defer srv.Close()

	err := NewHandler(clientOf(srv), &FileStub{WriteError: os.ErrClosed}).List(t.Context(), nil)
	assert.EqualError(t, err, "print bookmark 2: file already closed")
}

func TestHandler_Export(t *testing.T) {
	tt := []struct {
		name          string
		existing      string
		failSecond    bool
		expectedFile  string
		expectedError string
	}{
		{
			name:         "several pages - should write every bookmark",
			expectedFile: "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
		},
		{
			name:          "a page fails - should leave no partial file",
			failSecond:    true,
			expectedError: "export to FILE: status 502: upstream down",
		},
		{
			name:          "file already exists - should leave it alone",
			existing:      "keep me",
			expectedFile:  "keep me",
			expectedError: "export: open FILE: file exists",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch before := r.URL.Query().Get("before"); {
				case before == "":
					fmt.Fprint(w, `[{"id":2,"url":"https://b.test","title":"B"}]`)
				case tc.failSecond:
					http.Error(w, "upstream down", http.StatusBadGateway)
				case before == "2":
					fmt.Fprint(w, `[{"id":1,"url":"https://a.test","title":"A"}]`)
				default:
					fmt.Fprint(w, `[]`)
				}
			}))
			defer srv.Close()

			file := filepath.Join(t.TempDir(), "bookmarks.tsv")
			if tc.existing != "" {
				require.NoError(t, os.WriteFile(file, []byte(tc.existing), 0o644))
			}
			err := NewHandler(clientOf(srv), &bytes.Buffer{}).Export(t.Context(), []string{file})
			if tc.expectedError != "" {
				assert.EqualError(t, err, strings.ReplaceAll(tc.expectedError, "FILE", file))
			} else {
				assert.NoError(t, err)
			}
			written, _ := os.ReadFile(file)
			assert.Equal(t, tc.expectedFile, string(written))
			if tc.expectedFile == "" {
				assert.NoFileExists(t, file)
			}
		})
	}
}

func TestWriteAndClose(t *testing.T) {
	errDisk := errors.New("disk full")
	errClose := errors.New("close failed")

	tt := []struct {
		name          string
		file          *FileStub
		expectedError error
	}{
		{
			name: "write and close succeed - should return nothing",
			file: &FileStub{},
		},
		{
			name:          "only the close fails - should return its error",
			file:          &FileStub{CloseError: errClose},
			expectedError: errClose,
		},
		{
			name:          "write fails - should still close and return both errors",
			file:          &FileStub{WriteError: errDisk, CloseError: errClose},
			expectedError: errors.Join(fmt.Errorf("print bookmark 1: %w", errDisk), errClose),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			bookmarks := func(yield func(bookmarkapi.Bookmark, error) bool) {
				yield(bookmarkapi.Bookmark{ID: 1}, nil)
			}
			err := writeAndClose(tc.file, bookmarks)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.True(t, tc.file.Closed)
		})
	}
}

func clientOf(srv *httptest.Server) *bookmarkapi.Client {
	return bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: srv.URL})
}

type FileStub struct {
	WriteError error
	CloseError error
	Closed     bool
}

func (f *FileStub) Write(p []byte) (int, error) {
	return len(p), f.WriteError
}

func (f *FileStub) Close() error {
	f.Closed = true
	return f.CloseError
}
