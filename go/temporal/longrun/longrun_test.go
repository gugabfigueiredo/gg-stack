package longrun

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/turns"
)

var startTime = time.Date(2026, time.March, 2, 8, 0, 0, 0, time.UTC)

type step struct {
	Name string
	From int
}

type runResult struct {
	Tasks      []Task[int]
	Unfinished bool
	Took       time.Duration
	Cancelled  bool
}

func TestRun(t *testing.T) {
	tomorrow := startTime.Add(24 * time.Hour)

	tt := []struct {
		name               string
		tasks              []Task[int]
		turns              map[step]turns.Turn[int]
		turnErrors         map[step]error
		cancelAfter        time.Duration
		historyTooLong     bool
		expectedOutput     runResult
		expectedCalledWith []step
	}{
		{
			name:  "two tasks, one slot - should alternate their turns until both are done",
			tasks: []Task[int]{{Name: "a"}, {Name: "b"}},
			turns: map[step]turns.Turn[int]{
				{"a", 0}: {Progress: 1},
				{"a", 1}: {Progress: 2, Done: true},
				{"b", 0}: {Progress: 1, Done: true},
			},
			expectedOutput:     runResult{Tasks: []Task[int]{{Name: "a", Progress: 2, Done: true}, {Name: "b", Progress: 1, Done: true}}},
			expectedCalledWith: []step{{"a", 0}, {"b", 0}, {"a", 1}},
		},
		{
			name:  "a task waits - should let the others go on meanwhile",
			tasks: []Task[int]{{Name: "a"}, {Name: "b"}},
			turns: map[step]turns.Turn[int]{
				{"a", 0}: {Progress: 1, ResumeAt: startTime.Add(time.Hour)},
				{"a", 1}: {Progress: 2, Done: true},
				{"b", 0}: {Progress: 1, Done: true},
			},
			expectedOutput: runResult{
				Tasks: []Task[int]{{Name: "a", Progress: 2, Done: true}, {Name: "b", Progress: 1, Done: true}},
				Took:  time.Hour,
			},
			expectedCalledWith: []step{{"a", 0}, {"b", 0}, {"a", 1}},
		},
		{
			name:  "a wait goes past the checkpoint - should stop there with the wait still to serve",
			tasks: []Task[int]{{Name: "a"}},
			turns: map[step]turns.Turn[int]{{"a", 0}: {Progress: 1, ResumeAt: tomorrow}},
			expectedOutput: runResult{
				Tasks:      []Task[int]{{Name: "a", Progress: 1, ResumeAt: tomorrow}},
				Unfinished: true,
				Took:       12 * time.Hour,
			},
			expectedCalledWith: []step{{"a", 0}},
		},
		{
			name:  "goes on from an earlier run - should skip what is finished and start from the progress",
			tasks: []Task[int]{{Name: "a", Progress: 2, Done: true}, {Name: "b", Failed: "gone"}, {Name: "c", Progress: 1}},
			turns: map[step]turns.Turn[int]{{"c", 1}: {Progress: 2, Done: true}},
			expectedOutput: runResult{Tasks: []Task[int]{
				{Name: "a", Progress: 2, Done: true}, {Name: "b", Failed: "gone"}, {Name: "c", Progress: 2, Done: true},
			}},
			expectedCalledWith: []step{{"c", 1}},
		},
		{
			name:       "one fails, one stands still - should say why and finish the third",
			tasks:      []Task[int]{{Name: "a"}, {Name: "b"}, {Name: "c"}},
			turns:      map[step]turns.Turn[int]{{"c", 0}: {Progress: 1, Done: true}},
			turnErrors: map[step]error{{"a", 0}: errors.New("no such folder")},
			expectedOutput: runResult{Tasks: []Task[int]{
				{Name: "a", Failed: "no such folder"}, {Name: "b", Failed: "turn made no progress"}, {Name: "c", Progress: 1, Done: true},
			}},
			expectedCalledWith: []step{{"a", 0}, {"b", 0}, {"c", 0}},
		},
		{
			name:        "cancelled during a wait - should return how far it got and start nothing",
			tasks:       []Task[int]{{Name: "a"}},
			turns:       map[step]turns.Turn[int]{{"a", 0}: {Progress: 1, ResumeAt: startTime.Add(2 * time.Hour)}},
			cancelAfter: time.Hour,
			expectedOutput: runResult{
				Tasks:      []Task[int]{{Name: "a", Progress: 1, ResumeAt: startTime.Add(2 * time.Hour)}},
				Unfinished: true,
				Took:       time.Hour,
				Cancelled:  true,
			},
			expectedCalledWith: []step{{"a", 0}},
		},
		{
			name:       "a turn takes too long - should say so and finish the other",
			tasks:      []Task[int]{{Name: "a"}, {Name: "b"}},
			turns:      map[step]turns.Turn[int]{{"b", 0}: {Progress: 1, Done: true}},
			turnErrors: map[step]error{{"a", 0}: temporal.NewTimeoutError(enums.TIMEOUT_TYPE_START_TO_CLOSE, nil)},
			expectedOutput: runResult{Tasks: []Task[int]{
				{Name: "a", Failed: "Test timeout (type: StartToClose)"}, {Name: "b", Progress: 1, Done: true},
			}},
			expectedCalledWith: []step{{"a", 0}, {"b", 0}},
		},
		{
			name:       "a turn fails without a message - should still count as failed and finish the other",
			tasks:      []Task[int]{{Name: "a"}, {Name: "b"}},
			turns:      map[step]turns.Turn[int]{{"b", 0}: {Progress: 1, Done: true}},
			turnErrors: map[step]error{{"a", 0}: errors.New("")},
			expectedOutput: runResult{Tasks: []Task[int]{
				{Name: "a", Failed: "turn failed without a message"}, {Name: "b", Progress: 1, Done: true},
			}},
			expectedCalledWith: []step{{"a", 0}, {"b", 0}},
		},
		{
			name:               "history too long already - should start nothing and leave it to the next run",
			tasks:              []Task[int]{{Name: "a", Progress: 1}},
			historyTooLong:     true,
			expectedOutput:     runResult{Tasks: []Task[int]{{Name: "a", Progress: 1}}, Unfinished: true},
			expectedCalledWith: nil,
		},
		{
			name:           "no tasks - should be finished at once",
			expectedOutput: runResult{},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var calledWith []step
			takeTurn := func(_ context.Context, s step) (turns.Turn[int], error) {
				calledWith = append(calledWith, s)
				return tc.turns[s], tc.turnErrors[s]
			}

			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartTime(startTime)
			env.SetContinueAsNewSuggested(tc.historyTooLong)
			env.RegisterActivity(takeTurn)
			if tc.cancelAfter > 0 {
				env.RegisterDelayedCallback(env.CancelWorkflow, tc.cancelAfter)
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) (runResult, error) {
				activityCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
					StartToCloseTimeout: time.Minute,
					RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
				})
				tasks, err := Run(activityCtx, tc.tasks, Options{Limit: 1}, func(ctx workflow.Context, task Task[int]) workflow.Future {
					return workflow.ExecuteActivity(ctx, takeTurn, step{Name: task.Name, From: task.Progress})
				})
				return runResult{
					Tasks:      tasks,
					Unfinished: Unfinished(tasks),
					Took:       workflow.Now(ctx).Sub(startTime).Truncate(time.Minute),
					Cancelled:  temporal.IsCanceledError(err),
				}, nil
			})

			require.NoError(t, env.GetWorkflowError())
			var output runResult
			require.NoError(t, env.GetWorkflowResult(&output))
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, calledWith)
		})
	}
}

func TestRun_UnreadableTurn(t *testing.T) {
	notATurn := func(context.Context) (string, error) { return "finished", nil }

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivity(notATurn)
	env.ExecuteWorkflow(func(ctx workflow.Context) ([]Task[int], error) {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})
		return Run(ctx, []Task[int]{{Name: "a", Progress: 1}}, Options{Limit: 1}, func(ctx workflow.Context, _ Task[int]) workflow.Future {
			return workflow.ExecuteActivity(ctx, notATurn)
		})
	})

	require.NoError(t, env.GetWorkflowError())
	var output []Task[int]
	require.NoError(t, env.GetWorkflowResult(&output))
	assert.Equal(t, []Task[int]{{
		Name:     "a",
		Progress: 1,
		Failed:   "payload item 0: unable to decode: json: cannot unmarshal string into Go value of type turns.Turn[int]",
	}}, output)
}
