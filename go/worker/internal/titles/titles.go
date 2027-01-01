package titles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
)

const (
	defaultFirstRetry = time.Minute
	defaultMaxRetry   = 24 * time.Hour
)

type Bookmarks interface {
	ListUntitled(ctx context.Context, limit int) ([]bookmarkapi.Bookmark, error)
	SetTitle(ctx context.Context, id int64, title string) error
	DeferTitle(ctx context.Context, id int64, nextTry time.Time) error
}

type Fetcher interface {
	Title(ctx context.Context, pageURL string) (string, error)
}

type retryHint interface {
	error
	RetryAfter() time.Duration
}

// Options sets how long a failed title waits: FirstRetry, doubled on every failure up to MaxRetry.
type Options struct {
	FirstRetry time.Duration
	MaxRetry   time.Duration
	Now        func() time.Time
}

type Refresher struct {
	bookmarks Bookmarks
	fetcher   Fetcher
	log       *slog.Logger
	opts      Options
}

func NewRefresher(bookmarks Bookmarks, fetcher Fetcher, log *slog.Logger, opts Options) *Refresher {
	if opts.FirstRetry <= 0 {
		opts.FirstRetry = defaultFirstRetry
	}
	if opts.MaxRetry <= 0 {
		opts.MaxRetry = defaultMaxRetry
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Refresher{bookmarks: bookmarks, fetcher: fetcher, log: log, opts: opts}
}

func (r *Refresher) Refresh(ctx context.Context, batch int) (int, error) {
	bms, err := r.bookmarks.ListUntitled(ctx, batch)
	if err != nil {
		return 0, fmt.Errorf("list untitled: %w", err)
	}

	refreshed := 0
	for _, b := range bms {
		title, err := r.fetcher.Title(ctx, b.URL)
		if ctx.Err() != nil {
			return refreshed, fmt.Errorf("fetch titles: %w", ctx.Err())
		}
		if err != nil {
			if err := r.deferTitle(ctx, b, err); err != nil {
				return refreshed, err
			}
			continue
		}

		err = r.bookmarks.SetTitle(ctx, b.ID, cmp.Or(title, b.Title))
		switch {
		case errors.Is(err, bookmarkapi.ErrInvalid):
			if err := r.deferTitle(ctx, b, err); err != nil {
				return refreshed, err
			}
		case err != nil:
			return refreshed, fmt.Errorf("set title %d: %w", b.ID, err)
		default:
			refreshed++
		}
	}
	return refreshed, nil
}

func (r *Refresher) deferTitle(ctx context.Context, b bookmarkapi.Bookmark, cause error) error {
	nextTry := r.opts.Now().UTC().Add(r.retryDelay(b.TitleTries, cause))
	r.log.WarnContext(ctx, "title deferred", "bookmarkId", b.ID, "url", b.URL, "nextTry", nextTry, "error", cause)
	if err := r.bookmarks.DeferTitle(ctx, b.ID, nextTry); err != nil {
		return fmt.Errorf("defer title %d: %w", b.ID, err)
	}
	return nil
}

func (r *Refresher) retryDelay(tries int, cause error) time.Duration {
	delay := r.opts.FirstRetry
	for i := 0; i < tries && delay < r.opts.MaxRetry; i++ {
		delay *= 2
	}
	if hint, ok := errors.AsType[retryHint](cause); ok {
		delay = max(delay, hint.RetryAfter())
	}
	return min(delay, r.opts.MaxRetry)
}
