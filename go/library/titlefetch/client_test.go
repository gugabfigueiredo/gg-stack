package titlefetch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestClient_Title(t *testing.T) {
	tt := []struct {
		name              string
		status            int
		body              string
		expectedOutput    string
		expectedUserAgent string
		expectedError     error
	}{
		{
			name:              "page with a title - should return it unescaped and trimmed",
			status:            http.StatusOK,
			body:              "<html><head><title>\n  Go &amp; Docs \n</title></head></html>",
			expectedOutput:    "Go & Docs",
			expectedUserAgent: defaultUserAgent,
		},
		{
			name:              "page without a title - should return it empty",
			status:            http.StatusOK,
			body:              "<html><body>no head</body></html>",
			expectedUserAgent: defaultUserAgent,
		},
		{
			name:              "blank title - should return it empty",
			status:            http.StatusOK,
			body:              "<html><head><title> \n </title></head></html>",
			expectedUserAgent: defaultUserAgent,
		},
		{
			name:              "server error - should return the status and body",
			status:            http.StatusBadGateway,
			body:              "upstream down\n",
			expectedUserAgent: defaultUserAgent,
			expectedError:     errors.New("titlefetch: status 502: upstream down"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var userAgent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				userAgent = r.UserAgent()
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			output, err := NewClient(Options{}).Title(context.Background(), srv.URL)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedUserAgent, userAgent)
		})
	}
}

func TestClient_Title_StatusError(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	tt := []struct {
		name          string
		status        int
		retryAfter    string
		expectedError *StatusError
	}{
		{
			name:          "wait given in seconds - should carry it",
			status:        http.StatusTooManyRequests,
			retryAfter:    "120",
			expectedError: &StatusError{Code: http.StatusTooManyRequests, Reason: "busy", Wait: 2 * time.Minute},
		},
		{
			name:          "wait given as a date - should carry the time left until it",
			status:        http.StatusServiceUnavailable,
			retryAfter:    "Mon, 21 Dec 2026 09:05:00 GMT",
			expectedError: &StatusError{Code: http.StatusServiceUnavailable, Reason: "busy", Wait: 5 * time.Minute},
		},
		{
			name:          "date already past - should carry no wait",
			status:        http.StatusServiceUnavailable,
			retryAfter:    "Mon, 21 Dec 2026 08:00:00 GMT",
			expectedError: &StatusError{Code: http.StatusServiceUnavailable, Reason: "busy"},
		},
		{
			name:          "wait below zero - should carry no wait",
			status:        http.StatusTooManyRequests,
			retryAfter:    "-5",
			expectedError: &StatusError{Code: http.StatusTooManyRequests, Reason: "busy"},
		},
		{
			name:          "unreadable wait - should carry no wait",
			status:        http.StatusTooManyRequests,
			retryAfter:    "soon",
			expectedError: &StatusError{Code: http.StatusTooManyRequests, Reason: "busy"},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", tc.retryAfter)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, "busy")
			}))
			defer srv.Close()

			_, err := NewClient(Options{Now: func() time.Time { return now }}).Title(context.Background(), srv.URL)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestClient_Title_NoAnswer(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	cutShort := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, "<title>Docs</title>")
	}))
	defer cutShort.Close()
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer silent.Close()

	tt := []struct {
		name          string
		pageURL       string
		expectedError string
	}{
		{
			name:          "not a URL - should fail before sending",
			pageURL:       "://",
			expectedError: `titlefetch: build request: parse "://": missing protocol scheme`,
		},
		{
			name:          "server unreachable - should return the error",
			pageURL:       down.URL,
			expectedError: "titlefetch: send request: ",
		},
		{
			name:          "answer cut short - should not trust the title in it",
			pageURL:       cutShort.URL,
			expectedError: "titlefetch: read body: unexpected EOF",
		},
		{
			name:          "server never answers - should give up after the timeout",
			pageURL:       silent.URL,
			expectedError: "Client.Timeout exceeded",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := NewClient(Options{Timeout: 100 * time.Millisecond}).Title(context.Background(), tc.pageURL)
			assert.ErrorContains(t, err, tc.expectedError)
			assert.Empty(t, output)
		})
	}
}

func TestClient_Title_MaxBytes(t *testing.T) {
	page := "<title>Docs</title>"
	tt := []struct {
		name           string
		maxBytes       int64
		expectedOutput string
	}{
		{name: "title ends at the limit - should return it", maxBytes: int64(len(page)), expectedOutput: "Docs"},
		{name: "title goes past the limit - should return none rather than half of it", maxBytes: int64(len(page)) - 1},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, page)
			}))
			defer srv.Close()

			output, err := NewClient(Options{MaxBytes: tc.maxBytes}).Title(context.Background(), srv.URL)
			assert.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStatusError_RetryAfter(t *testing.T) {
	assert.Equal(t, time.Minute, (&StatusError{Wait: time.Minute}).RetryAfter())
}
