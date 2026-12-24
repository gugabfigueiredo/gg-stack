package remotejob

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrFailed means the job ended without a result; checking it again won't change that.
var ErrFailed = errors.New("remote job failed")

type State int

const (
	Running State = iota + 1
	Done
	Failed
)

// Status is how far a job got, and why when it failed.
type Status struct {
	State  State
	Reason string
}

// Check asks the API once and returns at once.
type Check func(ctx context.Context) (Status, error)

// Interval is how long to wait before check number n.
type Interval func(n int) time.Duration

// Wait checks a job until it ends, for a caller that can afford to stay around.
// A caller that can't keeps the job's id and does its own checking.
func Wait(ctx context.Context, check Check, interval Interval) error {
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval(n)):
		}

		status, err := check(ctx)
		if err != nil {
			return fmt.Errorf("check job: %w", err)
		}
		switch status.State {
		case Running:
		case Done:
			return nil
		case Failed:
			return fmt.Errorf("%w: %s", ErrFailed, status.Reason)
		default:
			return fmt.Errorf("unknown job state %d", status.State)
		}
	}
}
