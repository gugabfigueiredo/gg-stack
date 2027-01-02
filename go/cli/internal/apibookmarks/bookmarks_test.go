package apibookmarks

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/cli"
)

var _ cli.Bookmarks = (*Bookmarks)(nil)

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
