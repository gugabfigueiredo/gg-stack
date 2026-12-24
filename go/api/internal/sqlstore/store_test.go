package sqlstore

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
)

func TestStore_Insert(t *testing.T) {
	tt := []struct {
		name           string
		existing       []bookmark.Bookmark
		input          bookmark.Bookmark
		expectedOutput int64
		expectedError  error
	}{
		{
			name:           "new url - should return its id",
			input:          bookmark.Bookmark{URL: "https://go.dev", Title: "Go", CreatedAt: day(1)},
			expectedOutput: 1,
		},
		{
			name:          "url already stored - should return ErrDuplicate",
			existing:      []bookmark.Bookmark{{URL: "https://go.dev", Title: "Go", CreatedAt: day(1)}},
			input:         bookmark.Bookmark{URL: "https://go.dev", Title: "Go again", CreatedAt: day(2)},
			expectedError: bookmark.ErrDuplicate,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, tc.existing)
			output, err := s.Insert(context.Background(), tc.input)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStore_Get(t *testing.T) {
	tt := []struct {
		name           string
		existing       []bookmark.Bookmark
		id             int64
		expectedOutput bookmark.Bookmark
		expectedError  error
	}{
		{
			name:           "stored id - should return the bookmark",
			existing:       []bookmark.Bookmark{{URL: "https://go.dev", Title: "Go", CreatedAt: day(1)}},
			id:             1,
			expectedOutput: bookmark.Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", CreatedAt: day(1)},
		},
		{
			name:          "unknown id - should return ErrNotFound",
			id:            42,
			expectedError: bookmark.ErrNotFound,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, tc.existing)
			output, err := s.Get(context.Background(), tc.id)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStore_List(t *testing.T) {
	existing := []bookmark.Bookmark{
		{URL: "https://a.test", Title: "A", CreatedAt: day(1)},
		{URL: "https://b.test", Title: "B", CreatedAt: day(2)},
		{URL: "https://c.test", Title: "C", CreatedAt: day(3)},
	}

	tt := []struct {
		name           string
		existing       []bookmark.Bookmark
		before         int64
		limit          int
		expectedOutput []bookmark.Bookmark
	}{
		{
			name:     "more stored than the limit - should return the newest first, up to the limit",
			existing: existing,
			limit:    2,
			expectedOutput: []bookmark.Bookmark{
				{ID: 3, URL: "https://c.test", Title: "C", CreatedAt: day(3)},
				{ID: 2, URL: "https://b.test", Title: "B", CreatedAt: day(2)},
			},
		},
		{
			name:     "before an id - should return only the older ones",
			existing: existing,
			before:   2,
			limit:    2,
			expectedOutput: []bookmark.Bookmark{
				{ID: 1, URL: "https://a.test", Title: "A", CreatedAt: day(1)},
			},
		},
		{
			name:  "nothing stored - should return nothing",
			limit: 10,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, tc.existing)
			output, err := s.List(context.Background(), tc.before, tc.limit)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStore_MigrateDown(t *testing.T) {
	tt := []struct {
		name           string
		reverts        int
		expectedOutput string
		expectedError  error
	}{
		{
			name:           "every migration applied - should revert the latest and name it",
			reverts:        1,
			expectedOutput: "0005_drop_created_at_idx",
		},
		{
			name:          "every migration already reverted - should return errNothingToRevert",
			reverts:       6,
			expectedError: errNothingToRevert,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, nil)
			var (
				output string
				err    error
			)
			for range tc.reverts {
				output, err = s.MigrateDown(context.Background())
			}
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStore_ListUntitled(t *testing.T) {
	tt := []struct {
		name           string
		existing       []bookmark.Bookmark
		nextTries      map[int64]time.Time
		limit          int
		expectedOutput []bookmark.Bookmark
	}{
		{
			name: "mixed titles - should return only the unfetched ones, oldest id first, up to the limit",
			existing: []bookmark.Bookmark{
				{URL: "https://a.test", Title: "a.test", CreatedAt: day(1)},
				{URL: "https://b.test", Title: "B", TitleFetchedAt: day(2), CreatedAt: day(2)},
				{URL: "https://c.test", Title: "c.test", CreatedAt: day(3)},
				{URL: "https://d.test", Title: "d.test", CreatedAt: day(4)},
			},
			limit: 2,
			expectedOutput: []bookmark.Bookmark{
				{ID: 1, URL: "https://a.test", Title: "a.test", CreatedAt: day(1)},
				{ID: 3, URL: "https://c.test", Title: "c.test", CreatedAt: day(3)},
			},
		},
		{
			name: "some deferred - should return the untried first, then the longest due, and leave out the rest",
			existing: []bookmark.Bookmark{
				{URL: "https://a.test", Title: "a.test", CreatedAt: day(1)},
				{URL: "https://b.test", Title: "b.test", CreatedAt: day(1)},
				{URL: "https://c.test", Title: "c.test", CreatedAt: day(1)},
				{URL: "https://d.test", Title: "d.test", CreatedAt: day(1)},
			},
			nextTries: map[int64]time.Time{1: day(10), 2: day(2), 3: day(11)},
			limit:     10,
			expectedOutput: []bookmark.Bookmark{
				{ID: 4, URL: "https://d.test", Title: "d.test", CreatedAt: day(1)},
				{ID: 2, URL: "https://b.test", Title: "b.test", TitleTries: 1, CreatedAt: day(1)},
				{ID: 1, URL: "https://a.test", Title: "a.test", TitleTries: 1, CreatedAt: day(1)},
			},
		},
		{
			name:     "every title fetched - should return nothing",
			existing: []bookmark.Bookmark{{URL: "https://b.test", Title: "B", TitleFetchedAt: day(2), CreatedAt: day(2)}},
			limit:    10,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, tc.existing)
			for id, at := range tc.nextTries {
				require.NoError(t, s.DeferTitle(context.Background(), id, at))
			}
			output, err := s.ListUntitled(context.Background(), day(10), tc.limit)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestStore_DeferTitle(t *testing.T) {
	err := openWith(t, nil).DeferTitle(context.Background(), 42, day(1))
	assert.Equal(t, bookmark.ErrNotFound, err)
}

func TestStore_SetTitle(t *testing.T) {
	tt := []struct {
		name           string
		existing       []bookmark.Bookmark
		id             int64
		expectedStored bookmark.Bookmark
		expectedError  error
	}{
		{
			name:           "stored id - should save the title and its fetch time",
			existing:       []bookmark.Bookmark{{URL: "https://go.dev", Title: "go.dev", CreatedAt: day(1)}},
			id:             1,
			expectedStored: bookmark.Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", TitleFetchedAt: day(5), CreatedAt: day(1)},
		},
		{
			name:          "unknown id - should return ErrNotFound",
			id:            42,
			expectedError: bookmark.ErrNotFound,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := openWith(t, tc.existing)
			err := s.SetTitle(context.Background(), tc.id, "Go", day(5))
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			stored, _ := s.Get(context.Background(), tc.id)
			assert.Equal(t, tc.expectedStored, stored)
		})
	}
}

func TestStore_RequireCurrent(t *testing.T) {
	tt := []struct {
		name          string
		migrate       bool
		expectedError error
	}{
		{
			name:    "every migration applied - should pass",
			migrate: true,
		},
		{
			name:          "fresh database - should list the pending migrations",
			expectedError: fmt.Errorf("%w: 0001_create_bookmarks, 0002_add_title_fetched_at, 0003_add_title_tried_at, 0004_add_title_next_try, 0005_drop_created_at_idx", errSchemaBehind),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(context.Background(), filepath.Join(t.TempDir(), "bookmarks.db"))
			require.NoError(t, err)
			t.Cleanup(func() { s.Close() })
			if tc.migrate {
				_, err := s.MigrateUp(context.Background())
				require.NoError(t, err)
			}

			err = s.RequireCurrent(context.Background())
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func openWith(t *testing.T, existing []bookmark.Bookmark) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "bookmarks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	_, err = s.MigrateUp(context.Background())
	require.NoError(t, err)
	for _, b := range existing {
		_, err := s.Insert(context.Background(), b)
		require.NoError(t, err)
	}
	return s
}

func day(n int) time.Time {
	return time.Date(2026, 12, n, 9, 0, 0, 0, time.UTC)
}
