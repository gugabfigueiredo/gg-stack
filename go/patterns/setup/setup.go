package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const undoTimeout = 30 * time.Second

var (
	ErrExists   = errors.New("already exists")
	ErrNotFound = errors.New("not found")
	ErrNotOurs  = errors.New("belongs to someone else")
)

// Place is where things are set up. Create marks what it makes with the run that made it, and returns
// ErrExists rather than take over what is there. CreatedBy and Delete return ErrNotFound for what isn't.
type Place interface {
	Create(ctx context.Context, name, run string) error
	CreatedBy(ctx context.Context, name string) (run string, err error)
	Delete(ctx context.Context, name string) error
}

// Up creates every name in order under a run id nobody used before.
// When one fails it takes down what this run created, and nothing else.
func Up(ctx context.Context, place Place, run string, names []string) error {
	if run == "" {
		return errors.New("run id is required")
	}
	for i, name := range names {
		if err := place.Create(ctx, name, run); err != nil {
			return errors.Join(fmt.Errorf("create %s: %w", name, err), undo(ctx, place, run, names[:i+1]))
		}
	}
	return nil
}

func undo(ctx context.Context, place Place, run string, tried []string) error {
	// WHY: a cancelled setup still has to clean up after itself.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()

	var failed []error
	for _, name := range slices.Backward(tried) {
		// WHY: a create that failed may have worked with its answer lost, and the mark is what tells.
		if err := takeDown(ctx, place, run, name); err != nil && !errors.Is(err, ErrNotOurs) {
			failed = append(failed, fmt.Errorf("undo: %w", err))
		}
	}
	return errors.Join(failed...)
}

// Down removes what the run created, last one first, and goes on past what it can't remove.
// What is gone already counts as removed; what carries another mark, or none, stays.
func Down(ctx context.Context, place Place, run string, names []string) error {
	if run == "" {
		return errors.New("run id is required")
	}
	var failed []error
	for _, name := range slices.Backward(names) {
		if err := takeDown(ctx, place, run, name); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

func takeDown(ctx context.Context, place Place, run, name string) error {
	owner, err := place.CreatedBy(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find out who created %s: %w", name, err)
	}
	if owner != run {
		return fmt.Errorf("remove %s: %w", name, ErrNotOurs)
	}
	if err := place.Delete(ctx, name); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("remove %s: %w", name, err)
	}
	return nil
}
