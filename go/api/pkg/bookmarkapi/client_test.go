package bookmarkapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestClient_Add(t *testing.T) {
	tt := []struct {
		name            string
		status          int
		body            string
		expectedOutput  Bookmark
		expectedRequest string
		expectedError   error
	}{
		{
			name:            "api accepts the url - should return the created bookmark",
			status:          http.StatusCreated,
			body:            `{"id":1,"url":"https://go.dev","title":"Go","createdAt":"2026-12-21T09:00:00Z"}`,
			expectedOutput:  Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", CreatedAt: created},
			expectedRequest: `POST /bookmarks {"url":"https://go.dev"}`,
		},
		{
			name:            "api refuses with a reason - should return ErrDuplicate and the reason",
			status:          http.StatusConflict,
			body:            `{"error":"bookmark already exists"}`,
			expectedRequest: `POST /bookmarks {"url":"https://go.dev"}`,
			expectedError:   fmt.Errorf("%w: bookmark already exists", ErrDuplicate),
		},
		{
			name:            "proxy fails with plain text - should return the status and the text",
			status:          http.StatusBadGateway,
			body:            "upstream down\n",
			expectedRequest: `POST /bookmarks {"url":"https://go.dev"}`,
			expectedError:   errors.New("status 502: upstream down"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			srv := httptest.NewServer(respond(tc.status, tc.body, &request))
			defer srv.Close()

			output, err := NewClient(Options{BaseURL: srv.URL}).Add(context.Background(), "https://go.dev")
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestClient_Failures(t *testing.T) {
	tt := []struct {
		name          string
		status        int
		expectedError error
	}{
		{
			name:          "bad request - should be ErrInvalid",
			status:        http.StatusBadRequest,
			expectedError: ErrInvalid,
		},
		{
			name:          "body too large - should be ErrInvalid",
			status:        http.StatusRequestEntityTooLarge,
			expectedError: ErrInvalid,
		},
		{
			name:          "unknown id - should be ErrNotFound",
			status:        http.StatusNotFound,
			expectedError: ErrNotFound,
		},
		{
			name:          "conflict - should be ErrDuplicate",
			status:        http.StatusConflict,
			expectedError: ErrDuplicate,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			srv := httptest.NewServer(respond(tc.status, `{"error":"reason"}`, &request))
			defer srv.Close()

			_, err := NewClient(Options{BaseURL: srv.URL}).Get(context.Background(), 7)
			assert.ErrorIs(t, err, tc.expectedError)
		})
	}
}

func TestClient_Lists(t *testing.T) {
	tt := []struct {
		name            string
		list            func(*Client) ([]Bookmark, error)
		body            string
		expectedOutput  []Bookmark
		expectedRequest string
	}{
		{
			name:            "newest bookmarks - should ask for them up to the limit",
			list:            func(c *Client) ([]Bookmark, error) { return c.List(context.Background(), 5) },
			body:            `[{"id":2,"url":"https://b.test","title":"B","createdAt":"2026-12-21T09:00:00Z"}]`,
			expectedOutput:  []Bookmark{{ID: 2, URL: "https://b.test", Title: "B", CreatedAt: created}},
			expectedRequest: "GET /bookmarks?limit=5 ",
		},
		{
			name:            "untitled bookmarks - should ask for them up to the limit",
			list:            func(c *Client) ([]Bookmark, error) { return c.ListUntitled(context.Background(), 5) },
			body:            `[]`,
			expectedOutput:  []Bookmark{},
			expectedRequest: "GET /bookmarks/untitled?limit=5 ",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			srv := httptest.NewServer(respond(http.StatusOK, tc.body, &request))
			defer srv.Close()

			output, err := tc.list(NewClient(Options{BaseURL: srv.URL}))
			assert.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestClient_All(t *testing.T) {
	tt := []struct {
		name             string
		pages            map[string]string
		expectedOutput   []int64
		expectedRequests []string
		expectedError    error
	}{
		{
			name: "several pages - should follow them until an empty one",
			pages: map[string]string{
				"/bookmarks?limit=100":          `[{"id":4},{"id":3}]`,
				"/bookmarks?limit=100&before=3": `[{"id":1}]`,
				"/bookmarks?limit=100&before=1": `[]`,
			},
			expectedOutput:   []int64{4, 3, 1},
			expectedRequests: []string{"/bookmarks?limit=100", "/bookmarks?limit=100&before=3", "/bookmarks?limit=100&before=1"},
		},
		{
			name: "second page fails - should return the first page, then the error",
			pages: map[string]string{
				"/bookmarks?limit=100": `[{"id":4},{"id":3}]`,
			},
			expectedOutput:   []int64{4, 3},
			expectedRequests: []string{"/bookmarks?limit=100", "/bookmarks?limit=100&before=3"},
			expectedError:    errors.New("status 502: page missing"),
		},
		{
			name: "server ignores the cursor - should stop with ErrStalled",
			pages: map[string]string{
				"/bookmarks?limit=100":          `[{"id":4},{"id":3}]`,
				"/bookmarks?limit=100&before=3": `[{"id":4},{"id":3}]`,
			},
			expectedOutput:   []int64{4, 3},
			expectedRequests: []string{"/bookmarks?limit=100", "/bookmarks?limit=100&before=3"},
			expectedError:    fmt.Errorf("%w: bookmark 4 came after 3", ErrStalled),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var requests []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.RequestURI())
				page, ok := tc.pages[r.URL.RequestURI()]
				if !ok {
					http.Error(w, "page missing", http.StatusBadGateway)
					return
				}
				fmt.Fprint(w, page)
			}))
			defer srv.Close()

			var (
				output []int64
				err    error
			)
			for b, pageErr := range NewClient(Options{BaseURL: srv.URL}).All(context.Background()) {
				if err = pageErr; err == nil {
					output = append(output, b.ID)
				}
			}
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedRequests, requests)
		})
	}
}

func TestClient_DeferTitle(t *testing.T) {
	var request string
	srv := httptest.NewServer(respond(http.StatusNoContent, "", &request))
	defer srv.Close()

	err := NewClient(Options{BaseURL: srv.URL}).DeferTitle(context.Background(), 7, created)
	assert.NoError(t, err)
	assert.Equal(t, `POST /bookmarks/7/title/defer {"nextTry":"2026-12-21T09:00:00Z"}`, request)
}

func TestClient_SetTitle(t *testing.T) {
	tt := []struct {
		name            string
		status          int
		body            string
		expectedRequest string
		expectedError   error
	}{
		{
			name:            "stored id - should send the title",
			status:          http.StatusNoContent,
			expectedRequest: `PUT /bookmarks/7/title {"title":"Go"}`,
		},
		{
			name:            "unknown id - should return ErrNotFound and the reason",
			status:          http.StatusNotFound,
			body:            `{"error":"bookmark not found"}`,
			expectedRequest: `PUT /bookmarks/7/title {"title":"Go"}`,
			expectedError:   fmt.Errorf("%w: bookmark not found", ErrNotFound),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var request string
			srv := httptest.NewServer(respond(tc.status, tc.body, &request))
			defer srv.Close()

			err := NewClient(Options{BaseURL: srv.URL + "/"}).SetTitle(context.Background(), 7, "Go")
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedRequest, request)
		})
	}
}

func TestClient_NoAnswer(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	var request string
	malformed := httptest.NewServer(respond(http.StatusOK, `[{"id":2,"url":"https://b.test"},{"id":"one"}]`, &request))
	defer malformed.Close()
	cutShort := httptest.NewServer(respond(http.StatusOK, `[{"id":2`, &request))
	defer cutShort.Close()
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer silent.Close()
	// WHY: closed last, or the next server may be given its port and answer.
	down.Close()

	tt := []struct {
		name          string
		baseURL       string
		expectedError string
	}{
		{
			name:          "base URL isn't one - should fail before sending",
			baseURL:       "://",
			expectedError: "build request: ",
		},
		{
			name:          "api down - should return the error",
			baseURL:       down.URL,
			expectedError: "send request: ",
		},
		{
			name:          "api never answers - should give up after the timeout",
			baseURL:       silent.URL,
			expectedError: "Client.Timeout exceeded",
		},
		{
			name:          "answer of another shape - should not return the part that fits",
			baseURL:       malformed.URL,
			expectedError: "decode response: json: cannot unmarshal string into Go struct field Bookmark.id of type int64",
		},
		{
			name:          "answer cut short - should return the error",
			baseURL:       cutShort.URL,
			expectedError: "decode response: unexpected EOF",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := NewClient(Options{BaseURL: tc.baseURL, Timeout: 100 * time.Millisecond}).List(context.Background(), 5)
			assert.ErrorContains(t, err, tc.expectedError)
			assert.Nil(t, output)
		})
	}
}

func TestClient_All_ConsumerStops(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `[{"id":4},{"id":3}]`)
	}))
	defer srv.Close()

	for b, err := range NewClient(Options{BaseURL: srv.URL}).All(context.Background()) {
		assert.NoError(t, err)
		assert.Equal(t, Bookmark{ID: 4}, b)
		break
	}
	assert.Equal(t, 1, requests)
}

func TestClient_DeferTitle_UnsendableTime(t *testing.T) {
	err := NewClient(Options{}).DeferTitle(context.Background(), 7, created.AddDate(9000, 0, 0))
	assert.ErrorContains(t, err, "encode request: ")
}

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient(Options{})
	assert.Equal(t, defaultBaseURL, c.baseURL)
	assert.Equal(t, defaultTimeout, c.http.Timeout)
}

var created = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func respond(status int, body string, request *string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		*request = fmt.Sprintf("%s %s %s", r.Method, r.URL.RequestURI(), sent)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}
