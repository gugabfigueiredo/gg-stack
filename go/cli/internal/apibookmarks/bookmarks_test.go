package apibookmarks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/cli"
)

var _ cli.Bookmarks = (*Bookmarks)(nil)

func TestBookmarks_One(t *testing.T) {
	add := func(b *Bookmarks, ctx context.Context) (cli.Bookmark, error) { return b.Add(ctx, "https://a.test") }
	get := func(b *Bookmarks, ctx context.Context) (cli.Bookmark, error) { return b.Get(ctx, 1) }

	tt := []struct {
		name            string
		call            func(b *Bookmarks, ctx context.Context) (cli.Bookmark, error)
		status          int
		body            string
		expectedOutput  cli.Bookmark
		expectedRequest string
		expectedError   string
	}{
		{
			name:            "add a page - should return the saved bookmark",
			call:            add,
			status:          http.StatusCreated,
			body:            `{"id":1,"url":"https://a.test","title":"A"}`,
			expectedOutput:  cli.Bookmark{ID: 1, URL: "https://a.test", Title: "A"},
			expectedRequest: "POST /bookmarks",
		},
		{
			name:            "add a page already saved - should return the reason the api gave",
			call:            add,
			status:          http.StatusConflict,
			body:            `{"error":"bookmark already exists"}`,
			expectedRequest: "POST /bookmarks",
			expectedError:   "already exists: bookmark already exists",
		},
		{
			name:            "get a bookmark - should return it",
			call:            get,
			status:          http.StatusOK,
			body:            `{"id":1,"url":"https://a.test","title":"A"}`,
			expectedOutput:  cli.Bookmark{ID: 1, URL: "https://a.test", Title: "A"},
			expectedRequest: "GET /bookmarks/1",
		},
		{
			name:            "get an unknown bookmark - should return the reason the api gave",
			call:            get,
			status:          http.StatusNotFound,
			body:            `{"error":"bookmark not found"}`,
			expectedRequest: "GET /bookmarks/1",
			expectedError:   "not found: bookmark not found",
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

			output, err := tc.call(New(bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: srv.URL})), t.Context())
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestBookmarks_List(t *testing.T) {
	tt := []struct {
		name           string
		status         int
		body           string
		expectedOutput []cli.Bookmark
		expectedError  string
	}{
		{
			name:           "two bookmarks - should keep what the commands show, in the api's order",
			status:         http.StatusOK,
			body:           `[{"id":2,"url":"https://b.test","title":"B","titleTries":3},{"id":1,"url":"https://a.test","title":"A"}]`,
			expectedOutput: []cli.Bookmark{{ID: 2, URL: "https://b.test", Title: "B"}, {ID: 1, URL: "https://a.test", Title: "A"}},
		},
		{
			name:          "the api fails - should return its error and no bookmarks",
			status:        http.StatusBadGateway,
			body:          "upstream down",
			expectedError: "status 502: upstream down",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			output, err := New(bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: srv.URL})).List(t.Context(), 2)
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestBookmarks_All(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("before") != "" {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, `[{"id":2,"url":"https://b.test","title":"B"},{"id":1,"url":"https://a.test","title":"A"}]`)
	}))
	defer srv.Close()
	bookmarks := New(bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: srv.URL}))

	var ids []int64
	var last error
	for b, err := range bookmarks.All(t.Context()) {
		ids, last = append(ids, b.ID), err
	}
	assert.Equal(t, []int64{2, 1, 0}, ids)
	assert.EqualError(t, last, "status 502: upstream down")

	for b := range bookmarks.All(t.Context()) {
		assert.Equal(t, int64(2), b.ID)
		break
	}
}
