package cleanup

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

func TestRun(t *testing.T) {
	tt := []struct {
		name             string
		workError        error
		undoError        error
		cancelAfter      time.Duration
		expectedError    string
		expectedCanceled bool
	}{
		{
			name: "work succeeds - should undo",
		},
		{
			name:          "work fails - should undo and return the failure",
			workError:     errors.New("no space"),
			expectedError: "no space",
		},
		{
			name:             "cancelled halfway - should undo whole and stay cancelled",
			cancelAfter:      time.Minute,
			expectedError:    "canceled",
			expectedCanceled: true,
		},
		{
			name:          "undo fails too - should return both failures",
			workError:     errors.New("no space"),
			undoError:     errors.New("still locked"),
			expectedError: "no space\nstill locked",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			if tc.cancelAfter > 0 {
				env.RegisterDelayedCallback(env.CancelWorkflow, tc.cancelAfter)
			}

			var runErr error
			undone := false
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				runErr = Run(ctx, func(ctx workflow.Context) error {
					if err := workflow.Sleep(ctx, time.Hour); err != nil {
						return err
					}
					return tc.workError
				}, func(ctx workflow.Context) error {
					if err := workflow.Sleep(ctx, time.Minute); err != nil {
						return err
					}
					undone = true
					return tc.undoError
				})
				return runErr
			})

			if tc.expectedError != "" {
				require.EqualError(t, runErr, tc.expectedError)
			} else {
				require.NoError(t, runErr)
			}
			assert.Equal(t, tc.expectedCanceled, temporal.IsCanceledError(env.GetWorkflowError()))
			assert.True(t, undone)
		})
	}
}
