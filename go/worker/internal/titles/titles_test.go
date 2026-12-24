package titles

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
)

func TestRefresher_Refresh(t *testing.T) {
	untitled := []bookmarkapi.Bookmark{
		{ID: 1, URL: "https://a.test", Title: "a.test"},
		{ID: 2, URL: "https://b.test", Title: "b.test"},
	}

	tt := []struct {
		name                         string
		bookmarks                    *BookmarksStub
		fetcher                      Fetcher
		expectedOutput               int
		expectedSetTitleCalledWith   []SetTitleCall
		expectedDeferTitleCalledWith []DeferTitleCall
		expectedError                error
	}{
		{
			name:           "every page reachable - should save each title",
			bookmarks:      &BookmarksStub{ListUntitledOutput: untitled},
			fetcher:        FetcherStub{TitleOutput: "Page"},
			expectedOutput: 2,
			expectedSetTitleCalledWith: []SetTitleCall{
				{ID: 1, Title: "Page"},
				{ID: 2, Title: "Page"},
			},
		},
		{
			name:           "pages have no title - should keep each current title",
			bookmarks:      &BookmarksStub{ListUntitledOutput: untitled},
			fetcher:        FetcherStub{},
			expectedOutput: 2,
			expectedSetTitleCalledWith: []SetTitleCall{
				{ID: 1, Title: "a.test"},
				{ID: 2, Title: "b.test"},
			},
		},
		{
			name:      "pages still unreachable - should defer each without failing",
			bookmarks: &BookmarksStub{ListUntitledOutput: untitled},
			fetcher:   FetcherStub{TitleError: assert.AnError},
			expectedDeferTitleCalledWith: []DeferTitleCall{
				{ID: 1, NextTry: fixedNow.Add(time.Minute)},
				{ID: 2, NextTry: fixedNow.Add(time.Minute)},
			},
		},
		{
			name:      "api rejects the titles - should defer each without failing",
			bookmarks: &BookmarksStub{ListUntitledOutput: untitled, SetTitleError: bookmarkapi.ErrInvalid},
			fetcher:   FetcherStub{TitleOutput: "Page"},
			expectedSetTitleCalledWith: []SetTitleCall{
				{ID: 1, Title: "Page"},
				{ID: 2, Title: "Page"},
			},
			expectedDeferTitleCalledWith: []DeferTitleCall{
				{ID: 1, NextTry: fixedNow.Add(time.Minute)},
				{ID: 2, NextTry: fixedNow.Add(time.Minute)},
			},
		},
		{
			name:                         "deferring fails - should stop and return the error wrapped",
			bookmarks:                    &BookmarksStub{ListUntitledOutput: untitled, DeferTitleError: assert.AnError},
			fetcher:                      FetcherStub{TitleError: assert.AnError},
			expectedDeferTitleCalledWith: []DeferTitleCall{{ID: 1, NextTry: fixedNow.Add(time.Minute)}},
			expectedError:                fmt.Errorf("defer title 1: %w", assert.AnError),
		},
		{
			name: "title rejected and deferring fails - should stop and return the error wrapped",
			bookmarks: &BookmarksStub{
				ListUntitledOutput: untitled,
				SetTitleError:      bookmarkapi.ErrInvalid,
				DeferTitleError:    assert.AnError,
			},
			fetcher:                      FetcherStub{TitleOutput: "Page"},
			expectedSetTitleCalledWith:   []SetTitleCall{{ID: 1, Title: "Page"}},
			expectedDeferTitleCalledWith: []DeferTitleCall{{ID: 1, NextTry: fixedNow.Add(time.Minute)}},
			expectedError:                fmt.Errorf("defer title 1: %w", assert.AnError),
		},
		{
			name:           "one page of two unreachable - should defer it and save the other",
			bookmarks:      &BookmarksStub{ListUntitledOutput: untitled},
			fetcher:        FetcherByURL{"https://b.test": "Page"},
			expectedOutput: 1,
			expectedSetTitleCalledWith: []SetTitleCall{
				{ID: 2, Title: "Page"},
			},
			expectedDeferTitleCalledWith: []DeferTitleCall{{ID: 1, NextTry: fixedNow.Add(time.Minute)}},
		},
		{
			name:      "nothing untitled - should do nothing",
			bookmarks: &BookmarksStub{},
		},
		{
			name:          "listing fails - should return the error wrapped",
			bookmarks:     &BookmarksStub{ListUntitledError: assert.AnError},
			expectedError: fmt.Errorf("list untitled: %w", assert.AnError),
		},
		{
			name:      "saving fails - should stop and return the error wrapped",
			bookmarks: &BookmarksStub{ListUntitledOutput: untitled, SetTitleError: assert.AnError},
			fetcher:   FetcherStub{TitleOutput: "Page"},
			expectedSetTitleCalledWith: []SetTitleCall{
				{ID: 1, Title: "Page"},
			},
			expectedError: fmt.Errorf("set title 1: %w", assert.AnError),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := NewRefresher(tc.bookmarks, tc.fetcher, log, Options{Now: func() time.Time { return fixedNow }}).Refresh(context.Background(), 10)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedSetTitleCalledWith, tc.bookmarks.SetTitleCalledWith)
			assert.Equal(t, tc.expectedDeferTitleCalledWith, tc.bookmarks.DeferTitleCalledWith)
		})
	}
}

func TestRefresher_Refresh_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bookmarks := &BookmarksStub{ListUntitledOutput: []bookmarkapi.Bookmark{{ID: 1}, {ID: 2}}}
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))

	output, err := NewRefresher(bookmarks, CancellingFetcher{cancel: cancel}, log, Options{}).Refresh(ctx, 10)
	assert.EqualError(t, err, "fetch titles: context canceled")
	assert.Equal(t, 0, output)
	assert.Empty(t, bookmarks.SetTitleCalledWith)
	assert.Empty(t, bookmarks.DeferTitleCalledWith)
	assert.Empty(t, logged.String())
}

func TestRefresher_Refresh_NextTry(t *testing.T) {
	tt := []struct {
		name            string
		tries           int
		cause           error
		expectedNextTry time.Time
	}{
		{
			name:            "first failure - should wait the first retry",
			cause:           assert.AnError,
			expectedNextTry: fixedNow.Add(time.Minute),
		},
		{
			name:            "fourth failure - should have doubled the wait three times",
			tries:           3,
			cause:           assert.AnError,
			expectedNextTry: fixedNow.Add(8 * time.Minute),
		},
		{
			name:            "failing for ages - should wait no longer than the maximum",
			tries:           1000,
			cause:           assert.AnError,
			expectedNextTry: fixedNow.Add(time.Hour),
		},
		{
			name:            "page asks for longer than our delay - should wait as long as it asked",
			cause:           fmt.Errorf("fetch: %w", hintedError{wait: 10 * time.Minute}),
			expectedNextTry: fixedNow.Add(10 * time.Minute),
		},
		{
			name:            "page asks for less than our delay - should keep our delay",
			tries:           3,
			cause:           hintedError{wait: time.Second},
			expectedNextTry: fixedNow.Add(8 * time.Minute),
		},
		{
			name:            "page asks for more than the maximum - should wait the maximum",
			cause:           hintedError{wait: 1000 * time.Hour},
			expectedNextTry: fixedNow.Add(time.Hour),
		},
	}

	log := slog.New(slog.DiscardHandler)
	opts := Options{FirstRetry: time.Minute, MaxRetry: time.Hour, Now: func() time.Time { return fixedNow }}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			bookmarks := &BookmarksStub{ListUntitledOutput: []bookmarkapi.Bookmark{{ID: 1, TitleTries: tc.tries}}}
			_, err := NewRefresher(bookmarks, FetcherStub{TitleError: tc.cause}, log, opts).Refresh(context.Background(), 10)
			assert.NoError(t, err)
			assert.Equal(t, []DeferTitleCall{{ID: 1, NextTry: tc.expectedNextTry}}, bookmarks.DeferTitleCalledWith)
		})
	}
}

var fixedNow = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

type hintedError struct {
	wait time.Duration
}

func (e hintedError) Error() string             { return "busy" }
func (e hintedError) RetryAfter() time.Duration { return e.wait }

type DeferTitleCall struct {
	ID      int64
	NextTry time.Time
}

type SetTitleCall struct {
	ID    int64
	Title string
}

type BookmarksStub struct {
	Bookmarks

	ListUntitledOutput []bookmarkapi.Bookmark
	ListUntitledError  error

	SetTitleCalledWith []SetTitleCall
	SetTitleError      error

	DeferTitleCalledWith []DeferTitleCall
	DeferTitleError      error
}

func (s *BookmarksStub) ListUntitled(ctx context.Context, limit int) ([]bookmarkapi.Bookmark, error) {
	return s.ListUntitledOutput, s.ListUntitledError
}

func (s *BookmarksStub) SetTitle(ctx context.Context, id int64, title string) error {
	s.SetTitleCalledWith = append(s.SetTitleCalledWith, SetTitleCall{ID: id, Title: title})
	return s.SetTitleError
}

func (s *BookmarksStub) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	s.DeferTitleCalledWith = append(s.DeferTitleCalledWith, DeferTitleCall{ID: id, NextTry: nextTry})
	return s.DeferTitleError
}

type CancellingFetcher struct {
	Fetcher

	cancel context.CancelFunc
}

func (f CancellingFetcher) Title(ctx context.Context, pageURL string) (string, error) {
	f.cancel()
	return "", ctx.Err()
}

type FetcherByURL map[string]string

func (f FetcherByURL) Title(ctx context.Context, pageURL string) (string, error) {
	title, ok := f[pageURL]
	if !ok {
		return "", assert.AnError
	}
	return title, nil
}

type FetcherStub struct {
	Fetcher

	TitleOutput string
	TitleError  error
}

func (f FetcherStub) Title(ctx context.Context, pageURL string) (string, error) {
	return f.TitleOutput, f.TitleError
}
