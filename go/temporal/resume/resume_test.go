package resume

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
)

func TestRun(t *testing.T) {
	tt := []struct {
		name               string
		heartbeat          any
		failAt             int
		cancelAt           int
		expectedOutput     int
		expectedError      string
		expectedCalledWith []int
		expectedRecorded   []int
	}{
		{
			name:               "first attempt - should start from the input",
			expectedOutput:     3,
			expectedCalledWith: []int{0, 1, 2},
			expectedRecorded:   []int{1},
		},
		{
			name:               "earlier attempt got halfway - should go on from its heartbeat",
			heartbeat:          2,
			expectedOutput:     3,
			expectedCalledWith: []int{2},
		},
		{
			name:               "a step fails - should return the error, record nothing for it and start no other",
			heartbeat:          1,
			failAt:             1,
			expectedError:      "step failed",
			expectedCalledWith: []int{1},
		},
		{
			name:               "cancelled during a step - should start no other",
			cancelAt:           1,
			expectedError:      "canceled",
			expectedCalledWith: []int{0, 1},
			expectedRecorded:   []int{1, 2},
		},
		{
			name:          "unreadable heartbeat - should fail rather than start over",
			heartbeat:     "two",
			expectedError: "read progress: payload item 0: unable to decode: json: cannot unmarshal string into Go value of type int",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var calledWith []int
			countToThree := func(ctx context.Context) (int, error) {
				ctx, cancel := context.WithCancel(ctx)
				defer cancel()
				return Run(ctx, 0, func(_ context.Context, progress int) (int, bool, error) {
					calledWith = append(calledWith, progress)
					if tc.failAt > 0 && progress == tc.failAt {
						return progress + 1, progress < 2, errors.New("step failed")
					}
					if tc.cancelAt > 0 && progress == tc.cancelAt {
						cancel()
					}
					return progress + 1, progress < 2, nil
				})
			}

			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestActivityEnvironment()
			env.RegisterActivity(countToThree)
			var recorded []int
			env.SetOnActivityHeartbeatListener(func(_ *activity.Info, details converter.EncodedValues) {
				var progress int
				require.NoError(t, details.Get(&progress))
				recorded = append(recorded, progress)
			})
			if tc.heartbeat != nil {
				env.SetHeartbeatDetails(tc.heartbeat)
			}

			var output int
			encoded, err := env.ExecuteActivity(countToThree)
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
				require.NoError(t, encoded.Get(&output))
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, calledWith)
			assert.Equal(t, tc.expectedRecorded, recorded)
		})
	}
}
