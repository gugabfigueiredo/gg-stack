package turns

import (
	"errors"
	"time"

	"go.temporal.io/sdk/workflow"
)

// ErrStalled means a turn neither moved nor asked to wait, so the next one would do the same.
var ErrStalled = errors.New("turn made no progress")

// Turn is how far one activity got. The next turn starts from Progress, not before ResumeAt.
type Turn[P comparable] struct {
	Progress P
	Done     bool      `json:",omitzero"`
	ResumeAt time.Time `json:",omitzero"`
}

// Stalled reports whether going on from this turn at now would only repeat it.
func (t Turn[P]) Stalled(from P, now time.Time) bool {
	return !t.Done && t.Progress == from && !t.ResumeAt.After(now)
}

// Run starts one activity after another until a Turn is done. It waits between them on a workflow timer.
func Run[P comparable](ctx workflow.Context, progress P, start func(workflow.Context, P) workflow.Future) (P, error) {
	for {
		var turn Turn[P]
		if err := start(ctx, progress).Get(ctx, &turn); err != nil {
			return progress, err
		}
		if turn.Stalled(progress, workflow.Now(ctx)) {
			return progress, ErrStalled
		}
		progress = turn.Progress
		if turn.Done {
			return progress, nil
		}
		if err := workflow.Sleep(ctx, turn.ResumeAt.Sub(workflow.Now(ctx))); err != nil {
			return progress, err
		}
	}
}
