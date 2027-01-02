package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	bookmarkA = Bookmark{ID: 1, URL: "https://a.test", Title: "A"}
	bookmarkB = Bookmark{ID: 2, URL: "https://b.test", Title: "B"}
)

func TestHandler(t *testing.T) {
	tt := []struct {
		name               string
		command            func(h *Handler, ctx context.Context, args []string) error
		args               []string
		bookmarks          BookmarksStub
		expectedOutput     string
		expectedCalledWith string
		expectedError      string
	}{
		{
			name:               "add a url - should print the new bookmark",
			command:            (*Handler).Add,
			args:               []string{"https://a.test"},
			bookmarks:          BookmarksStub{Output: []Bookmark{bookmarkA}},
			expectedOutput:     "1\tA\thttps://a.test\n",
			expectedCalledWith: "add https://a.test",
		},
		{
			name:               "add a url already saved - should return the reason",
			command:            (*Handler).Add,
			args:               []string{"https://a.test"},
			bookmarks:          BookmarksStub{Error: errors.New("already exists")},
			expectedCalledWith: "add https://a.test",
			expectedError:      "add https://a.test: already exists",
		},
		{
			name:          "add without a url - should return a usage error",
			command:       (*Handler).Add,
			expectedError: "usage: add takes one url, got 0",
		},
		{
			name:               "get an id - should print that bookmark",
			command:            (*Handler).Get,
			args:               []string{"1"},
			bookmarks:          BookmarksStub{Output: []Bookmark{bookmarkA}},
			expectedOutput:     "1\tA\thttps://a.test\n",
			expectedCalledWith: "get 1",
		},
		{
			name:               "get an unknown id - should return the reason",
			command:            (*Handler).Get,
			args:               []string{"9"},
			bookmarks:          BookmarksStub{Error: errors.New("not found")},
			expectedCalledWith: "get 9",
			expectedError:      "get 9: not found",
		},
		{
			name:          "get a non-numeric id - should return a usage error",
			command:       (*Handler).Get,
			args:          []string{"abc"},
			expectedError: "usage: id \"abc\" is not a number",
		},
		{
			name:          "get two ids - should return a usage error",
			command:       (*Handler).Get,
			args:          []string{"1", "2"},
			expectedError: "usage: get takes one id, got 2",
		},
		{
			name:               "list with a limit - should print one bookmark per line",
			command:            (*Handler).List,
			args:               []string{"-limit", "2"},
			bookmarks:          BookmarksStub{Output: []Bookmark{bookmarkB, bookmarkA}},
			expectedOutput:     "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
			expectedCalledWith: "list 2",
		},
		{
			name:               "list without a limit - should leave the limit open",
			command:            (*Handler).List,
			expectedCalledWith: "list 0",
		},
		{
			name:               "list fails - should return the error",
			command:            (*Handler).List,
			bookmarks:          BookmarksStub{Error: errors.New("upstream down")},
			expectedCalledWith: "list 0",
			expectedError:      "list: upstream down",
		},
		{
			name:          "list with an unknown flag - should return a usage error",
			command:       (*Handler).List,
			args:          []string{"-all"},
			expectedError: "usage: list: flag provided but not defined: -all",
		},
		{
			name:          "list with an argument - should return a usage error",
			command:       (*Handler).List,
			args:          []string{"all"},
			expectedError: "usage: list takes no arguments, got \"all\"",
		},
		{
			name:          "export without a file - should return a usage error",
			command:       (*Handler).Export,
			expectedError: "usage: export takes one file, got 0",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			err := tc.command(NewHandler(&tc.bookmarks, &output), t.Context(), tc.args)
			if tc.expectedError != "" {
				assert.EqualError(t, err, tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output.String())
			assert.Equal(t, tc.expectedCalledWith, tc.bookmarks.CalledWith)
		})
	}
}

func TestHandler_List_OutputClosed(t *testing.T) {
	bookmarks := &BookmarksStub{Output: []Bookmark{bookmarkB}}

	err := NewHandler(bookmarks, &FileStub{WriteError: os.ErrClosed}).List(t.Context(), nil)
	assert.EqualError(t, err, "print bookmark 2: file already closed")
}

func TestHandler_Export(t *testing.T) {
	tt := []struct {
		name          string
		existing      string
		bookmarks     BookmarksStub
		expectedFile  string
		expectedError string
	}{
		{
			name:         "several bookmarks - should write every one",
			bookmarks:    BookmarksStub{Output: []Bookmark{bookmarkB, bookmarkA}},
			expectedFile: "2\tB\thttps://b.test\n1\tA\thttps://a.test\n",
		},
		{
			name:          "reading fails halfway - should leave no partial file",
			bookmarks:     BookmarksStub{Output: []Bookmark{bookmarkB}, Error: errors.New("upstream down")},
			expectedError: "export to FILE: upstream down",
		},
		{
			name:          "file already exists - should leave it alone",
			existing:      "keep me",
			expectedFile:  "keep me",
			expectedError: "export: open FILE: file exists",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bookmarks.tsv")
			if tc.existing != "" {
				require.NoError(t, os.WriteFile(file, []byte(tc.existing), 0o644))
			}

			err := NewHandler(&tc.bookmarks, &bytes.Buffer{}).Export(t.Context(), []string{file})
			if tc.expectedError != "" {
				assert.EqualError(t, err, strings.ReplaceAll(tc.expectedError, "FILE", file))
			} else {
				assert.NoError(t, err)
			}
			written, _ := os.ReadFile(file)
			assert.Equal(t, tc.expectedFile, string(written))
			if tc.expectedFile == "" {
				assert.NoFileExists(t, file)
			}
		})
	}
}

func TestWriteAndClose(t *testing.T) {
	errDisk := errors.New("disk full")
	errClose := errors.New("close failed")

	tt := []struct {
		name          string
		file          *FileStub
		expectedError error
	}{
		{
			name: "write and close succeed - should return nothing",
			file: &FileStub{},
		},
		{
			name:          "only the close fails - should return its error",
			file:          &FileStub{CloseError: errClose},
			expectedError: errClose,
		},
		{
			name:          "write fails - should still close and return both errors",
			file:          &FileStub{WriteError: errDisk, CloseError: errClose},
			expectedError: errors.Join(fmt.Errorf("print bookmark 1: %w", errDisk), errClose),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			bookmarks := func(yield func(Bookmark, error) bool) {
				yield(Bookmark{ID: 1}, nil)
			}
			err := writeAndClose(tc.file, bookmarks)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.True(t, tc.file.Closed)
		})
	}
}

type BookmarksStub struct {
	Output     []Bookmark
	Error      error
	CalledWith string
}

func (b *BookmarksStub) one() (Bookmark, error) {
	if b.Error != nil {
		return Bookmark{}, b.Error
	}
	return b.Output[0], nil
}

func (b *BookmarksStub) Add(_ context.Context, pageURL string) (Bookmark, error) {
	b.CalledWith = "add " + pageURL
	return b.one()
}

func (b *BookmarksStub) Get(_ context.Context, id int64) (Bookmark, error) {
	b.CalledWith = fmt.Sprintf("get %d", id)
	return b.one()
}

func (b *BookmarksStub) List(_ context.Context, limit int) ([]Bookmark, error) {
	b.CalledWith = fmt.Sprintf("list %d", limit)
	return b.Output, b.Error
}

func (b *BookmarksStub) All(context.Context) iter.Seq2[Bookmark, error] {
	return func(yield func(Bookmark, error) bool) {
		for _, bookmark := range b.Output {
			if !yield(bookmark, nil) {
				return
			}
		}
		if b.Error != nil {
			yield(Bookmark{}, b.Error)
		}
	}
}

type FileStub struct {
	WriteError error
	CloseError error
	Closed     bool
}

func (f *FileStub) Write(p []byte) (int, error) {
	return len(p), f.WriteError
}

func (f *FileStub) Close() error {
	f.Closed = true
	return f.CloseError
}
