package since

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"
)

const defaultBatch = 100

// Window is what a run asks the source for: all that changed between From and To, both included and in UTC.
type Window struct {
	From time.Time
	To   time.Time
}

// Mark remembers the newest change that is safely stored.
type Mark interface {
	// Load returns the zero time only when none was ever saved.
	Load(ctx context.Context) (time.Time, error)
	// Save keeps the later one, the one that is there or this one.
	Save(ctx context.Context, mark time.Time) error
}

// Reader stores what changed at a source since the last run.
type Reader[T any] struct {
	Mark Mark
	// Start is where the first run begins. What changed before it is never read.
	Start time.Time
	// Overlap is how long after its change an item may still show up at the source. That much is read again.
	Overlap time.Duration
	// Step is the most that one Read covers; 0 means all at once.
	Step time.Duration
	// Read gives all that changed in the window, in any order, or an error.
	Read    func(ctx context.Context, w Window) iter.Seq2[T, error]
	Changed func(T) time.Time
	// Store must bear getting an item again, and never replace a newer version with an older one.
	Store func(ctx context.Context, items []T) error
	Batch int
}

// Report says how many items were stored, also those that came again, and where the mark is now.
type Report struct {
	Stored int
	Mark   time.Time
}

// Run reads up to a fixed end, usually now. It moves the mark after each window, and only when all of it is stored.
func (r Reader[T]) Run(ctx context.Context, end time.Time) (Report, error) {
	if r.Overlap <= 0 || r.Start.IsZero() {
		return Report{}, errors.New("overlap or start is missing: how late can an item show up, and how far back do we need them?")
	}
	mark, err := r.Mark.Load(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("load mark: %w", err)
	}
	from, mark, end := r.Start.UTC(), mark.UTC(), end.UTC()
	if !mark.IsZero() {
		from = mark.Add(-r.Overlap)
	}
	report := Report{Mark: mark}
	if !from.Before(end) {
		return report, fmt.Errorf("nothing to read between %v and %v", from, end)
	}

	for from.Before(end) {
		w := Window{From: from, To: end}
		if r.Step > 0 && from.Add(r.Step).Before(end) {
			w.To = from.Add(r.Step)
		}
		newest, err := r.storeAll(ctx, w, &report)
		if err != nil {
			return report, err
		}
		if err := r.moveMark(ctx, newest, w, &report); err != nil {
			return report, err
		}
		from = w.To
	}
	return report, nil
}

func (r Reader[T]) moveMark(ctx context.Context, newest time.Time, w Window, report *Report) error {
	if newest.After(w.To) {
		newest = w.To
	}
	if !newest.After(report.Mark) {
		return nil
	}
	if err := r.Mark.Save(ctx, newest); err != nil {
		return fmt.Errorf("save mark %v: %w", newest, err)
	}
	report.Mark = newest
	return nil
}

func (r Reader[T]) storeAll(ctx context.Context, w Window, report *Report) (newest time.Time, err error) {
	size := r.Batch
	if size <= 0 {
		size = defaultBatch
	}
	var batch []T
	store := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := r.Store(ctx, batch); err != nil {
			return fmt.Errorf("store: %w", err)
		}
		report.Stored += len(batch)
		batch = nil
		return nil
	}
	for item, err := range r.Read(ctx, w) {
		if err != nil {
			return newest, fmt.Errorf("read since %v: %w", w.From, err)
		}
		if changed := r.Changed(item); changed.After(newest) {
			newest = changed.UTC()
		}
		if batch = append(batch, item); len(batch) == size {
			if err := store(); err != nil {
				return newest, err
			}
		}
	}
	// WHY: a Read that stops because ctx ended may just end, and what is missing would pass for nothing there.
	if err := ctx.Err(); err != nil {
		return newest, fmt.Errorf("read since %v: %w", w.From, err)
	}
	return newest, store()
}
