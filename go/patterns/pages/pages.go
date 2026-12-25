package pages

import (
	"context"
	"errors"
	"fmt"
	"iter"
)

// ErrStalled means the source answered with a cursor it had already given, which would never end.
var ErrStalled = errors.New("paging stalled")

// Page is one answer; an empty Next means it is the last.
type Page[T any] struct {
	Items []T
	Next  string
}

// Fetch gets the page at cursor, which is empty for the first one.
type Fetch[T any] func(ctx context.Context, cursor string) (Page[T], error)

// All yields every item, asking for the next page only when the caller gets that far.
// An error is always the last value.
func All[T any](ctx context.Context, fetch Fetch[T]) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var none T
		cursor, seen := "", map[string]bool{}
		for {
			page, err := fetch(ctx, cursor)
			if err != nil {
				yield(none, err)
				return
			}
			for _, item := range page.Items {
				if !yield(item, nil) {
					return
				}
			}
			if page.Next == "" {
				return
			}
			if seen[page.Next] {
				yield(none, fmt.Errorf("%w at cursor %q", ErrStalled, page.Next))
				return
			}
			seen[page.Next] = true
			cursor = page.Next
		}
	}
}
