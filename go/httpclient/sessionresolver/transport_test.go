package sessionresolver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransport_RoundTrip(t *testing.T) {
	tt := []struct {
		name                      string
		accepted                  string
		body                      io.Reader
		resolver                  *ResolverStub
		expectedStatus            int
		expectedSent              []string
		expectedResolveCalledWith []string
		expectedError             error
	}{
		{
			name:                      "session accepted - should send the request once",
			accepted:                  "one",
			body:                      strings.NewReader("hello"),
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "one"}}},
			expectedStatus:            http.StatusOK,
			expectedSent:              []string{"Bearer one hello"},
			expectedResolveCalledWith: []string{""},
		},
		{
			name:                      "session refused - should name the refused token and replay the whole body",
			accepted:                  "two",
			body:                      strings.NewReader("hello"),
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "one"}, {Token: "two"}}},
			expectedStatus:            http.StatusOK,
			expectedSent:              []string{"Bearer one hello", "Bearer two hello"},
			expectedResolveCalledWith: []string{"", "one"},
		},
		{
			name:                      "replacement refused too - should return the refusal after one replay",
			accepted:                  "never",
			body:                      strings.NewReader("hello"),
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "one"}, {Token: "two"}}},
			expectedStatus:            http.StatusUnauthorized,
			expectedSent:              []string{"Bearer one hello", "Bearer two hello"},
			expectedResolveCalledWith: []string{"", "one"},
		},
		{
			name:                      "body can only be read once - should return the refusal without a replay",
			accepted:                  "two",
			body:                      io.NopCloser(strings.NewReader("hello")),
			resolver:                  &ResolverStub{ResolveOutputs: []Session{{Token: "one"}}},
			expectedStatus:            http.StatusUnauthorized,
			expectedSent:              []string{"Bearer one hello"},
			expectedResolveCalledWith: []string{""},
		},
		{
			name:                      "no session to be had - should return the reason without sending",
			resolver:                  &ResolverStub{ResolveError: errDisconnected},
			expectedResolveCalledWith: []string{""},
			expectedError:             fmt.Errorf("resolve session: %w", errDisconnected),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				sent = append(sent, r.Header.Get("Authorization")+" "+string(body))
				if r.Header.Get("Authorization") != "Bearer "+tc.accepted {
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer srv.Close()

			req, err := http.NewRequest(http.MethodPost, srv.URL, tc.body)
			require.NoError(t, err)
			resp, err := NewTransport(nil, tc.resolver, Options{}).RoundTrip(req)
			status := 0
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				require.NoError(t, err)
				status = resp.StatusCode
				resp.Body.Close()
			}
			assert.Equal(t, tc.expectedStatus, status)
			assert.Equal(t, tc.expectedSent, sent)
			assert.Equal(t, tc.expectedResolveCalledWith, tc.resolver.ResolveCalledWith)
			assert.Empty(t, req.Header.Get("Authorization"))
		})
	}
}

func TestTransport_RoundTrip_CantReplay(t *testing.T) {
	tt := []struct {
		name           string
		getBodyError   error
		resolver       *ResolverStub
		expectedStatus int
		expectedClosed bool
		expectedError  error
	}{
		{
			name:           "no replacement to be had - should return the reason and close the replay's body",
			resolver:       &ResolverStub{ResolveOutputs: []Session{{Token: "one"}}, ReplaceError: errDisconnected},
			expectedClosed: true,
			expectedError:  fmt.Errorf("replace refused session: %w", errDisconnected),
		},
		{
			name:           "body can't be read again - should return the refusal",
			getBodyError:   assert.AnError,
			resolver:       &ResolverStub{ResolveOutputs: []Session{{Token: "one"}}},
			expectedStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer srv.Close()

			req, err := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader("hello"))
			require.NoError(t, err)
			replay := &closeRecorder{Reader: strings.NewReader("hello")}
			req.GetBody = func() (io.ReadCloser, error) { return replay, tc.getBodyError }

			resp, err := NewTransport(nil, tc.resolver, Options{}).RoundTrip(req)
			status := 0
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				require.NoError(t, err)
				status = resp.StatusCode
				resp.Body.Close()
			}
			assert.Equal(t, tc.expectedStatus, status)
			assert.Equal(t, tc.expectedClosed, replay.Closed)
		})
	}
}

func TestTransport_RoundTrip_NoSessionClosesTheBody(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("hello")}
	req, err := http.NewRequest(http.MethodPost, "http://remote.test", body)
	require.NoError(t, err)
	_, err = NewTransport(nil, &ResolverStub{ResolveError: errDisconnected}, Options{}).RoundTrip(req)
	assert.EqualError(t, err, "resolve session: user disconnected")
	assert.True(t, body.Closed)
}

func TestTransport_RoundTrip_ConnectionFails(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resolver := &ResolverStub{ResolveOutputs: []Session{{Token: "one"}}}
	_, err = NewTransport(nil, resolver, Options{}).RoundTrip(req)
	assert.ErrorContains(t, err, "connection refused")
	assert.Equal(t, []string{""}, resolver.ResolveCalledWith)
}

func TestTransport_RoundTrip_Reuse(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	tt := []struct {
		name                      string
		expiresAt                 time.Time
		expectedResolveCalledWith []string
	}{
		{
			name:                      "session with time left - should serve both requests",
			expiresAt:                 now.Add(2 * time.Minute),
			expectedResolveCalledWith: []string{""},
		},
		{
			name:                      "session inside the expiry window - should be replaced before the next request",
			expiresAt:                 now.Add(30 * time.Second),
			expectedResolveCalledWith: []string{"", ""},
		},
		{
			name:                      "session without an expiry - should serve both requests",
			expectedResolveCalledWith: []string{""},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			defer srv.Close()
			session := Session{Token: "one", ExpiresAt: tc.expiresAt}
			resolver := &ResolverStub{ResolveOutputs: []Session{session, session}}
			client := &http.Client{Transport: NewTransport(nil, resolver, Options{Now: func() time.Time { return now }})}

			for range 2 {
				resp, err := client.Get(srv.URL)
				require.NoError(t, err)
				resp.Body.Close()
			}
			assert.Equal(t, tc.expectedResolveCalledWith, resolver.ResolveCalledWith)
		})
	}
}

func TestTransport_RoundTrip_LateRefusalOfAReplacedToken(t *testing.T) {
	slowArrived, releaseSlow := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer old" {
			return
		}
		if r.URL.Path == "/slow" {
			close(slowArrived)
			<-releaseSlow
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	resolver := &ResolverStub{ResolveOutputs: []Session{{Token: "old"}, {Token: "new"}, {Token: "wasted"}}}
	client := &http.Client{Transport: NewTransport(nil, resolver, Options{})}

	type result struct {
		status int
		err    error
	}
	get := func(path string) result {
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			return result{err: err}
		}
		resp.Body.Close()
		return result{status: resp.StatusCode}
	}

	slow := make(chan result, 1)
	go func() { slow <- get("/slow") }()
	<-slowArrived

	assert.Equal(t, result{status: http.StatusOK}, get("/fast"))
	close(releaseSlow)
	assert.Equal(t, result{status: http.StatusOK}, <-slow)

	refreshes := resolver.ResolveCalledWith[1:]
	assert.Equal(t, []string{"old"}, refreshes)
}

var errDisconnected = errors.New("user disconnected")

type ResolverStub struct {
	Resolver

	mu                sync.Mutex
	ResolveCalledWith []string
	ResolveOutputs    []Session
	ResolveError      error
	ReplaceError      error
}

func (s *ResolverStub) Resolve(ctx context.Context, rejected string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ResolveCalledWith = append(s.ResolveCalledWith, rejected)
	if s.ResolveError != nil {
		return Session{}, s.ResolveError
	}
	if rejected != "" && s.ReplaceError != nil {
		return Session{}, s.ReplaceError
	}
	return s.ResolveOutputs[len(s.ResolveCalledWith)-1], nil
}

type closeRecorder struct {
	io.Reader

	Closed bool
}

func (c *closeRecorder) Close() error {
	c.Closed = true
	return nil
}
