package decide_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/decide"
)

const schema = `
	CREATE TABLE shows (id TEXT PRIMARY KEY, standing INTEGER NOT NULL);
	CREATE TABLE seats (show_id TEXT, seat TEXT, guest TEXT NOT NULL, PRIMARY KEY (show_id, seat));
	CREATE TABLE halls (id TEXT PRIMARY KEY, usher TEXT NOT NULL, until BIGINT NOT NULL, clean BOOLEAN NOT NULL, version BIGINT NOT NULL);`

var (
	errNoPlace   = errors.New("not enough places left")
	errSeatTaken = errors.New("seat is taken")
	errHallTaken = errors.New("somebody is cleaning it, or it is clean")
)

const claimed = 10 * time.Minute

type Theatre struct {
	db *sql.DB
}

func (t Theatre) SellStanding(ctx context.Context, show string, places int) error {
	if places < 1 {
		return fmt.Errorf("%d places can't be sold", places)
	}
	const q = `UPDATE shows SET standing = standing - ? WHERE id = ? AND standing >= ?`
	return t.change(ctx, errNoPlace, q, places, show, places)
}

func (t Theatre) SellSeat(ctx context.Context, show, seat, guest string) error {
	const q = `INSERT INTO seats (show_id, seat, guest) VALUES (?, ?, ?) ON CONFLICT (show_id, seat) DO NOTHING`
	return t.change(ctx, errSeatTaken, q, show, seat, guest)
}

func (t Theatre) change(ctx context.Context, refusal error, q string, args ...any) error {
	changed, err := decide.Changed(t.db.ExecContext(ctx, q, args...))
	if err == nil && !changed {
		return refusal
	}
	return err
}

type Cleaning struct {
	Usher string
	Until time.Time
	Clean bool
}

func (t Theatre) StartCleaning(ctx context.Context, hall, usher string, now time.Time) (decide.Record[Cleaning], error) {
	return decide.Update(ctx, halls{t.db}, hall, 3, func(c Cleaning) (Cleaning, error) {
		if c.Clean || now.Before(c.Until) {
			return Cleaning{}, errHallTaken
		}
		return Cleaning{Usher: usher, Until: now.Add(claimed)}, nil
	})
}

func (t Theatre) KeepCleaning(ctx context.Context, hall string, held decide.Record[Cleaning], now time.Time) (decide.Record[Cleaning], error) {
	c := held.Value
	c.Until = now.Add(claimed)
	return decide.Keep(ctx, halls{t.db}, hall, held, c)
}

func (t Theatre) FinishCleaning(ctx context.Context, hall string, held decide.Record[Cleaning]) error {
	c := held.Value
	c.Clean = true
	_, err := decide.Keep(ctx, halls{t.db}, hall, held, c)
	return err
}

// halls writes through a database or a transaction.
type halls struct {
	db interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func (h halls) Read(ctx context.Context, id string) (decide.Record[Cleaning], error) {
	const q = `SELECT usher, until, clean, version FROM halls WHERE id = ?`

	var r decide.Record[Cleaning]
	var until int64
	err := h.db.QueryRowContext(ctx, q, id).Scan(&r.Value.Usher, &until, &r.Value.Clean, &r.Version)
	r.Value.Until = time.Unix(until, 0)
	return r, err
}

func (h halls) Write(ctx context.Context, id string, c Cleaning, version int64) (bool, error) {
	const q = `UPDATE halls SET usher = ?, until = ?, clean = ?, version = version + 1 WHERE id = ? AND version = ?`

	return decide.Changed(h.db.ExecContext(ctx, q, c.Usher, c.Until.Unix(), c.Clean, id, version))
}
