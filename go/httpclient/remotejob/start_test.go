package remotejob

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStarter_Start(t *testing.T) {
	errDown := errors.New("api down")
	upTo := func(tries int) func(int, Status) bool {
		return func(try int, failed Status) bool { return try < tries && failed.Reason == "busy" }
	}

	tt := []struct {
		name            string
		jobs            *JobsFake
		again           func(int, Status) bool
		matches         func(Status) bool
		expectedOutput  string
		expectedStarted []string
		expectedError   error
	}{
		{
			name:            "nothing started yet - should start it",
			jobs:            &JobsFake{},
			expectedOutput:  "copy-1",
			expectedStarted: []string{"copy-1"},
		},
		{
			name:           "still running from an earlier call - should return that one",
			jobs:           &JobsFake{Jobs: map[string]Status{"copy-1": {State: Running}}},
			expectedOutput: "copy-1",
		},
		{
			name:           "done by an earlier call - should return that one",
			jobs:           &JobsFake{Jobs: map[string]Status{"copy-1": {State: Done}}},
			expectedOutput: "copy-1",
		},
		{
			name:            "failed for a passing reason - should start the next one",
			jobs:            &JobsFake{Jobs: map[string]Status{"copy-1": {State: Failed, Reason: "busy"}}},
			again:           upTo(3),
			expectedOutput:  "copy-2",
			expectedStarted: []string{"copy-2"},
		},
		{
			name: "second one still running - should return it instead of starting a third",
			jobs: &JobsFake{Jobs: map[string]Status{
				"copy-1": {State: Failed, Reason: "busy"},
				"copy-2": {State: Running},
			}},
			again:          upTo(3),
			expectedOutput: "copy-2",
		},
		{
			name: "failed as often as allowed - should return ErrFailed",
			jobs: &JobsFake{Jobs: map[string]Status{
				"copy-1": {State: Failed, Reason: "busy"},
				"copy-2": {State: Failed, Reason: "busy"},
			}},
			again:         upTo(2),
			expectedError: fmt.Errorf("job copy-2: %w: busy", ErrFailed),
		},
		{
			name:          "failed for good - should return ErrFailed",
			jobs:          &JobsFake{Jobs: map[string]Status{"copy-1": {State: Failed, Reason: "bad input"}}},
			again:         upTo(3),
			expectedError: fmt.Errorf("job copy-1: %w: bad input", ErrFailed),
		},
		{
			name:          "failed and nobody decides about it - should return ErrFailed",
			jobs:          &JobsFake{Jobs: map[string]Status{"copy-1": {State: Failed, Reason: "busy"}}},
			expectedError: fmt.Errorf("job copy-1: %w: busy", ErrFailed),
		},
		{
			name:          "existing job can't be checked - should return the error and start nothing",
			jobs:          &JobsFake{Jobs: map[string]Status{"copy-1": {State: Running}}, CheckError: errDown},
			again:         upTo(3),
			expectedError: fmt.Errorf("check job copy-1: %w", errDown),
		},
		{
			name:          "state nobody set - should return an error and start nothing",
			jobs:          &JobsFake{Jobs: map[string]Status{"copy-1": {}}},
			again:         upTo(3),
			expectedError: errors.New("job copy-1: unknown state 0"),
		},
		{
			name:           "existing job matches our work - should return that one",
			jobs:           &JobsFake{Jobs: map[string]Status{"copy-1": {State: Running, Reason: "ours"}}},
			matches:        func(st Status) bool { return st.Reason == "ours" },
			expectedOutput: "copy-1",
		},
		{
			name:          "existing job belongs to someone else - should return ErrIDCollision and start nothing",
			jobs:          &JobsFake{Jobs: map[string]Status{"copy-1": {State: Done, Reason: "other"}}},
			matches:       func(st Status) bool { return st.Reason == "ours" },
			expectedError: fmt.Errorf("job copy-1: %w", ErrIDCollision),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			starter := Starter{Submit: tc.jobs.Submit, Check: tc.jobs.Check, Again: tc.again, Matches: tc.matches}
			output, err := starter.Start(context.Background(), "copy")
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedStarted, tc.jobs.Started)
		})
	}
}

func TestStarter_Start_AnswerLost(t *testing.T) {
	errLost := errors.New("connection reset")
	jobs := &JobsFake{LoseAnswer: errLost}
	starter := Starter{Submit: jobs.Submit, Check: jobs.Check}

	_, err := starter.Start(context.Background(), "copy")
	assert.EqualError(t, err, fmt.Errorf("submit job copy-1: %w", errLost).Error())

	output, err := starter.Start(context.Background(), "copy")
	assert.NoError(t, err)
	assert.Equal(t, "copy-1", output)
	assert.Equal(t, []string{"copy-1"}, jobs.Started)
}

type JobsFake struct {
	Jobs       map[string]Status
	LoseAnswer error
	CheckError error
	Started    []string
}

func (f *JobsFake) Submit(ctx context.Context, id string) error {
	if _, ok := f.Jobs[id]; ok {
		return fmt.Errorf("status 409: %w", ErrExists)
	}
	if f.Jobs == nil {
		f.Jobs = map[string]Status{}
	}
	f.Jobs[id] = Status{State: Running}
	f.Started = append(f.Started, id)
	return f.LoseAnswer
}

func (f *JobsFake) Check(ctx context.Context, id string) (Status, error) {
	return f.Jobs[id], f.CheckError
}
