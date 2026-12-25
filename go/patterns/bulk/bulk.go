package bulk

import (
	"context"
	"errors"
	"fmt"
)

// ErrUnaccounted means the answer to a batch doesn't cover all of its items.
var ErrUnaccounted = errors.New("answer doesn't cover the batch")

// Rejection is an item that was turned down, and why. Sending it again unchanged won't help.
type Rejection[T any] struct {
	Item   T
	Reason error
}

// Result says what became of every item. The Unprocessed were not written and can be sent again as
// they are. The Unknown were in a call that failed: its answer got lost, so they may have been written.
type Result[T any] struct {
	Accepted    []T
	Rejected    []Rejection[T]
	Unprocessed []T
	Unknown     []T
}

// Write sends one batch. Its error means the call failed; a rejected item is part of the Result.
type Write[T any] func(ctx context.Context, batch []T) (Result[T], error)

// Send writes the items in batches of up to size and adds up what became of them.
// It goes on past rejected items and stops when a call fails. Without a size it sends them all at once.
func Send[T any](ctx context.Context, items []T, size int, write Write[T]) (Result[T], error) {
	if size <= 0 {
		size = len(items)
	}

	var total Result[T]
	for len(items) > 0 {
		batch := items[:min(size, len(items))]
		result, err := write(ctx, batch)
		if err == nil && result.count() != len(batch) {
			err = fmt.Errorf("%w: %d of %d", ErrUnaccounted, result.count(), len(batch))
		}
		if err != nil {
			total.Unknown = append(total.Unknown, batch...)
			total.Unprocessed = append(total.Unprocessed, items[len(batch):]...)
			return total, fmt.Errorf("write batch: %w", err)
		}
		total.Accepted = append(total.Accepted, result.Accepted...)
		total.Rejected = append(total.Rejected, result.Rejected...)
		total.Unprocessed = append(total.Unprocessed, result.Unprocessed...)
		total.Unknown = append(total.Unknown, result.Unknown...)
		items = items[len(batch):]
	}
	return total, nil
}

func (r Result[T]) count() int {
	return len(r.Accepted) + len(r.Rejected) + len(r.Unprocessed) + len(r.Unknown)
}
