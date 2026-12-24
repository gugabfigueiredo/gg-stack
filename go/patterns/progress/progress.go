package progress

import (
	"context"
	"fmt"
)

// Store keeps the position up to which the work is safe. Load returns the zero position before the first Save.
type Store[P any] interface {
	Load(ctx context.Context) (P, error)
	Save(ctx context.Context, position P) error
}

// Batch is the work found after a position, the position that follows it, and whether it is the last.
type Batch[T, P any] struct {
	Items []T
	Next  P
	Last  bool
}

// Run goes on from the saved position until the last batch, and saves a position only once its batch is applied.
// A crash in between applies that batch again, so applying one twice must be harmless.
func Run[T, P any](
	ctx context.Context,
	store Store[P],
	read func(context.Context, P) (Batch[T, P], error),
	apply func(context.Context, []T) error,
) error {
	position, err := store.Load(ctx)
	if err != nil {
		return fmt.Errorf("load position: %w", err)
	}

	for {
		batch, err := read(ctx, position)
		if err != nil {
			return fmt.Errorf("read after %v: %w", position, err)
		}
		if err := apply(ctx, batch.Items); err != nil {
			return fmt.Errorf("apply after %v: %w", position, err)
		}
		if err := store.Save(ctx, batch.Next); err != nil {
			return fmt.Errorf("save position %v: %w", batch.Next, err)
		}
		if batch.Last {
			return nil
		}
		position = batch.Next
	}
}
