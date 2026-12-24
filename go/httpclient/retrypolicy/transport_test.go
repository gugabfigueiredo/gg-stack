package retrypolicy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransport_RoundTrip(t *testing.T) {
	errReset := errors.New("connection reset")

	tt := []struct {
		name           string
		policy         Policy
		body           io.Reader
		timeout        time.Duration
		api            *APIStub
		expectedStatus int
		expectedSent   []string
		expectedTook   time.Duration
		expectedError  error
	}{
		{
			name:           "no policy - should send once",
			body:           strings.NewReader("hello"),
			api:            &APIStub{Statuses: []int{503}},
			expectedStatus: 503,
			expectedSent:   []string{"hello"},
		},
		{
			name:           "policy says again - should wait and replay the whole body",
			policy:         threeTries,
			body:           strings.NewReader("hello"),
			api:            &APIStub{Statuses: []int{503, 200}},
			expectedStatus: 200,
			expectedSent:   []string{"hello", "hello"},
			expectedTook:   time.Second,
		},
		{
			name:           "connection fails - should let the policy decide on that too",
			policy:         threeTries,
			body:           strings.NewReader("hello"),
			api:            &APIStub{Errors: []error{errReset}, Statuses: []int{0, 200}},
			expectedStatus: 200,
			expectedSent:   []string{"hello", "hello"},
			expectedTook:   time.Second,
		},
		{
			name:           "policy gives up - should return the last answer",
			policy:         threeTries,
			body:           strings.NewReader("hello"),
			api:            &APIStub{Statuses: []int{503, 503, 503}},
			expectedStatus: 503,
			expectedSent:   []string{"hello", "hello", "hello"},
			expectedTook:   3 * time.Second,
		},
		{
			name:          "policy gives up on a failed connection - should return the last error",
			policy:        threeTries,
			body:          strings.NewReader("hello"),
			api:           &APIStub{Errors: []error{errReset, errReset, errReset}},
			expectedSent:  []string{"hello", "hello", "hello"},
			expectedTook:  3 * time.Second,
			expectedError: errReset,
		},
		{
			name:           "body can only be read once - should return the answer without a replay",
			policy:         threeTries,
			body:           io.NopCloser(strings.NewReader("hello")),
			api:            &APIStub{Statuses: []int{503}},
			expectedStatus: 503,
			expectedSent:   []string{"hello"},
		},
		{
			name:           "next try comes after the deadline - should return the answer at once",
			policy:         threeTries,
			body:           strings.NewReader("hello"),
			timeout:        500 * time.Millisecond,
			api:            &APIStub{Statuses: []int{503}},
			expectedStatus: 503,
			expectedSent:   []string{"hello"},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if tc.timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.timeout)
					defer cancel()
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://remote.test", tc.body)
				require.NoError(t, err)

				start := time.Now()
				resp, err := NewTransport(tc.api, tc.policy).RoundTrip(req)
				status := 0
				if tc.expectedError != nil {
					assert.EqualError(t, err, tc.expectedError.Error())
				} else {
					require.NoError(t, err)
					status = resp.StatusCode
					resp.Body.Close()
				}
				assert.Equal(t, tc.expectedStatus, status)
				assert.Equal(t, tc.expectedSent, tc.api.Sent)
				assert.Equal(t, tc.expectedTook, time.Since(start))
				assert.Equal(t, len(tc.api.Sent), tc.api.Closed)
			})
		})
	}
}

func TestTransport_RoundTrip_CancelledWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://remote.test", nil)
		require.NoError(t, err)

		start := time.Now()
		_, err = NewTransport(&APIStub{Statuses: []int{503}}, threeTries).RoundTrip(req)
		assert.EqualError(t, err, context.Canceled.Error())
		assert.Equal(t, 100*time.Millisecond, time.Since(start))
	})
}

func TestTransport_RoundTrip_CancelledWhileSending(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://remote.test", nil)
	require.NoError(t, err)
	api := &APIStub{Errors: []error{context.Canceled}, OnSend: cancel}

	_, err = NewTransport(api, func(Attempt) (time.Duration, bool) {
		t.Error("policy was asked about a cancelled request")
		return 0, false
	}).RoundTrip(req)
	assert.EqualError(t, err, context.Canceled.Error())
	assert.Len(t, api.Sent, 1)
}

func TestTransport_RoundTrip_BodyCantBeReadAgain(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://remote.test", strings.NewReader("hello"))
	require.NoError(t, err)
	req.GetBody = func() (io.ReadCloser, error) { return nil, assert.AnError }
	api := &APIStub{Statuses: []int{503}}

	resp, err := NewTransport(api, threeTries).RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, 503, resp.StatusCode)
	assert.Equal(t, 0, api.Closed)
}

func TestTransport_RoundTrip_CancelledBeforeTheReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://remote.test", strings.NewReader("hello"))
		require.NoError(t, err)
		replay := &closeRecorder{Reader: strings.NewReader("hello")}
		req.GetBody = func() (io.ReadCloser, error) { return replay, nil }

		_, err = NewTransport(&APIStub{Statuses: []int{503}}, threeTries).RoundTrip(req)
		assert.EqualError(t, err, context.Canceled.Error())
		assert.True(t, replay.Closed)
	})
}

func TestNewTransport_Defaults(t *testing.T) {
	assert.Equal(t, http.DefaultTransport, NewTransport(nil, nil).base)
}

func threeTries(a Attempt) (time.Duration, bool) {
	if a.Number == 3 || (a.Err == nil && a.Response.StatusCode != http.StatusServiceUnavailable) {
		return 0, false
	}
	return time.Duration(a.Number) * time.Second, true
}

type APIStub struct {
	Statuses []int
	Errors   []error
	Sent     []string
	Closed   int
	OnSend   func()
}

func (s *APIStub) RoundTrip(req *http.Request) (*http.Response, error) {
	try := len(s.Sent)
	body := ""
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		body = string(raw)
	}
	s.Sent = append(s.Sent, body)
	if s.OnSend != nil {
		s.OnSend()
	}
	if try < len(s.Errors) && s.Errors[try] != nil {
		s.Closed++
		return nil, s.Errors[try]
	}
	return &http.Response{StatusCode: s.Statuses[try], Body: &bodyStub{api: s}}, nil
}

type bodyStub struct{ api *APIStub }

func (b *bodyStub) Read([]byte) (int, error) { return 0, io.EOF }

func (b *bodyStub) Close() error {
	b.api.Closed++
	return nil
}

type closeRecorder struct {
	io.Reader

	Closed bool
}

func (c *closeRecorder) Close() error {
	c.Closed = true
	return nil
}
