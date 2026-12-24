package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRun(t *testing.T) {
	errDown := errors.New("server down")
	hourly, daily := time.Hour, 24*time.Hour

	tt := []struct {
		name           string
		live           *LiveFake
		declared       map[string]time.Duration
		expectedOutput Report
		expectedLive   map[string]time.Duration
		expectedError  error
	}{
		{
			name:     "one missing, one changed, one the same - should touch only the first two",
			live:     &LiveFake{Running: map[string]time.Duration{"b": hourly, "c": daily}},
			declared: map[string]time.Duration{"a": daily, "b": daily, "c": daily},
			expectedOutput: Report{
				Created:   []string{"a"},
				Updated:   []string{"b"},
				Unchanged: []string{"c"},
			},
			expectedLive: map[string]time.Duration{"a": daily, "b": daily, "c": daily},
		},
		{
			name:     "running without being declared - should report it and leave it alone",
			live:     &LiveFake{Running: map[string]time.Duration{"a": daily, "old": hourly}},
			declared: map[string]time.Duration{"a": daily},
			expectedOutput: Report{
				Unchanged:  []string{"a"},
				Undeclared: []string{"old"},
			},
			expectedLive: map[string]time.Duration{"a": daily, "old": hourly},
		},
		{
			name: "each kind of call fails once - should still settle the others and return every failure",
			live: &LiveFake{
				Running:     map[string]time.Duration{"b": hourly, "c": hourly, "d": hourly},
				GetError:    map[string]error{"c": errDown},
				CreateError: map[string]error{"a": errDown},
				UpdateError: map[string]error{"b": errDown},
			},
			declared:       map[string]time.Duration{"a": daily, "b": daily, "c": daily, "d": daily},
			expectedOutput: Report{Updated: []string{"d"}},
			expectedLive:   map[string]time.Duration{"b": hourly, "c": hourly, "d": daily},
			expectedError: errors.Join(
				fmt.Errorf("reconcile a: create: %w", errDown),
				fmt.Errorf("reconcile b: update: %w", errDown),
				fmt.Errorf("reconcile c: read: %w", errDown),
			),
		},
		{
			name:           "live ones can't be listed - should settle the declared and return the error",
			live:           &LiveFake{Running: map[string]time.Duration{}, NamesError: errDown},
			declared:       map[string]time.Duration{"a": daily},
			expectedOutput: Report{Created: []string{"a"}},
			expectedLive:   map[string]time.Duration{"a": daily},
			expectedError:  fmt.Errorf("list what is live: %w", errDown),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Run(context.Background(), tc.live, tc.declared)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedLive, tc.live.Running)
		})
	}
}

type LiveFake struct {
	Running     map[string]time.Duration
	NamesError  error
	GetError    map[string]error
	CreateError map[string]error
	UpdateError map[string]error
}

func (f *LiveFake) Names(ctx context.Context) ([]string, error) {
	if f.NamesError != nil {
		return nil, f.NamesError
	}
	return slices.Sorted(maps.Keys(f.Running)), nil
}

func (f *LiveFake) Get(ctx context.Context, name string) (time.Duration, error) {
	if err := f.GetError[name]; err != nil {
		return 0, err
	}
	every, ok := f.Running[name]
	if !ok {
		return 0, ErrMissing
	}
	return every, nil
}

func (f *LiveFake) Create(ctx context.Context, name string, declared time.Duration) error {
	return f.set(name, declared, f.CreateError[name])
}

func (f *LiveFake) Update(ctx context.Context, name string, declared time.Duration) error {
	return f.set(name, declared, f.UpdateError[name])
}

func (f *LiveFake) set(name string, declared time.Duration, err error) error {
	if err == nil {
		f.Running[name] = declared
	}
	return err
}
