package lastknown

import (
	"context"
	"sync"
	"time"
)

const (
	defaultFreshFor       = 5 * time.Minute
	defaultRefreshTimeout = 10 * time.Second
)

// Fetch gets the current value from its source. It must give up when ctx ends.
type Fetch[V any] func(ctx context.Context) (V, error)

// Entry is a value and when it was fetched.
// RefreshError is set when the value is past its time and says why there is no newer one.
type Entry[V any] struct {
	Value        V
	FetchedAt    time.Time
	RefreshError error
}

// Options says how long a value is fresh, and how old it may get while its source fails.
// Without a MaxAge an old value is served for as long as the source stays down.
// Pause is how long after a failed refresh the old value is served without asking again; 0 asks each time.
type Options struct {
	FreshFor       time.Duration
	MaxAge         time.Duration
	RefreshTimeout time.Duration
	Pause          time.Duration
	Now            func() time.Time
}

// Value keeps the last value its source gave, for any number of callers at once.
type Value[V any] struct {
	fetch Fetch[V]
	opts  Options

	mu      sync.Mutex
	known   *Entry[V]
	running *refresh[V]
	failure error
	failed  time.Time
}

type refresh[V any] struct {
	done  chan struct{}
	entry Entry[V]
	err   error
}

func New[V any](fetch Fetch[V], opts Options) *Value[V] {
	if opts.FreshFor <= 0 {
		opts.FreshFor = defaultFreshFor
	}
	if opts.RefreshTimeout <= 0 {
		opts.RefreshTimeout = defaultRefreshTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Value[V]{fetch: fetch, opts: opts}
}

// Get returns a fresh value, or the last known one when a newer one can't be had.
// It fails only when there is none young enough to serve.
func (v *Value[V]) Get(ctx context.Context) (Entry[V], error) {
	v.mu.Lock()
	if v.known != nil && v.age() < v.opts.FreshFor {
		defer v.mu.Unlock()
		return *v.known, nil
	}
	if v.known != nil && v.failure != nil && !v.tooOld() && v.opts.Now().Sub(v.failed) < v.opts.Pause {
		defer v.mu.Unlock()
		return v.old(), nil
	}
	r := v.join(ctx)
	v.mu.Unlock()

	select {
	case <-ctx.Done():
		return Entry[V]{}, ctx.Err()
	case <-r.done:
		return r.entry, r.err
	}
}

func (v *Value[V]) join(ctx context.Context) *refresh[V] {
	if v.running == nil {
		v.running = &refresh[V]{done: make(chan struct{})}
		go v.run(ctx, v.running)
	}
	return v.running
}

func (v *Value[V]) run(ctx context.Context, r *refresh[V]) {
	// WHY: others wait for this refresh too, so the caller that started it can't be allowed to take it along when it leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), v.opts.RefreshTimeout)
	defer cancel()
	value, err := v.fetch(ctx)

	v.mu.Lock()
	defer v.mu.Unlock()
	r.entry, r.err = v.settle(value, err)
	v.running = nil
	close(r.done)
}

func (v *Value[V]) settle(value V, err error) (Entry[V], error) {
	if err == nil {
		v.known, v.failure = &Entry[V]{Value: value, FetchedAt: v.opts.Now()}, nil
		return *v.known, nil
	}
	v.failure, v.failed = err, v.opts.Now()
	if v.known == nil || v.tooOld() {
		return Entry[V]{}, err
	}
	return v.old(), nil
}

func (v *Value[V]) old() Entry[V] {
	old := *v.known
	old.RefreshError = v.failure
	return old
}

func (v *Value[V]) tooOld() bool {
	return v.opts.MaxAge > 0 && v.age() > v.opts.MaxAge
}

func (v *Value[V]) age() time.Duration {
	return v.opts.Now().Sub(v.known.FetchedAt)
}
