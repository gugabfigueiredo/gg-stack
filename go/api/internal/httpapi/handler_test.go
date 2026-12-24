package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
)

func TestHandler_Routes(t *testing.T) {
	tt := []struct {
		name           string
		method         string
		target         string
		body           string
		svc            Service
		db             Database
		expectedStatus int
		expectedBody   string
	}{
		{
			name:           "live with the database down - should return 204",
			method:         http.MethodGet,
			target:         "/live",
			db:             DatabaseStub{PingError: assert.AnError},
			expectedStatus: http.StatusNoContent,
		},
		{
			name:           "ready with the database up - should return 204",
			method:         http.MethodGet,
			target:         "/ready",
			db:             DatabaseStub{},
			expectedStatus: http.StatusNoContent,
		},
		{
			name:           "ready with the database down - should return 503 without the cause",
			method:         http.MethodGet,
			target:         "/ready",
			db:             DatabaseStub{PingError: assert.AnError},
			expectedStatus: http.StatusServiceUnavailable,
			expectedBody:   `{"error":"database unavailable"}`,
		},
		{
			name:           "add a valid url - should return 201 and the bookmark",
			method:         http.MethodPost,
			target:         "/bookmarks",
			body:           `{"url":"https://go.dev"}`,
			svc:            ServiceStub{AddOutput: bookmark.Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", CreatedAt: created}},
			expectedStatus: http.StatusCreated,
			expectedBody:   `{"id":1,"url":"https://go.dev","title":"Go","createdAt":"2026-12-21T09:00:00Z"}`,
		},
		{
			name:           "add with a malformed body - should return 400",
			method:         http.MethodPost,
			target:         "/bookmarks",
			body:           `{`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: decode body: unexpected EOF"}`,
		},
		{
			name:           "add with a body over the limit - should return 413",
			method:         http.MethodPost,
			target:         "/bookmarks",
			body:           `{"url":"` + strings.Repeat("a", maxBody) + `"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusRequestEntityTooLarge,
			expectedBody:   `{"error":"body too large: the limit is 65536 bytes"}`,
		},
		{
			name:           "service rejects the url - should return 400 with the reason",
			method:         http.MethodPost,
			target:         "/bookmarks",
			body:           `{"url":"ftp://go.dev"}`,
			svc:            ServiceStub{AddError: fmt.Errorf("%w: scheme %q is not http or https", bookmark.ErrInvalidURL, "ftp")},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"invalid url: scheme \"ftp\" is not http or https"}`,
		},
		{
			name:           "service reports a duplicate - should return 409",
			method:         http.MethodPost,
			target:         "/bookmarks",
			body:           `{"url":"https://go.dev"}`,
			svc:            ServiceStub{AddError: fmt.Errorf("insert https://go.dev: %w", bookmark.ErrDuplicate)},
			expectedStatus: http.StatusConflict,
			expectedBody:   `{"error":"insert https://go.dev: bookmark already exists"}`,
		},
		{
			name:           "get an unknown id - should return 404",
			method:         http.MethodGet,
			target:         "/bookmarks/9",
			svc:            ServiceStub{GetError: fmt.Errorf("get bookmark 9: %w", bookmark.ErrNotFound)},
			expectedStatus: http.StatusNotFound,
			expectedBody:   `{"error":"get bookmark 9: bookmark not found"}`,
		},
		{
			name:           "get a non-numeric id - should return 400",
			method:         http.MethodGet,
			target:         "/bookmarks/abc",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: id \"abc\" is not a number"}`,
		},
		{
			name:           "list fails unexpectedly - should return 500 without the cause",
			method:         http.MethodGet,
			target:         "/bookmarks?limit=5",
			svc:            ServiceStub{ListError: assert.AnError},
			expectedStatus: http.StatusInternalServerError,
			expectedBody:   `{"error":"internal error"}`,
		},
		{
			name:           "list with nothing stored - should return an empty array",
			method:         http.MethodGet,
			target:         "/bookmarks",
			svc:            ServiceStub{},
			expectedStatus: http.StatusOK,
			expectedBody:   `[]`,
		},
		{
			name:           "list before an id that isn't one - should return 400",
			method:         http.MethodGet,
			target:         "/bookmarks?before=0",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: before \"0\" is not a bookmark id"}`,
		},
		{
			name:           "list untitled - should return the bookmarks still waiting for a title",
			method:         http.MethodGet,
			target:         "/bookmarks/untitled?limit=5",
			svc:            ServiceStub{ListUntitledOutput: []bookmark.Bookmark{{ID: 1, URL: "https://go.dev", Title: "go.dev", TitleTries: 2, CreatedAt: created}}},
			expectedStatus: http.StatusOK,
			expectedBody:   `[{"id":1,"url":"https://go.dev","title":"go.dev","titleTries":2,"createdAt":"2026-12-21T09:00:00Z"}]`,
		},
		{
			name:           "set a title - should return 204 with no body",
			method:         http.MethodPut,
			target:         "/bookmarks/1/title",
			body:           `{"title":"Go"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusNoContent,
		},
		{
			name:           "set an empty title - should return 400",
			method:         http.MethodPut,
			target:         "/bookmarks/1/title",
			body:           `{"title":""}`,
			svc:            ServiceStub{SetTitleError: bookmark.ErrEmptyTitle},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"title is empty"}`,
		},
		{
			name:           "defer a title - should return 204 with no body",
			method:         http.MethodPost,
			target:         "/bookmarks/1/title/defer",
			body:           `{"nextTry":"2026-12-21T10:00:00Z"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusNoContent,
		},
		{
			name:           "defer the title of an unknown id - should return 404",
			method:         http.MethodPost,
			target:         "/bookmarks/9/title/defer",
			body:           `{"nextTry":"2026-12-21T10:00:00Z"}`,
			svc:            ServiceStub{DeferTitleError: bookmark.ErrNotFound},
			expectedStatus: http.StatusNotFound,
			expectedBody:   `{"error":"bookmark not found"}`,
		},
		{
			name:           "defer a title without a next try - should return 400",
			method:         http.MethodPost,
			target:         "/bookmarks/1/title/defer",
			body:           `{}`,
			svc:            ServiceStub{DeferTitleError: bookmark.ErrNoNextTry},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"next try is missing"}`,
		},
		{
			name:           "get a stored id - should return the bookmark",
			method:         http.MethodGet,
			target:         "/bookmarks/1",
			svc:            ServiceStub{GetOutput: bookmark.Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", CreatedAt: created}},
			expectedStatus: http.StatusOK,
			expectedBody:   `{"id":1,"url":"https://go.dev","title":"Go","createdAt":"2026-12-21T09:00:00Z"}`,
		},
		{
			name:           "list with bookmarks stored - should return them",
			method:         http.MethodGet,
			target:         "/bookmarks?before=2&limit=5",
			svc:            ServiceStub{ListOutput: []bookmark.Bookmark{bookmark.Bookmark{ID: 1, URL: "https://go.dev", Title: "Go", CreatedAt: created}}},
			expectedStatus: http.StatusOK,
			expectedBody:   `[{"id":1,"url":"https://go.dev","title":"Go","createdAt":"2026-12-21T09:00:00Z"}]`,
		},
		{
			name:           "list before something that isn't a number - should return 400",
			method:         http.MethodGet,
			target:         "/bookmarks?before=abc",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: before \"abc\" is not a bookmark id"}`,
		},
		{
			name:           "list with a limit that isn't a number - should return 400",
			method:         http.MethodGet,
			target:         "/bookmarks?limit=many",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: limit \"many\" is not a number"}`,
		},
		{
			name:           "list untitled with a limit that isn't a number - should return 400",
			method:         http.MethodGet,
			target:         "/bookmarks/untitled?limit=many",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: limit \"many\" is not a number"}`,
		},
		{
			name:           "list untitled fails unexpectedly - should return 500 without the cause",
			method:         http.MethodGet,
			target:         "/bookmarks/untitled",
			svc:            ServiceStub{ListUntitledError: assert.AnError},
			expectedStatus: http.StatusInternalServerError,
			expectedBody:   `{"error":"internal error"}`,
		},
		{
			name:           "set the title of a non-numeric id - should return 400",
			method:         http.MethodPut,
			target:         "/bookmarks/abc/title",
			body:           `{"title":"Go"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: id \"abc\" is not a number"}`,
		},
		{
			name:           "set a title with no body - should return 400",
			method:         http.MethodPut,
			target:         "/bookmarks/1/title",
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: decode body: EOF"}`,
		},
		{
			name:           "defer the title of a non-numeric id - should return 400",
			method:         http.MethodPost,
			target:         "/bookmarks/abc/title/defer",
			body:           `{"nextTry":"2026-12-21T10:00:00Z"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: id \"abc\" is not a number"}`,
		},
		{
			name:           "defer a title until something that isn't a time - should return 400",
			method:         http.MethodPost,
			target:         "/bookmarks/1/title/defer",
			body:           `{"nextTry":"tomorrow"}`,
			svc:            ServiceStub{},
			expectedStatus: http.StatusBadRequest,
			expectedBody:   `{"error":"bad request: decode body: parsing time \"tomorrow\" as \"2006-01-02T15:04:05Z07:00\": cannot parse \"tomorrow\" as \"2006\""}`,
		},
	}

	log := slog.New(slog.DiscardHandler)

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			NewHandler(tc.svc, tc.db, log).Routes().ServeHTTP(rec, req)
			assert.Equal(t, tc.expectedStatus, rec.Code)
			assert.Equal(t, tc.expectedBody, strings.TrimSpace(rec.Body.String()))
		})
	}
}

var created = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

type ServiceStub struct {
	Service

	AddOutput  bookmark.Bookmark
	AddError   error
	GetOutput  bookmark.Bookmark
	GetError   error
	ListOutput []bookmark.Bookmark
	ListError  error

	ListUntitledOutput []bookmark.Bookmark
	ListUntitledError  error

	SetTitleError   error
	DeferTitleError error
}

func (s ServiceStub) Add(ctx context.Context, rawURL string) (bookmark.Bookmark, error) {
	return s.AddOutput, s.AddError
}

func (s ServiceStub) Get(ctx context.Context, id int64) (bookmark.Bookmark, error) {
	return s.GetOutput, s.GetError
}

func (s ServiceStub) List(ctx context.Context, before int64, limit int) ([]bookmark.Bookmark, error) {
	return s.ListOutput, s.ListError
}

func (s ServiceStub) ListUntitled(ctx context.Context, limit int) ([]bookmark.Bookmark, error) {
	return s.ListUntitledOutput, s.ListUntitledError
}

func (s ServiceStub) SetTitle(ctx context.Context, id int64, title string) error {
	return s.SetTitleError
}

func (s ServiceStub) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	return s.DeferTitleError
}

type DatabaseStub struct {
	Database

	PingError error
}

func (d DatabaseStub) Ping(ctx context.Context) error {
	return d.PingError
}
