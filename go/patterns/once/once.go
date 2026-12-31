package once

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

var (
	ErrNoID         = errors.New("message has no id")
	ErrOtherContent = errors.New("id was taken with other content")
	errNoAnswer     = errors.New("no answer to keep for a repeat")
)

// Ledger notes which messages were taken in. All its methods use the transaction that the work uses.
type Ledger interface {
	// Claim notes the id unless it is there, decided by a unique constraint, and reports whether it did.
	Claim(ctx context.Context, id string, content []byte) (bool, error)
	// Keep saves the answer beside the id, and returns an error when the id is no longer noted.
	Keep(ctx context.Context, id string, answer []byte) error
	// Kept returns what was noted for the id, and an error when nothing was.
	Kept(ctx context.Context, id string) (content, answer []byte, err error)
}

// Result is the answer to a message. Repeat means that the work was done before, and this is what was answered then.
type Result struct {
	Answer []byte
	Repeat bool
}

// Take does the work of a message unless it was done before. Commit when the error is nil, and roll back otherwise.
// Work returns every error of the database, and a refusal that is final as its answer, before it changes anything.
func Take(ctx context.Context, ledger Ledger, id string, content []byte, work func(context.Context) ([]byte, error)) (Result, error) {
	if id == "" {
		return Result{}, ErrNoID
	}
	sum := sha256.Sum256(content)
	first, err := ledger.Claim(ctx, id, sum[:])
	if err != nil {
		return Result{}, fmt.Errorf("claim message %s: %w", id, err)
	}
	if !first {
		return repeat(ctx, ledger, id, sum[:])
	}

	answer, err := work(ctx)
	if err == nil && len(answer) == 0 {
		err = errNoAnswer
	}
	if err != nil {
		return Result{}, fmt.Errorf("message %s: %w", id, err)
	}
	if err := ledger.Keep(ctx, id, answer); err != nil {
		return Result{}, fmt.Errorf("keep answer to message %s: %w", id, err)
	}
	return Result{Answer: answer}, nil
}

func repeat(ctx context.Context, ledger Ledger, id string, sum []byte) (Result, error) {
	content, answer, err := ledger.Kept(ctx, id)
	if err == nil && len(answer) == 0 {
		err = errNoAnswer
	}
	if err != nil {
		return Result{}, fmt.Errorf("read answer to message %s: %w", id, err)
	}
	if !bytes.Equal(content, sum) {
		return Result{}, fmt.Errorf("message %s: %w", id, ErrOtherContent)
	}
	return Result{Answer: answer, Repeat: true}, nil
}
