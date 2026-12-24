package sessionresolver

import (
	"context"
	"sync"
	"time"
)

const defaultResolveTimeout = 30 * time.Second

// Shared runs one Resolve at a time and gives its result to everyone waiting.
type Shared struct {
	resolver Resolver
	timeout  time.Duration

	mu     sync.Mutex
	flight *flight
}

type flight struct {
	rejected string
	done     chan struct{}
	session  Session
	err      error
}

// Share wraps a resolver whose work must not run twice at once; a timeout of zero means 30 seconds.
func Share(resolver Resolver, timeout time.Duration) *Shared {
	if timeout <= 0 {
		timeout = defaultResolveTimeout
	}
	return &Shared{resolver: resolver, timeout: timeout}
}

func (s *Shared) Resolve(ctx context.Context, rejected string) (Session, error) {
	for {
		f := s.join(ctx, rejected)
		select {
		case <-ctx.Done():
			return Session{}, ctx.Err()
		case <-f.done:
		}
		if f.answers(rejected) {
			return f.session, f.err
		}
	}
}

func (s *Shared) join(ctx context.Context, rejected string) *flight {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flight == nil {
		s.flight = &flight{rejected: rejected, done: make(chan struct{})}
		go s.run(ctx, s.flight)
	}
	return s.flight
}

func (s *Shared) run(ctx context.Context, f *flight) {
	// WHY: a refresh can retire the old token the moment the API gets it, so a caller giving up can't be allowed to lose the answer.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
	defer cancel()
	f.session, f.err = s.resolver.Resolve(ctx, f.rejected)

	s.mu.Lock()
	s.flight = nil
	s.mu.Unlock()
	close(f.done)
}

func (f *flight) answers(rejected string) bool {
	return f.rejected == rejected || (f.err == nil && f.session.Token != rejected)
}
