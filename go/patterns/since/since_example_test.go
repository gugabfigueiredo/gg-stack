package since_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/since"
)

const schema = `
	CREATE TABLE results (id TEXT PRIMARY KEY, value TEXT NOT NULL, changed BIGINT NOT NULL);
	CREATE TABLE marks (source TEXT PRIMARY KEY, changed BIGINT NOT NULL);`

type Result struct {
	ID      string
	Value   string
	Changed time.Time
}

type Clinic struct {
	db  *sql.DB
	lab func(ctx context.Context, w since.Window) iter.Seq2[Result, error]
}

func (c Clinic) ImportResults(ctx context.Context, now time.Time) (since.Report, error) {
	return since.Reader[Result]{
		Mark:    c,
		Start:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Overlap: 48 * time.Hour,
		Step:    30 * 24 * time.Hour,
		Read:    c.lab,
		Changed: func(r Result) time.Time { return r.Changed },
		Store: func(ctx context.Context, results []Result) error {
			return c.store(ctx, results, now)
		},
	}.Run(ctx, now)
}

func (c Clinic) store(ctx context.Context, results []Result, now time.Time) error {
	const q = `INSERT INTO results (id, value, changed) VALUES (?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET value = excluded.value, changed = excluded.changed
		WHERE excluded.changed >= results.changed`

	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, r := range results {
		changed := r.Changed
		if changed.After(now) {
			changed = now
		}
		if _, err := tx.ExecContext(ctx, q, r.ID, r.Value, changed.UnixNano()); err != nil {
			return fmt.Errorf("result %s: %w", r.ID, err)
		}
	}
	return tx.Commit()
}

func (c Clinic) Load(ctx context.Context) (time.Time, error) {
	var changed int64
	err := c.db.QueryRowContext(ctx, `SELECT changed FROM marks WHERE source = 'lab'`).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return time.Unix(0, changed).UTC(), err
}

func (c Clinic) Save(ctx context.Context, mark time.Time) error {
	const q = `INSERT INTO marks (source, changed) VALUES ('lab', ?)
		ON CONFLICT (source) DO UPDATE SET changed = excluded.changed WHERE excluded.changed > marks.changed`

	_, err := c.db.ExecContext(ctx, q, mark.UnixNano())
	return err
}
