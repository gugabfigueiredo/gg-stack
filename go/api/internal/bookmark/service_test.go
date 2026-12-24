package bookmark

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestService_Add(t *testing.T) {
	tt := []struct {
		name                     string
		rawURL                   string
		store                    Store
		fetcher                  TitleFetcher
		expectedOutput           Bookmark
		expectedInsertCalledWith Bookmark
		expectedError            error
	}{
		{
			name:    "reachable page - should store it under the fetched title",
			rawURL:  "https://go.dev/doc",
			store:   &StoreStub{InsertOutput: 7},
			fetcher: TitleFetcherStub{TitleOutput: "Documentation"},
			expectedOutput: Bookmark{
				ID: 7, URL: "https://go.dev/doc", Title: "Documentation", TitleFetchedAt: fixedNow, CreatedAt: fixedNow,
			},
			expectedInsertCalledWith: Bookmark{
				URL: "https://go.dev/doc", Title: "Documentation", TitleFetchedAt: fixedNow, CreatedAt: fixedNow,
			},
		},
		{
			name:    "page has no title - should store it under the host with the fetch time",
			rawURL:  "https://go.dev/doc",
			store:   &StoreStub{InsertOutput: 9},
			fetcher: TitleFetcherStub{},
			expectedOutput: Bookmark{
				ID: 9, URL: "https://go.dev/doc", Title: "go.dev", TitleFetchedAt: fixedNow, CreatedAt: fixedNow,
			},
			expectedInsertCalledWith: Bookmark{
				URL: "https://go.dev/doc", Title: "go.dev", TitleFetchedAt: fixedNow, CreatedAt: fixedNow,
			},
		},
		{
			name:    "title fetch fails - should store it under the host with no fetch time",
			rawURL:  "https://go.dev/doc",
			store:   &StoreStub{InsertOutput: 8},
			fetcher: TitleFetcherStub{TitleError: assert.AnError},
			expectedOutput: Bookmark{
				ID: 8, URL: "https://go.dev/doc", Title: "go.dev", CreatedAt: fixedNow,
			},
			expectedInsertCalledWith: Bookmark{
				URL: "https://go.dev/doc", Title: "go.dev", CreatedAt: fixedNow,
			},
		},
		{
			name:          "ftp scheme - should reject it as an invalid url",
			rawURL:        "ftp://go.dev/doc",
			store:         &StoreStub{},
			expectedError: fmt.Errorf("%w: scheme %q is not http or https", ErrInvalidURL, "ftp"),
		},
		{
			name:          "no host - should reject it as an invalid url",
			rawURL:        "https:///doc",
			store:         &StoreStub{},
			expectedError: fmt.Errorf("%w: %q has no host", ErrInvalidURL, "https:///doc"),
		},
		{
			name:          "port without a host - should reject it as an invalid url",
			rawURL:        "https://:443/doc",
			store:         &StoreStub{},
			expectedError: fmt.Errorf("%w: %q has no host", ErrInvalidURL, "https://:443/doc"),
		},
		{
			name:          "not a url - should reject it as an invalid url",
			rawURL:        "https://go.dev/%zz",
			store:         &StoreStub{},
			expectedError: fmt.Errorf(`%w: parse "https://go.dev/%%zz": invalid URL escape "%%zz"`, ErrInvalidURL),
		},
		{
			name:    "store reports a duplicate - should return it wrapped",
			rawURL:  "https://go.dev/doc",
			store:   &StoreStub{InsertError: ErrDuplicate},
			fetcher: TitleFetcherStub{TitleOutput: "Documentation"},
			expectedInsertCalledWith: Bookmark{
				URL: "https://go.dev/doc", Title: "Documentation", TitleFetchedAt: fixedNow, CreatedAt: fixedNow,
			},
			expectedError: fmt.Errorf("insert %s: %w", "https://go.dev/doc", ErrDuplicate),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b := NewService(tc.store, tc.fetcher, log, Options{Now: func() time.Time { return fixedNow }})
			output, err := b.Add(context.Background(), tc.rawURL)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedInsertCalledWith, tc.store.(*StoreStub).InsertCalledWith)
		})
	}
}

func TestService_Get(t *testing.T) {
	tt := []struct {
		name           string
		store          *StoreStub
		expectedOutput Bookmark
		expectedError  error
	}{
		{
			name:           "stored id - should return the bookmark",
			store:          &StoreStub{GetOutput: Bookmark{ID: 7}},
			expectedOutput: Bookmark{ID: 7},
		},
		{
			name:          "unknown id - should return the error wrapped",
			store:         &StoreStub{GetError: ErrNotFound},
			expectedError: fmt.Errorf("get bookmark 7: %w", ErrNotFound),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := NewService(tc.store, nil, slog.New(slog.DiscardHandler), Options{}).Get(context.Background(), 7)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, int64(7), tc.store.GetCalledWith)
		})
	}
}

func TestService_List(t *testing.T) {
	tt := []struct {
		name                   string
		before                 int64
		limit                  int
		store                  Store
		expectedOutput         []Bookmark
		expectedListCalledWith ListCall
		expectedError          error
	}{
		{
			name:                   "no limit - should ask the store for the default",
			store:                  &StoreStub{ListOutput: []Bookmark{{ID: 1}}},
			expectedOutput:         []Bookmark{{ID: 1}},
			expectedListCalledWith: ListCall{Limit: defaultLimit},
		},
		{
			name:                   "limit over the maximum - should cap it",
			limit:                  maxLimit + 1,
			store:                  &StoreStub{},
			expectedListCalledWith: ListCall{Limit: maxLimit},
		},
		{
			name:                   "store fails - should return the error wrapped",
			before:                 9,
			limit:                  5,
			store:                  &StoreStub{ListError: assert.AnError},
			expectedListCalledWith: ListCall{Before: 9, Limit: 5},
			expectedError:          fmt.Errorf("list bookmarks: %w", assert.AnError),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b := NewService(tc.store, nil, log, Options{})
			output, err := b.List(context.Background(), tc.before, tc.limit)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedListCalledWith, tc.store.(*StoreStub).ListCalledWith)
		})
	}
}

func TestService_ListUntitled(t *testing.T) {
	tt := []struct {
		name                           string
		limit                          int
		store                          *StoreStub
		expectedOutput                 []Bookmark
		expectedListUntitledCalledWith ListUntitledCall
		expectedError                  error
	}{
		{
			name:                           "limit over the maximum - should cap it",
			limit:                          maxLimit + 1,
			store:                          &StoreStub{ListUntitledOutput: []Bookmark{{ID: 1}}},
			expectedOutput:                 []Bookmark{{ID: 1}},
			expectedListUntitledCalledWith: ListUntitledCall{DueBy: fixedNow, Limit: maxLimit},
		},
		{
			name:                           "store fails - should return the error wrapped",
			limit:                          5,
			store:                          &StoreStub{ListUntitledError: assert.AnError},
			expectedListUntitledCalledWith: ListUntitledCall{DueBy: fixedNow, Limit: 5},
			expectedError:                  fmt.Errorf("list untitled bookmarks: %w", assert.AnError),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b := NewService(tc.store, nil, log, Options{Now: func() time.Time { return fixedNow }})
			output, err := b.ListUntitled(context.Background(), tc.limit)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedListUntitledCalledWith, tc.store.ListUntitledCalledWith)
		})
	}
}

func TestService_SetTitle(t *testing.T) {
	tt := []struct {
		name                       string
		title                      string
		store                      *StoreStub
		expectedSetTitleCalledWith SetTitleCall
		expectedError              error
	}{
		{
			name:                       "title with stray spaces - should save it trimmed with the fetch time",
			title:                      " Go \n",
			store:                      &StoreStub{},
			expectedSetTitleCalledWith: SetTitleCall{ID: 7, Title: "Go", FetchedAt: fixedNow},
		},
		{
			name:          "blank title - should reject it without saving",
			title:         " ",
			store:         &StoreStub{},
			expectedError: ErrEmptyTitle,
		},
		{
			name:                       "unknown id - should return the error wrapped",
			title:                      "Go",
			store:                      &StoreStub{SetTitleError: ErrNotFound},
			expectedSetTitleCalledWith: SetTitleCall{ID: 7, Title: "Go", FetchedAt: fixedNow},
			expectedError:              fmt.Errorf("set title of bookmark 7: %w", ErrNotFound),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			b := NewService(tc.store, nil, log, Options{Now: func() time.Time { return fixedNow }})
			err := b.SetTitle(context.Background(), 7, tc.title)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedSetTitleCalledWith, tc.store.SetTitleCalledWith)
		})
	}
}

func TestService_DeferTitle(t *testing.T) {
	tt := []struct {
		name                         string
		nextTry                      time.Time
		store                        *StoreStub
		expectedDeferTitleCalledWith DeferTitleCall
		expectedError                error
	}{
		{
			name:                         "stored id - should save when to try next",
			nextTry:                      fixedNow,
			store:                        &StoreStub{},
			expectedDeferTitleCalledWith: DeferTitleCall{ID: 7, NextTry: fixedNow},
		},
		{
			name:          "no next try - should reject it without saving",
			store:         &StoreStub{},
			expectedError: ErrNoNextTry,
		},
		{
			name:                         "unknown id - should return the error wrapped",
			nextTry:                      fixedNow,
			store:                        &StoreStub{DeferTitleError: ErrNotFound},
			expectedDeferTitleCalledWith: DeferTitleCall{ID: 7, NextTry: fixedNow},
			expectedError:                fmt.Errorf("defer title of bookmark 7: %w", ErrNotFound),
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			err := NewService(tc.store, nil, log, Options{}).DeferTitle(context.Background(), 7, tc.nextTry)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedDeferTitleCalledWith, tc.store.DeferTitleCalledWith)
		})
	}
}

var fixedNow = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

type ListCall struct {
	Before int64
	Limit  int
}

type ListUntitledCall struct {
	DueBy time.Time
	Limit int
}

type SetTitleCall struct {
	ID        int64
	Title     string
	FetchedAt time.Time
}

type DeferTitleCall struct {
	ID      int64
	NextTry time.Time
}

type StoreStub struct {
	Store

	InsertCalledWith Bookmark
	InsertOutput     int64
	InsertError      error

	GetCalledWith int64
	GetOutput     Bookmark
	GetError      error

	ListCalledWith ListCall
	ListOutput     []Bookmark
	ListError      error

	ListUntitledCalledWith ListUntitledCall
	ListUntitledOutput     []Bookmark
	ListUntitledError      error

	SetTitleCalledWith SetTitleCall
	SetTitleError      error

	DeferTitleCalledWith DeferTitleCall
	DeferTitleError      error
}

func (s *StoreStub) Insert(ctx context.Context, b Bookmark) (int64, error) {
	s.InsertCalledWith = b
	return s.InsertOutput, s.InsertError
}

func (s *StoreStub) Get(ctx context.Context, id int64) (Bookmark, error) {
	s.GetCalledWith = id
	return s.GetOutput, s.GetError
}

func (s *StoreStub) List(ctx context.Context, before int64, limit int) ([]Bookmark, error) {
	s.ListCalledWith = ListCall{Before: before, Limit: limit}
	return s.ListOutput, s.ListError
}

func (s *StoreStub) ListUntitled(ctx context.Context, dueBy time.Time, limit int) ([]Bookmark, error) {
	s.ListUntitledCalledWith = ListUntitledCall{DueBy: dueBy, Limit: limit}
	return s.ListUntitledOutput, s.ListUntitledError
}

func (s *StoreStub) SetTitle(ctx context.Context, id int64, title string, fetchedAt time.Time) error {
	s.SetTitleCalledWith = SetTitleCall{ID: id, Title: title, FetchedAt: fetchedAt}
	return s.SetTitleError
}

func (s *StoreStub) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	s.DeferTitleCalledWith = DeferTitleCall{ID: id, NextTry: nextTry}
	return s.DeferTitleError
}

type TitleFetcherStub struct {
	TitleFetcher

	TitleOutput string
	TitleError  error
}

func (f TitleFetcherStub) Title(ctx context.Context, pageURL string) (string, error) {
	return f.TitleOutput, f.TitleError
}
