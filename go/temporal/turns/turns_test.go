package turns

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

var startTime = time.Date(2026, time.March, 2, 8, 0, 0, 0, time.UTC)

type runResult struct {
	Progress  int
	Took      time.Duration
	Err       string
	Cancelled bool
}

func TestRun(t *testing.T) {
	tt := []struct {
		name               string
		turns              map[int]Turn[int]
		turnErrors         map[int]error
		cancelAfter        time.Duration
		expectedOutput     runResult
		expectedCalledWith []int
	}{
		{
			name:               "done in one turn - should return its progress",
			turns:              map[int]Turn[int]{0: {Progress: 5, Done: true}},
			expectedOutput:     runResult{Progress: 5},
			expectedCalledWith: []int{0},
		},
		{
			name: "asked to come back later - should wait and go on from there",
			turns: map[int]Turn[int]{
				0: {Progress: 2, ResumeAt: startTime.Add(6 * time.Hour)},
				2: {Progress: 5, Done: true},
			},
			expectedOutput:     runResult{Progress: 5, Took: 6 * time.Hour},
			expectedCalledWith: []int{0, 2},
		},
		{
			name: "more to do and no wait - should take the next turn at once",
			turns: map[int]Turn[int]{
				0: {Progress: 2},
				2: {Progress: 5, Done: true},
			},
			expectedOutput:     runResult{Progress: 5},
			expectedCalledWith: []int{0, 2},
		},
		{
			name:               "no progress and no wait - should fail instead of repeating the turn forever",
			turns:              map[int]Turn[int]{0: {}},
			expectedOutput:     runResult{Err: "turn made no progress"},
			expectedCalledWith: []int{0},
		},
		{
			name:               "a turn fails - should return its error with the progress before it",
			turns:              map[int]Turn[int]{0: {Progress: 2}},
			turnErrors:         map[int]error{2: errors.New("no such folder")},
			expectedOutput:     runResult{Progress: 2, Err: "no such folder"},
			expectedCalledWith: []int{0, 2},
		},
		{
			name:               "cancelled during a wait - should stop there with the progress so far",
			turns:              map[int]Turn[int]{0: {Progress: 2, ResumeAt: startTime.Add(6 * time.Hour)}},
			cancelAfter:        time.Hour,
			expectedOutput:     runResult{Progress: 2, Took: time.Hour, Err: "canceled", Cancelled: true},
			expectedCalledWith: []int{0},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var calledWith []int
			takeTurn := func(_ context.Context, progress int) (Turn[int], error) {
				calledWith = append(calledWith, progress)
				return tc.turns[progress], tc.turnErrors[progress]
			}

			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartTime(startTime)
			env.RegisterActivity(takeTurn)
			if tc.cancelAfter > 0 {
				env.RegisterDelayedCallback(env.CancelWorkflow, tc.cancelAfter)
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) (runResult, error) {
				ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
					StartToCloseTimeout: time.Minute,
					RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
				})
				progress, err := Run(ctx, 0, func(ctx workflow.Context, progress int) workflow.Future {
					return workflow.ExecuteActivity(ctx, takeTurn, progress)
				})
				result := runResult{Progress: progress, Took: workflow.Now(ctx).Sub(startTime).Truncate(time.Minute)}
				if err != nil {
					result.Err = err.Error()
					result.Cancelled = temporal.IsCanceledError(err)
				}
				if cause, ok := errors.AsType[*temporal.ApplicationError](err); ok {
					result.Err = cause.Message()
				}
				return result, nil
			})

			require.NoError(t, env.GetWorkflowError())
			var output runResult
			require.NoError(t, env.GetWorkflowResult(&output))
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, calledWith)
		})
	}
}
