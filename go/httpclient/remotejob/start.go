package remotejob

import (
	"context"
	"errors"
	"fmt"
)

// ErrExists means the API already has a job with this id.
var ErrExists = errors.New("remote job exists")
var ErrIDCollision = errors.New("remote job belongs to different work")
var ErrOutcomeUnknown = errors.New("remote job retention window expired")

// Starter starts a job on an API that lets the caller choose its id and turns down one it knows.
// Again decides whether a job that failed on that try gets another; Matches checks that a taken id is ours.
type Starter struct {
	Submit  func(ctx context.Context, id string) error
	Check   func(ctx context.Context, id string) (Status, error)
	Again   func(try int, failed Status) bool
	Matches func(existing Status) bool
}

// Start returns the id of the one job that does operation, which may have been running or done already.
// Operation names the work and never the attempt, so that calling Start again finds the same job.
func (s Starter) Start(ctx context.Context, operation string) (string, error) {
	for try := 1; ; try++ {
		id := fmt.Sprintf("%s-%d", operation, try)
		err := s.Submit(ctx, id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, ErrExists) {
			return "", fmt.Errorf("submit job %s: %w", id, err)
		}

		status, err := s.Check(ctx, id)
		if err != nil {
			// WHY: not knowing how the job is doing doesn't mean it failed, and a new id could run the work twice.
			return "", fmt.Errorf("check job %s: %w", id, err)
		}
		switch status.State {
		case Running, Done:
			if s.Matches != nil && !s.Matches(status) {
				return "", fmt.Errorf("job %s: %w", id, ErrIDCollision)
			}
			return id, nil
		case Failed:
			if s.Again == nil || !s.Again(try, status) {
				return "", fmt.Errorf("job %s: %w: %s", id, ErrFailed, status.Reason)
			}
		default:
			return "", fmt.Errorf("job %s: unknown state %d", id, status.State)
		}
	}
}
