package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
)

const (
	maxBody      = 64 << 10
	readyTimeout = 2 * time.Second
)

type Service interface {
	Add(ctx context.Context, rawURL string) (bookmark.Bookmark, error)
	Get(ctx context.Context, id int64) (bookmark.Bookmark, error)
	List(ctx context.Context, before int64, limit int) ([]bookmark.Bookmark, error)
	ListUntitled(ctx context.Context, limit int) ([]bookmark.Bookmark, error)
	SetTitle(ctx context.Context, id int64, title string) error
	DeferTitle(ctx context.Context, id int64, nextTry time.Time) error
}

type Database interface {
	Ping(ctx context.Context) error
}

type Handler struct {
	svc Service
	db  Database
	log *slog.Logger
}

func NewHandler(svc Service, db Database, log *slog.Logger) *Handler {
	return &Handler{svc: svc, db: db, log: log}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /live", h.live)
	mux.HandleFunc("GET /ready", h.ready)
	mux.HandleFunc("POST /bookmarks", h.add)
	mux.HandleFunc("GET /bookmarks", h.list)
	mux.HandleFunc("GET /bookmarks/untitled", h.listUntitled)
	mux.HandleFunc("GET /bookmarks/{id}", h.get)
	mux.HandleFunc("PUT /bookmarks/{id}/title", h.setTitle)
	mux.HandleFunc("POST /bookmarks/{id}/title/defer", h.deferTitle)
	return mux
}

func (h *Handler) live(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		h.log.ErrorContext(ctx, "not ready", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, bookmarkapi.ErrorResponse{Error: "database unavailable"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) add(w http.ResponseWriter, r *http.Request) {
	var req bookmarkapi.AddRequest
	if err := decode(w, r, &req); err != nil {
		h.fail(w, r, err)
		return
	}

	b, err := h.svc.Add(r.Context(), req.URL)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toResponse(b))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	b, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(b))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	before, err := queryBefore(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	limit, err := queryLimit(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	bms, err := h.svc.List(r.Context(), before, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponses(bms))
}

func (h *Handler) listUntitled(w http.ResponseWriter, r *http.Request) {
	limit, err := queryLimit(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	bms, err := h.svc.ListUntitled(r.Context(), limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponses(bms))
}

func (h *Handler) setTitle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var req bookmarkapi.SetTitleRequest
	if err := decode(w, r, &req); err != nil {
		h.fail(w, r, err)
		return
	}

	if err := h.svc.SetTitle(r.Context(), id, req.Title); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deferTitle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	var req bookmarkapi.DeferTitleRequest
	if err := decode(w, r, &req); err != nil {
		h.fail(w, r, err)
		return
	}

	if err := h.svc.DeferTitle(r.Context(), id, req.NextTry); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return fmt.Errorf("%w: the limit is %d bytes", errTooLarge, tooLarge.Limit)
	case err != nil:
		return fmt.Errorf("%w: decode body: %w", errBadRequest, err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: id %q is not a number", errBadRequest, r.PathValue("id"))
	}
	return id, nil
}

func queryBefore(r *http.Request) (int64, error) {
	raw := r.URL.Query().Get("before")
	if raw == "" {
		return 0, nil
	}
	before, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || before <= 0 {
		return 0, fmt.Errorf("%w: before %q is not a bookmark id", errBadRequest, raw)
	}
	return before, nil
}

func queryLimit(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 0, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: limit %q is not a number", errBadRequest, raw)
	}
	return limit, nil
}

var (
	errBadRequest = errors.New("bad request")
	errTooLarge   = errors.New("body too large")
)

func statusOf(err error) int {
	switch {
	case errors.Is(err, errBadRequest), errors.Is(err, bookmark.ErrInvalidURL),
		errors.Is(err, bookmark.ErrEmptyTitle), errors.Is(err, bookmark.ErrNoNextTry):
		return http.StatusBadRequest
	case errors.Is(err, errTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, bookmark.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, bookmark.ErrDuplicate):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	status := statusOf(err)
	if status == http.StatusInternalServerError {
		h.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeJSON(w, status, bookmarkapi.ErrorResponse{Error: "internal error"})
		return
	}
	writeJSON(w, status, bookmarkapi.ErrorResponse{Error: err.Error()})
}

func toResponse(b bookmark.Bookmark) bookmarkapi.Bookmark {
	return bookmarkapi.Bookmark{ID: b.ID, URL: b.URL, Title: b.Title, TitleTries: b.TitleTries, CreatedAt: b.CreatedAt}
}

func toResponses(bms []bookmark.Bookmark) []bookmarkapi.Bookmark {
	out := make([]bookmarkapi.Bookmark, 0, len(bms))
	for _, b := range bms {
		out = append(out, toResponse(b))
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
