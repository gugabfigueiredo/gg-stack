package splitting

import "fmt"

// SmallestError names the piece that is still refused and can't be cut any further.
type SmallestError[T any] struct {
	Piece T
	Err   error
}

func (e *SmallestError[T]) Error() string {
	return fmt.Sprintf("%v can't be split any further: %v", e.Piece, e.Err)
}

func (e *SmallestError[T]) Unwrap() error { return e.Err }

// Halve cuts a piece in two smaller ones, in order. It returns false for one that can't be cut.
type Halve[T any] func(piece T) (first, second T, ok bool)

// Do does the whole at once, and in halves only where that is refused as too large.
// A refused call must leave nothing behind, since its halves do the same work again.
func Do[T any](whole T, do func(T) error, tooLarge func(error) bool, halve Halve[T]) error {
	err := do(whole)
	if err == nil || !tooLarge(err) {
		return err
	}
	first, second, ok := halve(whole)
	if !ok {
		return &SmallestError[T]{Piece: whole, Err: err}
	}
	if err := Do(first, do, tooLarge, halve); err != nil {
		return err
	}
	return Do(second, do, tooLarge, halve)
}
