package bookmark

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

type Store interface {
	Insert(ctx context.Context, b Bookmark) (int64, error)
	Get(ctx context.Context, id int64) (Bookmark, error)
	List(ctx context.Context, before int64, limit int) ([]Bookmark, error)
	ListUntitled(ctx context.Context, dueBy time.Time, limit int) ([]Bookmark, error)
	SetTitle(ctx context.Context, id int64, title string, fetchedAt time.Time) error
	DeferTitle(ctx context.Context, id int64, nextTry time.Time) error
}

type TitleFetcher interface {
	Title(ctx context.Context, pageURL string) (string, error)
}

type Options struct {
	DefaultLimit int
	MaxLimit     int
	Now          func() time.Time
}

type Service struct {
	store   Store
	fetcher TitleFetcher
	log     *slog.Logger
	opts    Options
}

func NewService(
	store Store,
	fetcher TitleFetcher,
	log *slog.Logger,
	opts Options,
) *Service {
	if opts.DefaultLimit <= 0 {
		opts.DefaultLimit = defaultLimit
	}
	if opts.MaxLimit <= 0 {
		opts.MaxLimit = maxLimit
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{store: store, fetcher: fetcher, log: log, opts: opts}
}

func (s *Service) Add(ctx context.Context, rawURL string) (Bookmark, error) {
	u, err := parseURL(rawURL)
	if err != nil {
		return Bookmark{}, err
	}

	now := s.opts.Now().UTC()
	bm := Bookmark{URL: u.String(), Title: u.Host, CreatedAt: now}
	if title, err := s.fetcher.Title(ctx, bm.URL); err != nil {
		// WHY: a page without a reachable title is still worth bookmarking; the host stands in until its title is set.
		s.log.WarnContext(ctx, "title fetch deferred", "url", bm.URL, "error", err)
	} else {
		bm.Title, bm.TitleFetchedAt = cmp.Or(title, bm.Title), now
	}

	id, err := s.store.Insert(ctx, bm)
	if err != nil {
		return Bookmark{}, fmt.Errorf("insert %s: %w", bm.URL, err)
	}
	bm.ID = id
	return bm, nil
}

func (s *Service) Get(ctx context.Context, id int64) (Bookmark, error) {
	bm, err := s.store.Get(ctx, id)
	if err != nil {
		return Bookmark{}, fmt.Errorf("get bookmark %d: %w", id, err)
	}
	return bm, nil
}

// List returns the newest bookmarks older than the id before, or the newest of all when before is zero.
func (s *Service) List(ctx context.Context, before int64, limit int) ([]Bookmark, error) {
	bms, err := s.store.List(ctx, before, s.clamp(limit))
	if err != nil {
		return nil, fmt.Errorf("list bookmarks: %w", err)
	}
	return bms, nil
}

func (s *Service) ListUntitled(ctx context.Context, limit int) ([]Bookmark, error) {
	bms, err := s.store.ListUntitled(ctx, s.opts.Now().UTC(), s.clamp(limit))
	if err != nil {
		return nil, fmt.Errorf("list untitled bookmarks: %w", err)
	}
	return bms, nil
}

func (s *Service) SetTitle(ctx context.Context, id int64, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return ErrEmptyTitle
	}
	if err := s.store.SetTitle(ctx, id, title, s.opts.Now().UTC()); err != nil {
		return fmt.Errorf("set title of bookmark %d: %w", id, err)
	}
	return nil
}

func (s *Service) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	if nextTry.IsZero() {
		return ErrNoNextTry
	}
	if err := s.store.DeferTitle(ctx, id, nextTry.UTC()); err != nil {
		return fmt.Errorf("defer title of bookmark %d: %w", id, err)
	}
	return nil
}

func (s *Service) clamp(limit int) int {
	switch {
	case limit <= 0:
		return s.opts.DefaultLimit
	case limit > s.opts.MaxLimit:
		return s.opts.MaxLimit
	}
	return limit
}

func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}
	switch u.Scheme {
	case "http", "https":
	default:
		return nil, fmt.Errorf("%w: scheme %q is not http or https", ErrInvalidURL, u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("%w: %q has no host", ErrInvalidURL, raw)
	}
	return u, nil
}
