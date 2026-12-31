package decide

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	// ErrChanged means that others were faster at every try, so nothing was written.
	ErrChanged = errors.New("changed by others in the meantime")
	// ErrReplaced means that the caller no longer holds the record, so nothing was written.
	ErrReplaced  = errors.New("somebody else has it now")
	errNoVersion = errors.New("record has no version")
)

// Record is a value with its version, which starts at 1. Never delete a record and create it anew: its versions would come again.
type Record[T any] struct {
	Value   T
	Version int64
}

// Store holds records that several programs change.
type Store[T any] interface {
	// Read returns an error when there is no such record.
	Read(ctx context.Context, id string) (Record[T], error)
	// Write saves the value and raises the version by one, in one step and only if the version is still the given one.
	// It reports whether it did, and never repeats itself.
	Write(ctx context.Context, id string, value T, version int64) (bool, error)
}

// Update reads a record, lets next decide on its value, and writes that if nobody changed the record since.
// Otherwise it starts again from the read. So next may run several times and must do nothing but decide.
func Update[T any](ctx context.Context, store Store[T], id string, tries int, next func(T) (T, error)) (Record[T], error) {
	for range max(tries, 1) {
		current, err := store.Read(ctx, id)
		if err != nil {
			return Record[T]{}, fmt.Errorf("read %s: %w", id, err)
		}
		if current.Version < 1 {
			return Record[T]{}, fmt.Errorf("read %s: %w", id, errNoVersion)
		}
		value, err := next(current.Value)
		if err != nil {
			return Record[T]{}, fmt.Errorf("%s: %w", id, err)
		}
		written, err := store.Write(ctx, id, value, current.Version)
		if err != nil {
			return Record[T]{}, fmt.Errorf("write %s: %w", id, err)
		}
		if written {
			return Record[T]{Value: value, Version: current.Version + 1}, nil
		}
	}
	return Record[T]{}, fmt.Errorf("%s: %w", id, ErrChanged)
}

// Keep writes a value on behalf of whoever holds the record, and returns what to hold from now on.
// It doesn't read, so one who was replaced can't take the record back by it.
// In a transaction, the returned record counts only once that is committed.
func Keep[T any](ctx context.Context, store Store[T], id string, held Record[T], value T) (Record[T], error) {
	if held.Version < 1 {
		return Record[T]{}, fmt.Errorf("%s: %w", id, errNoVersion)
	}
	written, err := store.Write(ctx, id, value, held.Version)
	if err != nil {
		return Record[T]{}, fmt.Errorf("write %s: %w", id, err)
	}
	if !written {
		return Record[T]{}, fmt.Errorf("%s: %w", id, ErrReplaced)
	}
	return Record[T]{Value: value, Version: held.Version + 1}, nil
}

// Changed reports whether a statement changed a row. None is an answer, no failure.
func Changed(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
