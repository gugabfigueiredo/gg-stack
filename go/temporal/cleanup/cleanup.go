package cleanup

import (
	"errors"

	"go.temporal.io/sdk/workflow"
)

// Run does the work and then the undo, which also runs when the work failed or the workflow was cancelled.
func Run(ctx workflow.Context, work, undo func(workflow.Context) error) error {
	workErr := work(ctx)

	free, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	if err := undo(free); err != nil {
		return errors.Join(workErr, err)
	}
	return workErr
}
