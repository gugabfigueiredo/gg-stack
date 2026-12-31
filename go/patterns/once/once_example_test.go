package once_test

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/once"
)

const schema = `
	CREATE TABLE stock (item TEXT PRIMARY KEY, boxes INTEGER NOT NULL);
	CREATE TABLE taken (
		id      TEXT PRIMARY KEY,
		content BLOB NOT NULL,
		answer  BLOB,
		at      TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	INSERT INTO stock (item, boxes) VALUES ('tea', 10);`

type Delivery struct {
	Item  string `json:"item"`
	Boxes int    `json:"boxes"`
}

type reply struct {
	Status int    `json:"status"`
	Text   string `json:"text"`
}

type Warehouse struct {
	db *sql.DB
}

func (w Warehouse) Receive(ctx context.Context, id string, d Delivery) (once.Result, error) {
	content := fmt.Appendf(nil, "add to stock: %d of %q", d.Boxes, d.Item)
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return once.Result{}, err
	}
	defer tx.Rollback()

	result, err := once.Take(ctx, ledger{tx}, id, content, func(ctx context.Context) ([]byte, error) {
		return addToStock(ctx, tx, d)
	})
	if err != nil {
		return once.Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return once.Result{}, fmt.Errorf("commit message %s: %w", id, err)
	}
	return result, nil
}

func addToStock(ctx context.Context, tx *sql.Tx, d Delivery) ([]byte, error) {
	const q = `UPDATE stock SET boxes = boxes + ? WHERE item = ? RETURNING boxes`

	var boxes int
	err := tx.QueryRowContext(ctx, q, d.Boxes, d.Item).Scan(&boxes)
	if errors.Is(err, sql.ErrNoRows) {
		return json.Marshal(reply{http.StatusUnprocessableEntity, "no such item: " + d.Item})
	}
	if err != nil {
		return nil, fmt.Errorf("add to stock: %w", err)
	}
	return json.Marshal(reply{http.StatusOK, fmt.Sprintf("%d boxes", boxes)})
}

type ledger struct {
	tx *sql.Tx
}

func (l ledger) Claim(ctx context.Context, id string, content []byte) (bool, error) {
	const q = `INSERT INTO taken (id, content) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`

	res, err := l.tx.ExecContext(ctx, q, id, content)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (l ledger) Keep(ctx context.Context, id string, answer []byte) error {
	res, err := l.tx.ExecContext(ctx, `UPDATE taken SET answer = ? WHERE id = ?`, answer, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return cmp.Or(err, errors.New("its id is no longer noted"))
	}
	return nil
}

func (l ledger) Kept(ctx context.Context, id string) (content, answer []byte, err error) {
	err = l.tx.QueryRowContext(ctx, `SELECT content, answer FROM taken WHERE id = ?`, id).Scan(&content, &answer)
	return content, answer, err
}

func (w Warehouse) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		http.Error(rw, "not all of it arrived, send it again", http.StatusServiceUnavailable)
		return
	}
	var d Delivery
	if err := json.Unmarshal(body, &d); err != nil {
		http.Error(rw, "unreadable delivery", http.StatusUnprocessableEntity)
		return
	}
	result, err := w.Receive(req.Context(), req.Header.Get("Idempotency-Key"), d)
	var first reply
	if err == nil {
		err = json.Unmarshal(result.Answer, &first)
	}
	switch {
	case err == nil:
		rw.WriteHeader(first.Status)
		fmt.Fprintln(rw, first.Text)
	case errors.Is(err, once.ErrNoID), errors.Is(err, once.ErrOtherContent):
		http.Error(rw, err.Error(), http.StatusUnprocessableEntity)
	default:
		http.Error(rw, "not taken in, send it again", http.StatusServiceUnavailable)
	}
}
