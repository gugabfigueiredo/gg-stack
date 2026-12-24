package fanout

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

type job struct {
	Name     string
	Takes    time.Duration
	GivesWay bool
	Then     []job
}

type event struct {
	At   time.Duration
	What string
}

func TestGroup_Wait(t *testing.T) {
	tt := []struct {
		name           string
		limit          int
		jobs           []job
		expectedOutput []event
	}{
		{
			name:           "nothing queued - should return at once",
			limit:          1,
			expectedOutput: []event{{What: "waited"}},
		},
		{
			name:  "more jobs than slots - should start the next one when a slot is free, in order",
			limit: 2,
			jobs:  []job{{Name: "a", Takes: 3 * time.Second}, {Name: "b", Takes: time.Second}, {Name: "c", Takes: time.Second}},
			expectedOutput: []event{
				{What: "a starts"}, {What: "b starts"},
				{At: time.Second, What: "b done"}, {At: time.Second, What: "c starts"},
				{At: 2 * time.Second, What: "c done"},
				{At: 3 * time.Second, What: "a done"},
				{At: 3 * time.Second, What: "waited"},
			},
		},
		{
			name:  "a job queues another when done - should wait for that one too, behind those already queued",
			limit: 1,
			jobs:  []job{{Name: "a", Takes: time.Second, Then: []job{{Name: "a2", Takes: time.Second}}}, {Name: "b", Takes: time.Second}},
			expectedOutput: []event{
				{What: "a starts"},
				{At: time.Second, What: "a done"}, {At: time.Second, What: "b starts"},
				{At: 2 * time.Second, What: "b done"}, {At: 2 * time.Second, What: "a2 starts"},
				{At: 3 * time.Second, What: "a2 done"},
				{At: 3 * time.Second, What: "waited"},
			},
		},
		{
			name:  "a job gives its turn away - should start the next one in its place",
			limit: 1,
			jobs:  []job{{Name: "a", GivesWay: true}, {Name: "b", Takes: time.Second}},
			expectedOutput: []event{
				{What: "a gives way"}, {What: "b starts"},
				{At: time.Second, What: "b done"},
				{At: time.Second, What: "waited"},
			},
		},
		{
			name:  "no limit given - should run one at a time",
			limit: 0,
			jobs:  []job{{Name: "a", Takes: time.Second}, {Name: "b", Takes: time.Second}},
			expectedOutput: []event{
				{What: "a starts"},
				{At: time.Second, What: "a done"}, {At: time.Second, What: "b starts"},
				{At: 2 * time.Second, What: "b done"},
				{At: 2 * time.Second, What: "waited"},
			},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.RegisterWorkflow(JobsWorkflow)
			env.ExecuteWorkflow(JobsWorkflow, tc.limit, tc.jobs)

			var output []event
			assert.NoError(t, env.GetWorkflowResult(&output))
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func JobsWorkflow(ctx workflow.Context, limit int, jobs []job) ([]event, error) {
	var events []event
	started := workflow.Now(ctx)
	record := func(what string) {
		events = append(events, event{At: workflow.Now(ctx).Sub(started), What: what})
	}

	group := NewGroup(ctx, limit)
	var queue func(j job)
	queue = func(j job) {
		group.Queue(func() workflow.Future {
			if j.GivesWay {
				record(j.Name + " gives way")
				return nil
			}
			record(j.Name + " starts")
			return workflow.NewTimer(ctx, j.Takes)
		}, func(workflow.Future) {
			record(j.Name + " done")
			for _, next := range j.Then {
				queue(next)
			}
		})
	}
	for _, j := range jobs {
		queue(j)
	}
	group.Wait(ctx)
	record("waited")
	return events, nil
}
