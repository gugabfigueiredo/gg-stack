package stopping

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

type stopResult struct {
	Reason    string
	Took      time.Duration
	Cancelled bool
	OuterErr  bool
	Counted   []bool
}

func TestStopper_Stop(t *testing.T) {
	tt := []struct {
		name           string
		reasons        []string
		expectedOutput stopResult
	}{
		{
			name:           "nothing goes wrong - should let the work finish",
			expectedOutput: stopResult{Took: time.Hour},
		},
		{
			name:           "one reason to stop - should cancel the work and nothing around it",
			reasons:        []string{"disk full"},
			expectedOutput: stopResult{Reason: "disk full", Took: time.Minute, Cancelled: true, Counted: []bool{true}},
		},
		{
			name:           "several reasons - should keep the first",
			reasons:        []string{"disk full", "disk still full"},
			expectedOutput: stopResult{Reason: "disk full", Took: time.Minute, Cancelled: true, Counted: []bool{true, false}},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.ExecuteWorkflow(func(ctx workflow.Context) (stopResult, error) {
				var result stopResult
				started := workflow.Now(ctx)
				stopper := New(ctx)
				work := workflow.NewTimer(stopper.Context(), time.Hour)
				if len(tc.reasons) > 0 {
					if err := workflow.Sleep(ctx, time.Minute); err != nil {
						return result, err
					}
				}
				for _, reason := range tc.reasons {
					result.Counted = append(result.Counted, stopper.Stop(reason))
				}
				result.Cancelled = work.Get(ctx, nil) != nil
				result.Took = workflow.Now(ctx).Sub(started)
				result.Reason = stopper.Reason()
				result.OuterErr = ctx.Err() != nil
				return result, nil
			})

			require.NoError(t, env.GetWorkflowError())
			var output stopResult
			require.NoError(t, env.GetWorkflowResult(&output))
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}
