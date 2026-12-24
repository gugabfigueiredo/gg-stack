package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gugabfigueiredo/gg-stack/go/api/internal/bookmark"
)

const bookmarkCols = `id, url, title, title_fetched_at, title_tries, created_at`

var _ bookmark.Store = (*Store)(nil)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return nil
}

func (s *Store) Insert(ctx context.Context, b bookmark.Bookmark) (int64, error) {
	const q = `
		INSERT INTO bookmarks (url, title, title_fetched_at, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (url) DO NOTHING
		RETURNING id`

	var id int64
	err := s.db.QueryRowContext(ctx, q, b.URL, b.Title, nullTime(b.TitleFetchedAt), b.CreatedAt.Format(time.RFC3339)).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return 0, bookmark.ErrDuplicate
	case err != nil:
		return 0, fmt.Errorf("insert bookmark: %w", err)
	}
	return id, nil
}

func (s *Store) Get(ctx context.Context, id int64) (bookmark.Bookmark, error) {
	const q = `SELECT ` + bookmarkCols + ` FROM bookmarks WHERE id = ?`

	b, err := scanBookmark(s.db.QueryRowContext(ctx, q, id))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return bookmark.Bookmark{}, bookmark.ErrNotFound
	case err != nil:
		return bookmark.Bookmark{}, fmt.Errorf("select bookmark: %w", err)
	}
	return b, nil
}

func (s *Store) List(ctx context.Context, before int64, limit int) ([]bookmark.Bookmark, error) {
	const q = `
		SELECT ` + bookmarkCols + `
		FROM bookmarks
		WHERE ? = 0 OR id < ?
		ORDER BY id DESC
		LIMIT ?`

	return s.query(ctx, q, before, before, limit)
}

func (s *Store) ListUntitled(ctx context.Context, dueBy time.Time, limit int) ([]bookmark.Bookmark, error) {
	const q = `
		SELECT ` + bookmarkCols + `
		FROM bookmarks
		WHERE title_fetched_at IS NULL
			AND (title_next_try_at IS NULL OR title_next_try_at <= ?)
		ORDER BY title_next_try_at NULLS FIRST, id
		LIMIT ?`

	return s.query(ctx, q, nullTime(dueBy), limit)
}

func (s *Store) SetTitle(ctx context.Context, id int64, title string, fetchedAt time.Time) error {
	const q = `UPDATE bookmarks SET title = ?, title_fetched_at = ? WHERE id = ?`

	return s.updateOne(ctx, id, q, title, nullTime(fetchedAt), id)
}

func (s *Store) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	const q = `UPDATE bookmarks SET title_next_try_at = ?, title_tries = title_tries + 1 WHERE id = ?`

	return s.updateOne(ctx, id, q, nullTime(nextTry), id)
}

func (s *Store) updateOne(ctx context.Context, id int64, q string, args ...any) error {
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("update bookmark %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update bookmark %d: %w", id, err)
	}
	if n == 0 {
		return bookmark.ErrNotFound
	}
	return nil
}

func (s *Store) query(ctx context.Context, q string, args ...any) ([]bookmark.Bookmark, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("select bookmarks: %w", err)
	}
	defer rows.Close()

	var out []bookmark.Bookmark
	for rows.Next() {
		b, err := scanBookmark(rows)
		if err != nil {
			return nil, fmt.Errorf("scan bookmark: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bookmarks: %w", err)
	}
	return out, nil
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanBookmark(row scanner) (bookmark.Bookmark, error) {
	var (
		b       bookmark.Bookmark
		fetched sql.NullString
		created string
	)
	if err := row.Scan(&b.ID, &b.URL, &b.Title, &fetched, &b.TitleTries, &created); err != nil {
		return bookmark.Bookmark{}, err
	}

	var err error
	if b.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
		return bookmark.Bookmark{}, fmt.Errorf("parse created_at %q: %w", created, err)
	}
	if fetched.Valid {
		if b.TitleFetchedAt, err = time.Parse(time.RFC3339, fetched.String); err != nil {
			return bookmark.Bookmark{}, fmt.Errorf("parse title_fetched_at %q: %w", fetched.String, err)
		}
	}
	return b, nil
}
