package lastknown

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

var errDown = errors.New("source down")

func TestValue_Get(t *testing.T) {
	start := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

	tt := []struct {
		name            string
		source          *SourceStub
		age             time.Duration
		maxAge          time.Duration
		expectedOutput  Entry[string]
		expectedFetches int
		expectedError   error
	}{
		{
			name:            "still fresh - should not ask the source",
			source:          &SourceStub{Values: []string{"one"}},
			age:             time.Minute - 1,
			expectedOutput:  Entry[string]{Value: "one", FetchedAt: start},
			expectedFetches: 1,
		},
		{
			name:            "no longer fresh - should return the new value",
			source:          &SourceStub{Values: []string{"one", "two"}},
			age:             time.Minute,
			expectedOutput:  Entry[string]{Value: "two", FetchedAt: start.Add(time.Minute)},
			expectedFetches: 2,
		},
		{
			name:            "refresh fails - should return the old value, its age and what failed",
			source:          &SourceStub{Values: []string{"one"}, Errors: []error{nil, errDown}},
			age:             time.Hour,
			expectedOutput:  Entry[string]{Value: "one", FetchedAt: start, RefreshError: errDown},
			expectedFetches: 2,
		},
		{
			name:            "refresh fails at the maximum age - should still return the old value",
			source:          &SourceStub{Values: []string{"one"}, Errors: []error{nil, errDown}},
			age:             time.Hour,
			maxAge:          time.Hour,
			expectedOutput:  Entry[string]{Value: "one", FetchedAt: start, RefreshError: errDown},
			expectedFetches: 2,
		},
		{
			name:            "refresh fails past the maximum age - should return the error and no value",
			source:          &SourceStub{Values: []string{"one"}, Errors: []error{nil, errDown}},
			age:             time.Hour + 1,
			maxAge:          time.Hour,
			expectedFetches: 2,
			expectedError:   errDown,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			now := start
			value := New(tc.source.Fetch, Options{
				FreshFor: time.Minute,
				MaxAge:   tc.maxAge,
				Now:      func() time.Time { return now },
			})
			_, err := value.Get(context.Background())
			assert.NoError(t, err)

			now = start.Add(tc.age)
			output, err := value.Get(context.Background())
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedFetches, tc.source.Fetches)
		})
	}
}

func TestValue_Get_NothingKnownYet(t *testing.T) {
	source := &SourceStub{Values: []string{"", "one"}, Errors: []error{errDown}}
	value := New(source.Fetch, Options{})

	output, err := value.Get(context.Background())
	assert.EqualError(t, err, errDown.Error())
	assert.Empty(t, output)

	output, err = value.Get(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, "one", output.Value)
}

func TestValue_Get_SourceComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &SourceStub{Values: []string{"one", "", "three"}, Errors: []error{nil, errDown}}
		value := New(source.Fetch, Options{FreshFor: time.Minute})
		for _, expected := range []string{"one", "one", "three"} {
			output, err := value.Get(t.Context())
			assert.NoError(t, err)
			assert.Equal(t, expected, output.Value)
			time.Sleep(time.Minute)
		}
	})
}

func TestValue_Get_Pause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		source := &SourceStub{Values: []string{"one", "", "", "four"}, Errors: []error{nil, errDown, errDown}}
		value := New(source.Fetch, Options{FreshFor: time.Minute, Pause: 10 * time.Second})
		old := Entry[string]{Value: "one", FetchedAt: start, RefreshError: errDown}

		for _, step := range []struct {
			after           time.Duration
			expectedOutput  Entry[string]
			expectedFetches int
		}{
			{after: 0, expectedOutput: Entry[string]{Value: "one", FetchedAt: start}, expectedFetches: 1},
			{after: 60 * time.Second, expectedOutput: old, expectedFetches: 2},
			{after: 70*time.Second - 1, expectedOutput: old, expectedFetches: 2},
			{after: 70 * time.Second, expectedOutput: old, expectedFetches: 3},
			{after: 80 * time.Second, expectedOutput: Entry[string]{Value: "four", FetchedAt: start.Add(80 * time.Second)}, expectedFetches: 4},
			{after: 81 * time.Second, expectedOutput: Entry[string]{Value: "four", FetchedAt: start.Add(80 * time.Second)}, expectedFetches: 4},
		} {
			time.Sleep(time.Until(start.Add(step.after)))
			output, err := value.Get(t.Context())
			assert.NoError(t, err, step.after)
			assert.Equal(t, step.expectedOutput, output, step.after)
			assert.Equal(t, step.expectedFetches, source.Fetches, step.after)
		}
	})
}

func TestValue_Get_PauseServesNothingTooOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &SourceStub{Values: []string{"one"}, Errors: []error{nil, errDown, errDown}}
		value := New(source.Fetch, Options{FreshFor: time.Minute, MaxAge: 65 * time.Second, Pause: time.Hour})
		_, err := value.Get(t.Context())
		assert.NoError(t, err)
		time.Sleep(time.Minute)
		_, err = value.Get(t.Context())
		assert.NoError(t, err)

		time.Sleep(6 * time.Second)
		output, err := value.Get(t.Context())
		assert.EqualError(t, err, errDown.Error())
		assert.Empty(t, output)
		assert.Equal(t, 3, source.Fetches)
	})
}

func TestValue_Get_SuccessEndsThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &SourceStub{Values: []string{"one", "", "three", "four"}, Errors: []error{nil, errDown}}
		value := New(source.Fetch, Options{FreshFor: time.Minute, MaxAge: 90 * time.Second, Pause: time.Hour})
		for _, expected := range []string{"one", "one", "three", "four"} {
			output, err := value.Get(t.Context())
			assert.NoError(t, err)
			assert.Equal(t, expected, output.Value)
			time.Sleep(time.Minute)
		}
	})
}

func TestValue_Get_ManyAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &SourceStub{Values: []string{"one"}, Takes: time.Second}
		value := New(source.Fetch, Options{})

		leaving, leave := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer leave()
		var wg sync.WaitGroup
		wg.Go(func() {
			output, err := value.Get(leaving)
			assert.EqualError(t, err, context.DeadlineExceeded.Error())
			assert.Empty(t, output)
		})
		synctest.Wait()
		for range 5 {
			wg.Go(func() {
				output, err := value.Get(t.Context())
				assert.NoError(t, err)
				assert.Equal(t, "one", output.Value)
			})
		}
		wg.Wait()
		assert.Equal(t, 1, source.Fetches)
	})
}

func TestValue_Get_SourceNeverAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := &SourceStub{Takes: time.Hour}
		start := time.Now()
		output, err := New(source.Fetch, Options{}).Get(t.Context())
		assert.EqualError(t, err, context.DeadlineExceeded.Error())
		assert.Empty(t, output)
		assert.Equal(t, defaultRefreshTimeout, time.Since(start))
	})
}

type SourceStub struct {
	Values  []string
	Errors  []error
	Takes   time.Duration
	Fetches int
}

func (s *SourceStub) Fetch(ctx context.Context) (string, error) {
	try := s.Fetches
	s.Fetches++
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(s.Takes):
	}
	if try < len(s.Errors) && s.Errors[try] != nil {
		return "", s.Errors[try]
	}
	return s.Values[try], nil
}
