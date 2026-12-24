package sharedpacer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	defaultInterval = time.Second
	defaultMaxPause = 5 * time.Minute
)

// ErrTooLate means the caller's deadline comes before its turn.
var ErrTooLate = errors.New("deadline comes before the next turn")

// Options tunes a Pacer: one turn per Interval, and no pause longer than MaxPause.
type Options struct {
	Interval time.Duration
	MaxPause time.Duration
}

// Pacer spaces out the calls of everyone who shares one limit. Create one per limit, not one per caller.
type Pacer struct {
	opts Options

	mu   sync.Mutex
	next time.Time
}

func NewPacer(opts Options) *Pacer {
	if opts.Interval <= 0 {
		opts.Interval = defaultInterval
	}
	if opts.MaxPause <= 0 {
		opts.MaxPause = defaultMaxPause
	}
	return &Pacer{opts: opts}
}

// Wait returns when it is the caller's turn.
func (p *Pacer) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, taken := p.take()
		if taken {
			return nil
		}
		if deadline, ok := ctx.Deadline(); ok && next.After(deadline) {
			return fmt.Errorf("%w in %s", ErrTooLate, time.Until(next).Round(time.Millisecond))
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(next)):
		}
	}
}

// Pause gives nobody a turn for d. A shorter pause never cuts a longer one.
func (p *Pacer) Pause(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if until := time.Now().Add(min(d, p.opts.MaxPause)); until.After(p.next) {
		p.next = until
	}
}

func (p *Pacer) take() (next time.Time, taken bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if now.Before(p.next) {
		return p.next, false
	}
	p.next = now.Add(p.opts.Interval)
	return p.next, true
}

// Throttled reads a response that says to slow down, and for how long.
type Throttled func(*http.Response) (wait time.Duration, throttled bool)

// Transport paces every request, and pauses everyone when one response is throttled.
type Transport struct {
	base      http.RoundTripper
	pacer     *Pacer
	throttled Throttled
}

// NewTransport paces requests to base. Without throttled nothing pauses, and only the pace holds.
func NewTransport(base http.RoundTripper, pacer *Pacer, throttled Throttled) *Transport {
	if base == nil {
		base = http.DefaultTransport
	}
	if throttled == nil {
		throttled = func(*http.Response) (time.Duration, bool) { return 0, false }
	}
	return &Transport{base: base, pacer: pacer, throttled: throttled}
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.pacer.Wait(req.Context()); err != nil {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, fmt.Errorf("wait for a turn: %w", err)
	}

	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if wait, ok := t.throttled(resp); ok {
		t.pacer.Pause(wait)
	}
	return resp, nil
}
