package remotejob

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestWait(t *testing.T) {
	errDown := errors.New("api down")

	tt := []struct {
		name          string
		timeout       time.Duration
		job           *CheckStub
		expectedTook  time.Duration
		expectedError error
	}{
		{
			name:         "job ends after a while - should return once it does",
			job:          &CheckStub{Outputs: []Status{{State: Running}, {State: Running}, {State: Done}}},
			expectedTook: 6 * time.Second,
		},
		{
			name:          "job fails - should return ErrFailed with the reason",
			job:           &CheckStub{Outputs: []Status{{State: Failed, Reason: "too big"}}},
			expectedTook:  time.Second,
			expectedError: fmt.Errorf("%w: too big", ErrFailed),
		},
		{
			name:          "check fails - should return the error",
			job:           &CheckStub{Outputs: []Status{{}}, Error: errDown},
			expectedTook:  time.Second,
			expectedError: fmt.Errorf("check job: %w", errDown),
		},
		{
			name:          "state nobody set - should fail instead of waiting forever",
			job:           &CheckStub{Outputs: []Status{{}}},
			expectedTook:  time.Second,
			expectedError: errors.New("unknown job state 0"),
		},
		{
			name:          "deadline before the job ends - should return at the deadline",
			timeout:       2 * time.Second,
			job:           &CheckStub{Outputs: []Status{{State: Running}}},
			expectedTook:  2 * time.Second,
			expectedError: context.DeadlineExceeded,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if tc.timeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.timeout)
					defer cancel()
				}

				start := time.Now()
				err := Wait(ctx, tc.job.Check, func(n int) time.Duration { return time.Duration(n) * time.Second })
				if tc.expectedError != nil {
					assert.EqualError(t, err, tc.expectedError.Error())
				} else {
					assert.NoError(t, err)
				}
				assert.Equal(t, tc.expectedTook, time.Since(start))
			})
		})
	}
}

type CheckStub struct {
	Outputs []Status
	Error   error

	calls int
}

func (s *CheckStub) Check(ctx context.Context) (Status, error) {
	s.calls++
	return s.Outputs[s.calls-1], s.Error
}
