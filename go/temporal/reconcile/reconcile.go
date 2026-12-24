package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// ErrMissing means nothing with this name is running yet.
var ErrMissing = errors.New("missing")

// Live is what actually runs. Get reads it back into the type it is declared with, so that whatever
// a declaration can say is compared. One that no declaration could describe comes back as the zero T.
type Live[T comparable] interface {
	Names(ctx context.Context) ([]string, error)
	Get(ctx context.Context, name string) (T, error)
	Create(ctx context.Context, name string, declared T) error
	Update(ctx context.Context, name string, declared T) error
}

// Report is what happened to each name. Undeclared ones run without anybody declaring them.
type Report struct {
	Created    []string
	Updated    []string
	Unchanged  []string
	Undeclared []string
}

// Run creates what is missing and updates what differs. One failure doesn't stop the others.
// It never deletes: a declaration missing by mistake would take running work with it.
func Run[T comparable](ctx context.Context, live Live[T], declared map[string]T) (Report, error) {
	var report Report
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if err := settle(ctx, live, name, declared[name], &report); err != nil {
			errs = append(errs, fmt.Errorf("reconcile %s: %w", name, err))
		}
	}

	names, err := live.Names(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("list what is live: %w", err))
	}
	for _, name := range names {
		if _, ok := declared[name]; !ok {
			report.Undeclared = append(report.Undeclared, name)
		}
	}
	return report, errors.Join(errs...)
}

func settle[T comparable](ctx context.Context, live Live[T], name string, declared T, report *Report) error {
	current, err := live.Get(ctx, name)
	switch {
	case errors.Is(err, ErrMissing):
		if err := live.Create(ctx, name, declared); err != nil {
			return fmt.Errorf("create: %w", err)
		}
		report.Created = append(report.Created, name)
	case err != nil:
		return fmt.Errorf("read: %w", err)
	case current == declared:
		report.Unchanged = append(report.Unchanged, name)
	default:
		if err := live.Update(ctx, name, declared); err != nil {
			return fmt.Errorf("update: %w", err)
		}
		report.Updated = append(report.Updated, name)
	}
	return nil
}
