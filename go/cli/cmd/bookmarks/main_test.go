package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

const usage = `usage: bookmarks <command>

  add <url>        save a page
  get <id>         show one bookmark
  list [-limit n]  show the newest bookmarks
  export <file>    write every bookmark to a new file

Reads the API address from BOOKMARKS_API_URL (default http://localhost:8080).
`

func TestRun(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bookmarks.tsv")

	tt := []struct {
		name            string
		args            []string
		status          int
		body            string
		expectedCode    int
		expectedOutput  string
		expectedErrs    string
		expectedRequest string
	}{
		{
			name:            "add - should save the page at the address from the environment",
			args:            []string{"add", "https://go.dev"},
			status:          http.StatusCreated,
			body:            `{"id":1,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "1\tGo\thttps://go.dev\n",
			expectedRequest: "POST /bookmarks",
		},
		{
			name:            "get - should show the bookmark",
			args:            []string{"get", "7"},
			status:          http.StatusOK,
			body:            `{"id":7,"url":"https://go.dev","title":"Go"}`,
			expectedOutput:  "7\tGo\thttps://go.dev\n",
			expectedRequest: "GET /bookmarks/7",
		},
		{
			name:            "list - should show the newest bookmarks",
			args:            []string{"list", "-limit", "1"},
			status:          http.StatusOK,
			body:            `[{"id":2,"url":"https://b.test","title":"B"}]`,
			expectedOutput:  "2\tB\thttps://b.test\n",
			expectedRequest: "GET /bookmarks?limit=1",
		},
		{
			name:            "export - should ask for every bookmark",
			args:            []string{"export", file},
			status:          http.StatusOK,
			body:            `[]`,
			expectedRequest: "GET /bookmarks?limit=100",
		},
		{
			name:            "the api refuses - should print its reason and exit 1",
			args:            []string{"get", "9"},
			status:          http.StatusNotFound,
			body:            `{"error":"bookmark not found"}`,
			expectedCode:    1,
			expectedErrs:    "bookmarks: get 9: not found: bookmark not found\n",
			expectedRequest: "GET /bookmarks/9",
		},
		{
			name:         "no command - should print the usage and exit 2",
			expectedCode: 2,
			expectedErrs: "bookmarks: usage: expected a command\n" + usage,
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
			assert.Equal(t, tc.expectedOutput, output.String())
			assert.Equal(t, tc.expectedErrs, errs.String())
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
	assert.FileExists(t, file)
}
