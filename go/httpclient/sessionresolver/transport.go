package sessionresolver

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	defaultExpiryWindow = time.Minute
	maxDrain            = 64 << 10
)

// Session is one access token; a zero ExpiresAt means it is good until the API refuses it.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

// Resolver finds a session that works. Rejected is the last token the API refused,
// empty when none was; a resolver never hands that one back while it can get another.
type Resolver interface {
	Resolve(ctx context.Context, rejected string) (Session, error)
}

// Options tunes a Transport; Refused defaults to a 401 and ExpiryWindow to a minute.
type Options struct {
	Refused      func(*http.Response) bool
	ExpiryWindow time.Duration
	Now          func() time.Time
}

// Transport sends every request on a session from its resolver. When the API refuses
// the session, it gets another and replays the request once.
type Transport struct {
	base     http.RoundTripper
	resolver Resolver
	opts     Options

	mu       sync.Mutex
	session  Session
	rejected string
}

func NewTransport(base http.RoundTripper, resolver Resolver, opts Options) *Transport {
	if base == nil {
		base = http.DefaultTransport
	}
	if opts.Refused == nil {
		opts.Refused = unauthorized
	}
	if opts.ExpiryWindow <= 0 {
		opts.ExpiryWindow = defaultExpiryWindow
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Transport{base: base, resolver: resolver, opts: opts}
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	session, err := t.current(req.Context())
	if err != nil {
		closeBody(req)
		return nil, fmt.Errorf("resolve session: %w", err)
	}

	resp, err := t.base.RoundTrip(authorized(req, session))
	if err != nil || !t.opts.Refused(resp) {
		return resp, err
	}
	t.reject(session.Token)

	replay, ok := rewound(req)
	if !ok {
		return resp, nil
	}
	discard(resp)

	replacement, err := t.current(req.Context())
	if err != nil {
		closeBody(replay)
		return nil, fmt.Errorf("replace refused session: %w", err)
	}
	return t.base.RoundTrip(authorized(replay, replacement))
}

func (t *Transport) current(ctx context.Context) (Session, error) {
	session, rejected := t.held()
	if t.usable(session) {
		return session, nil
	}

	session, err := t.resolver.Resolve(ctx, rejected)
	if err != nil {
		return Session{}, err
	}
	t.hold(session)
	return session, nil
}

func (t *Transport) held() (session Session, rejected string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.session, t.rejected
}

func (t *Transport) hold(session Session) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if session.Token != t.rejected {
		t.session = session
	}
}

func (t *Transport) reject(refused string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// WHY: with requests in flight together, a refusal can arrive after its token was already replaced.
	if t.session.Token == refused {
		t.session, t.rejected = Session{}, refused
	}
}

func (t *Transport) usable(s Session) bool {
	if s.Token == "" {
		return false
	}
	return s.ExpiresAt.IsZero() || t.opts.Now().Before(s.ExpiresAt.Add(-t.opts.ExpiryWindow))
}

func unauthorized(resp *http.Response) bool {
	return resp.StatusCode == http.StatusUnauthorized
}

func authorized(req *http.Request, s Session) *http.Request {
	out := req.Clone(req.Context())
	out.Header.Set("Authorization", "Bearer "+s.Token)
	return out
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
