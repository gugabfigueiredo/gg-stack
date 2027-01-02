package main

import (
	"bytes"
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

func TestRun(t *testing.T) {
	tt := []struct {
		name            string
		args            []string
		status          int
		body            string
		expectedOutput  string
		expectedRequest string
		expectedCode    int
		expectedError   string
	}{
		{
			name:            "add a url - should print the new bookmark",
			args:            []string{"add", "https://go.dev"},
			status:          http.StatusCreated,
			body:            `{"id":1,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "1\tGo\thttps://go.dev\n",
			expectedRequest: "POST /bookmarks",
		},
		{
			name:            "add a url already saved - should return the reason the api gave",
			args:            []string{"add", "https://go.dev"},
			status:          http.StatusConflict,
			body:            `{"error":"bookmark already exists"}`,
			expectedRequest: "POST /bookmarks",
			expectedCode:    1,
			expectedError:   "bookmarks: add https://go.dev: already exists: bookmark already exists",
		},
		{
			name:            "get an id - should print that bookmark",
			args:            []string{"get", "7"},
			status:          http.StatusOK,
			body:            `{"id":7,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "7\tGo\thttps://go.dev\n",
			expectedRequest: "GET /bookmarks/7",
		},
		{
			name:            "list with a limit - should print one bookmark per line",
			args:            []string{"list", "-limit", "2"},
			status:          http.StatusOK,
			body:            `[{"id":2,"url":"https://b.test","title":"B"},{"id":1,"url":"https://a.test","title":"A"}]`,
			expectedOutput:  "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
			expectedRequest: "GET /bookmarks?limit=2",
		},
		{
			name:          "get a non-numeric id - should return a usage error",
			args:          []string{"get", "abc"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: id \"abc\" is not a number",
		},
		{
			name:          "list with an unknown flag - should return a usage error",
			args:          []string{"list", "-all"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: list: flag provided but not defined: -all",
		},
		{
			name:          "add without a url - should return a usage error",
			args:          []string{"add"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: add takes one url, got 0",
		},
		{
			name:          "get two ids - should return a usage error",
			args:          []string{"get", "1", "2"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: get takes one id, got 2",
		},
		{
			name:          "export without a file - should return a usage error",
			args:          []string{"export"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: export takes one file, got 0",
		},
		{
			name:          "list with an argument - should return a usage error",
			args:          []string{"list", "all"},
			expectedCode:  2,
			expectedError: "bookmarks: usage: list takes no arguments, got \"all\"",
		},
		{
			name:            "get an unknown id - should return the reason the api gave",
			args:            []string{"get", "9"},
			status:          http.StatusNotFound,
			body:            `{"error":"bookmark not found"}`,
			expectedRequest: "GET /bookmarks/9",
			expectedCode:    1,
			expectedError:   "bookmarks: get 9: not found: bookmark not found",
		},
		{
			name:            "list while the api fails - should return the error",
			args:            []string{"list"},
			status:          http.StatusBadGateway,
			body:            `upstream down`,
			expectedRequest: "GET /bookmarks?limit=0",
			expectedCode:    1,
			expectedError:   "bookmarks: list: status 502: upstream down",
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
			t.Setenv("BOOKMARKS_API_URL", srv.URL)

			var output, errs bytes.Buffer
			code := run(tc.args, &output, &errs)
			assert.Equal(t, tc.expectedCode, code)
			printed, _, _ := strings.Cut(errs.String(), "\n")
			assert.Equal(t, tc.expectedError, printed)
			assert.Equal(t, tc.expectedOutput, output.String())
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestRun_OutputClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":2,"url":"https://b.test","title":"B"}]`)
	}))
	defer srv.Close()
	t.Setenv("BOOKMARKS_API_URL", srv.URL)

	var errs bytes.Buffer
	code := run([]string{"list"}, &FileStub{WriteError: os.ErrClosed}, &errs)
	assert.Equal(t, 1, code)
	assert.Equal(t, "bookmarks: print bookmark 2: file already closed\n", errs.String())
}

func TestRun_Export(t *testing.T) {
	tt := []struct {
		name          string
		existing      string
		failSecond    bool
		expectedFile  string
		expectedCode  int
		expectedError string
	}{
		{
			name:         "several pages - should write every bookmark",
			expectedFile: "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
		},
		{
			name:          "a page fails - should leave no partial file",
			failSecond:    true,
			expectedCode:  1,
			expectedError: "bookmarks: export to FILE: status 502: upstream down\n",
		},
		{
			name:          "file already exists - should leave it alone",
			existing:      "keep me",
			expectedFile:  "keep me",
			expectedCode:  1,
			expectedError: "bookmarks: export: open FILE: file exists\n",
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
			t.Setenv("BOOKMARKS_API_URL", srv.URL)

			file := filepath.Join(t.TempDir(), "bookmarks.tsv")
			if tc.existing != "" {
				require.NoError(t, os.WriteFile(file, []byte(tc.existing), 0o644))
			}
			var errs bytes.Buffer
			code := run([]string{"export", file}, &bytes.Buffer{}, &errs)
			assert.Equal(t, tc.expectedCode, code)
			assert.Equal(t, strings.ReplaceAll(tc.expectedError, "FILE", file), errs.String())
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
