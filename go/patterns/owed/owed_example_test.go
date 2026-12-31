package owed_test

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/owed"
)

const schema = `
	CREATE TABLE appointments (id INTEGER PRIMARY KEY, day TEXT NOT NULL);
	CREATE TABLE owed (
		id     TEXT    PRIMARY KEY,
		body   TEXT    NOT NULL,
		saved  INTEGER NOT NULL,
		turn   INTEGER NOT NULL,
		state  TEXT    NOT NULL DEFAULT 'waiting',
		reason TEXT    NOT NULL DEFAULT ''
	);
	INSERT INTO appointments (id, day) VALUES (1, 'monday');`

var errNoAppointment = errors.New("no such appointment")

type Clinic struct {
	db *sql.DB
}

func (c Clinic) Move(ctx context.Context, appointment int, day string) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE appointments SET day = ? WHERE id = ?`, day, appointment)
	if err != nil {
		return fmt.Errorf("move appointment %d: %w", appointment, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return fmt.Errorf("move appointment %d: %w", appointment, cmp.Or(err, errNoAppointment))
	}
	const q = `INSERT INTO owed (id, body, saved, turn) VALUES (?, ?, ?, ?)`
	reminder, now := fmt.Sprintf("appointment %d is on %s", appointment, day), time.Now().UnixNano()
	if _, err := tx.ExecContext(ctx, q, rand.Text(), reminder, now, now); err != nil {
		return fmt.Errorf("save reminder: %w", err)
	}
	return tx.Commit()
}

func (c Clinic) Remind(ctx context.Context, receiver string) (owed.Report, error) {
	return owed.Sender{Store: c, Send: func(ctx context.Context, m owed.Message) error {
		return post(ctx, receiver, m)
	}}.Run(ctx)
}

func (c Clinic) Unsent(ctx context.Context, limit int) ([]owed.Message, error) {
	const q = `SELECT id, body FROM owed WHERE state = 'waiting' ORDER BY turn LIMIT ?`

	rows, err := c.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []owed.Message
	for rows.Next() {
		var m owed.Message
		if err := rows.Scan(&m.ID, &m.Body); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (c Clinic) MarkSent(ctx context.Context, id string) error {
	return c.exec(ctx, `UPDATE owed SET state = 'sent', reason = '' WHERE id = ?`, id)
}

func (c Clinic) TryLater(ctx context.Context, id string, cause error) error {
	const q = `UPDATE owed SET turn = max(?, (SELECT max(turn) + 1 FROM owed WHERE state = 'waiting')), reason = ?
		WHERE id = ? AND state = 'waiting'`

	return c.exec(ctx, q, time.Now().UnixNano(), cause.Error(), id)
}

func (c Clinic) SetAside(ctx context.Context, id string, cause error) error {
	return c.exec(ctx, `UPDATE owed SET state = 'aside', reason = ? WHERE id = ? AND state = 'waiting'`, cause.Error(), id)
}

func (c Clinic) exec(ctx context.Context, q string, args ...any) error {
	_, err := c.db.ExecContext(ctx, q, args...)
	return err
}

var client = http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(ctx context.Context, receiver string, m owed.Message) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, receiver, strings.NewReader(string(m.Body)))
	if err != nil {
		return err
	}
	req.Header.Set("Idempotency-Key", m.ID)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode/100 == 2:
		return nil
	case resp.StatusCode == http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: status %d", owed.ErrRefused, resp.StatusCode)
	default:
		return fmt.Errorf("status %d", resp.StatusCode)
	}
}
