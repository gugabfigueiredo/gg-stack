package sharedpacer

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPacer_Wait(t *testing.T) {
	tt := []struct {
		name           string
		pauses         []time.Duration
		callers        int
		expectedOutput []time.Duration
	}{
		{
			name:           "several callers at once - should give one turn per interval",
			callers:        3,
			expectedOutput: []time.Duration{0, time.Second, 2 * time.Second},
		},
		{
			name:           "paused - should hold everyone, then go on pacing",
			pauses:         []time.Duration{time.Minute},
			callers:        2,
			expectedOutput: []time.Duration{time.Minute, time.Minute + time.Second},
		},
		{
			name:           "shorter pause after a longer one - should keep the longer",
			pauses:         []time.Duration{time.Minute, time.Second},
			callers:        1,
			expectedOutput: []time.Duration{time.Minute},
		},
		{
			name:           "pause over the maximum - should wait the maximum",
			pauses:         []time.Duration{24 * time.Hour},
			callers:        1,
			expectedOutput: []time.Duration{5 * time.Minute},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pacer := NewPacer(Options{Interval: time.Second, MaxPause: 5 * time.Minute})
				for _, d := range tc.pauses {
					pacer.Pause(d)
				}

				start := time.Now()
				output := make([]time.Duration, tc.callers)
				var wg sync.WaitGroup
				for i := range tc.callers {
					wg.Go(func() {
						assert.NoError(t, pacer.Wait(t.Context()))
						output[i] = time.Since(start)
					})
				}
				wg.Wait()
				slices.Sort(output)
				assert.Equal(t, tc.expectedOutput, output)
			})
		})
	}
}

func TestPacer_Wait_PausedWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pacer := NewPacer(Options{Interval: time.Second})
		require.NoError(t, pacer.Wait(t.Context()))

		start := time.Now()
		time.AfterFunc(500*time.Millisecond, func() { pacer.Pause(10 * time.Second) })
		require.NoError(t, pacer.Wait(t.Context()))
		assert.Equal(t, 10500*time.Millisecond, time.Since(start))
	})
}

func TestPacer_Wait_DeadlineBeforeTheTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pacer := NewPacer(Options{})
		pacer.Pause(time.Minute)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		start := time.Now()
		err := pacer.Wait(ctx)
		require.ErrorIs(t, err, ErrTooLate)
		assert.Equal(t, time.Duration(0), time.Since(start))
	})
}

func TestTransport_RoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		remote := &RemoteStub{Statuses: []int{http.StatusTooManyRequests, http.StatusOK}, start: start}
		throttled := func(resp *http.Response) (time.Duration, bool) {
			return time.Minute, resp.StatusCode == http.StatusTooManyRequests
		}
		pacer := NewPacer(Options{Interval: time.Second})
		one := &http.Client{Transport: NewTransport(remote, pacer, throttled)}
		other := &http.Client{Transport: NewTransport(remote, pacer, throttled)}

		for _, client := range []*http.Client{one, other} {
			resp, err := client.Get("http://remote.test")
			require.NoError(t, err)
			resp.Body.Close()
		}
		assert.Equal(t, []time.Duration{0, time.Minute}, remote.CalledAt)
	})
}

func TestPacer_Wait_Cancelled(t *testing.T) {
	tt := []struct {
		name         string
		after        time.Duration
		expectedTook time.Duration
	}{
		{
			name: "cancelled already - should not take a turn",
		},
		{
			name:         "cancelled while waiting - should stop waiting at once",
			after:        time.Second,
			expectedTook: time.Second,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pacer := NewPacer(Options{})
				if tc.after > 0 {
					pacer.Pause(time.Minute)
				}
				ctx, cancel := context.WithCancel(t.Context())
				time.AfterFunc(tc.after, cancel)
				if tc.after == 0 {
					cancel()
				}

				start := time.Now()
				assert.EqualError(t, pacer.Wait(ctx), context.Canceled.Error())
				assert.Equal(t, tc.expectedTook, time.Since(start))
			})
		})
	}
}

func TestTransport_RoundTrip_NotSent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tt := []struct {
		name string
		body io.Reader
	}{
		{name: "cancelled with a body - should close it and send nothing", body: strings.NewReader("hello")},
		{name: "cancelled without a body - should send nothing"},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://remote.test", tc.body)
			require.NoError(t, err)
			body := &closeRecorder{Reader: tc.body}
			if tc.body != nil {
				req.Body = body
			}
			remote := &RemoteStub{}

			_, err = NewTransport(remote, NewPacer(Options{}), nil).RoundTrip(req)
			assert.EqualError(t, err, "wait for a turn: context canceled")
			assert.Equal(t, tc.body != nil, body.Closed)
			assert.Empty(t, remote.CalledAt)
		})
	}
}

func TestTransport_RoundTrip_ConnectionFails(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://remote.test", nil)
	require.NoError(t, err)
	throttled := func(*http.Response) (time.Duration, bool) {
		t.Error("asked about an answer that never came")
		return 0, false
	}
	_, err = NewTransport(&RemoteStub{RoundTripError: assert.AnError}, NewPacer(Options{}), throttled).RoundTrip(req)
	assert.EqualError(t, err, assert.AnError.Error())
}

func TestTransport_RoundTrip_NothingThrottles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		remote := &RemoteStub{Statuses: []int{http.StatusTooManyRequests, http.StatusOK}, start: start}
		client := &http.Client{Transport: NewTransport(remote, NewPacer(Options{Interval: time.Second}), nil)}
		for range 2 {
			resp, err := client.Get("http://remote.test")
			require.NoError(t, err)
			resp.Body.Close()
		}
		assert.Equal(t, []time.Duration{0, time.Second}, remote.CalledAt)
	})
}

func TestNewTransport_Defaults(t *testing.T) {
	assert.Equal(t, http.DefaultTransport, NewTransport(nil, NewPacer(Options{}), nil).base)
}

type RemoteStub struct {
	Statuses []int
	CalledAt []time.Duration

	RoundTripError error

	start time.Time
}

func (p *RemoteStub) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.RoundTripError != nil {
		return nil, p.RoundTripError
	}
	status := p.Statuses[len(p.CalledAt)]
	p.CalledAt = append(p.CalledAt, time.Since(p.start))
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
}

type closeRecorder struct {
	io.Reader

	Closed bool
}

func (c *closeRecorder) Close() error {
	c.Closed = true
	return nil
}
