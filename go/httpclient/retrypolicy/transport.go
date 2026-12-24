package retrypolicy

import (
	"context"
	"io"
	"net/http"
	"time"
)

const maxDrain = 64 << 10

// Attempt is a try that just ended, the first one being number 1.
// Response is nil when Err is set; its body belongs to the caller, so a policy leaves it unread.
type Attempt struct {
	Number   int
	Request  *http.Request
	Response *http.Response
	Err      error
}

// Policy decides whether a request is sent again, and how long to wait before it is.
type Policy func(Attempt) (wait time.Duration, again bool)

// Transport sends a request again for as long as its policy says so.
// It knows how to repeat a request safely; whether that is worth it is the policy's call.
type Transport struct {
	base   http.RoundTripper
	policy Policy
}

// NewTransport wraps base. Without a policy every request is sent once.
func NewTransport(base http.RoundTripper, policy Policy) *Transport {
	if base == nil {
		base = http.DefaultTransport
	}
	if policy == nil {
		policy = once
	}
	return &Transport{base: base, policy: policy}
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, try := req.Context(), req
	for number := 1; ; number++ {
		resp, err := t.base.RoundTrip(try)
		if ctx.Err() != nil {
			return resp, err
		}
		wait, again := t.policy(Attempt{Number: number, Request: req, Response: resp, Err: err})
		if !again || !fits(ctx, wait) {
			return resp, err
		}
		replay, ok := rewound(req)
		if !ok {
			return resp, err
		}
		if resp != nil {
			discard(resp)
		}
		if err := sleep(ctx, wait); err != nil {
			closeBody(replay)
			return nil, err
		}
		try = replay
	}
}

func once(Attempt) (time.Duration, bool) { return 0, false }

func fits(ctx context.Context, wait time.Duration) bool {
	deadline, ok := ctx.Deadline()
	return !ok || time.Now().Add(wait).Before(deadline)
}

func sleep(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

func rewound(req *http.Request) (*http.Request, bool) {
	replay := req.Clone(req.Context())
	if req.Body == nil || req.Body == http.NoBody {
		return replay, true
	}
	if req.GetBody == nil {
		return nil, false
	}
	body, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	replay.Body = body
	return replay, true
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		req.Body.Close()
	}
}

func discard(resp *http.Response) {
	_, _ = io.CopyN(io.Discard, resp.Body, maxDrain)
	resp.Body.Close()
}
