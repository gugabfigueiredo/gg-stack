package resume

import (
	"context"
	"fmt"

	"go.temporal.io/sdk/activity"
)

// Step does the next piece of work after progress, and says whether there is more.
type Step[P any] func(ctx context.Context, progress P) (next P, more bool, err error)

// Run repeats step inside an activity, going on from the last heartbeat of an earlier attempt.
func Run[P any](ctx context.Context, start P, step Step[P]) (P, error) {
	var none P
	progress := start
	if activity.HasHeartbeatDetails(ctx) {
		var last P
		if err := activity.GetHeartbeatDetails(ctx, &last); err != nil {
			return none, fmt.Errorf("read progress: %w", err)
		}
		progress = last
	}

	for {
		if err := ctx.Err(); err != nil {
			return none, err
		}
		next, more, err := step(ctx, progress)
		if err != nil {
			return none, err
		}
		if !more {
			return next, nil
		}
		progress = next
		activity.RecordHeartbeat(ctx, progress)
	}
}
