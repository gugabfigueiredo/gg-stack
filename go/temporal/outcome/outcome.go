package outcome

import "errors"

// Result is what an activity got done, and the expected refusal that ended it, if any.
type Result[T any] struct {
	Value   T
	Refused string `json:",omitzero"`
}

// Of turns an expected error into a part of the result. Any other error stays one, for Temporal to retry.
func Of[T any](value T, err error, expected ...error) (Result[T], error) {
	for _, refusal := range expected {
		if errors.Is(err, refusal) {
			return Result[T]{Value: value, Refused: refusal.Error()}, nil
		}
	}
	if err != nil {
		return Result[T]{}, err
	}
	return Result[T]{Value: value}, nil
}
