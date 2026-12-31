package progress

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	batches := map[int]Batch[string, int]{
		0: {Items: []string{"a", "b"}, Next: 2},
		2: {Items: []string{"c"}, Next: 3, Last: true},
	}

	tt := []struct {
		name            string
		store           *StoreStub
		readError       error
		applyError      error
		expectedApplied []string
		expectedSaved   []int
		expectedError   string
	}{
		{
			name:            "first run - should apply everything and save after each batch",
			store:           &StoreStub{},
			expectedApplied: []string{"a", "b", "c"},
			expectedSaved:   []int{2, 3},
		},
		{
			name:            "stopped halfway before - should go on from the saved position",
			store:           &StoreStub{LoadOutput: 2},
			expectedApplied: []string{"c"},
			expectedSaved:   []int{3},
		},
		{
			name:          "applying fails - should not move past the batch",
			store:         &StoreStub{},
			applyError:    errors.New("target down"),
			expectedError: "apply after 0: target down",
		},
		{
			name:            "saving fails - should stop, to apply the batch again next time",
			store:           &StoreStub{SaveError: errors.New("disk full")},
			expectedApplied: []string{"a", "b"},
			expectedSaved:   []int{2},
			expectedError:   "save position 2: disk full",
		},
		{
			name:          "reading fails - should save nothing",
			store:         &StoreStub{},
			readError:     errors.New("timeout"),
			expectedError: "read after 0: timeout",
		},
		{
			name:          "position unknown - should not start over",
			store:         &StoreStub{LoadError: errors.New("no connection")},
			expectedError: "load position: no connection",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var applied []string
			err := Run(t.Context(), tc.store, func(_ context.Context, position int) (Batch[string, int], error) {
				return batches[position], tc.readError
			}, func(_ context.Context, items []string) error {
				if tc.applyError == nil {
					applied = append(applied, items...)
				}
				return tc.applyError
			})

			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedApplied, applied)
			assert.Equal(t, tc.expectedSaved, tc.store.SaveCalledWith)
		})
	}
}

func TestRun_Hole(t *testing.T) {
	store := &StoreStub{}
	var applied []string
	err := Run(t.Context(), store, func(_ context.Context, position int) (Batch[string, int], error) {
		if position == 0 {
			return Batch[string, int]{Items: []string{"a"}, Next: 1}, nil
		}
		return Batch[string, int]{Items: []string{"b"}, Next: 2, Last: true}, nil
	}, func(_ context.Context, items []string) error {
		if items[0] == "a" {
			return errors.New("a refused")
		}
		applied = append(applied, items...)
		return nil
	})

	require.EqualError(t, err, "apply after 0: a refused")
	assert.Empty(t, applied)
	assert.Empty(t, store.SaveCalledWith)
}

func TestRun_SourceGrows(t *testing.T) {
	store := &StoreStub{}
	source := []string{"a"}
	var applied []string
	err := Run(t.Context(), store, func(_ context.Context, position int) (Batch[string, int], error) {
		return Batch[string, int]{Items: source[position:], Next: len(source), Last: position > 0}, nil
	}, func(_ context.Context, items []string) error {
		applied = append(applied, items...)
		if len(source) == 1 {
			source = append(source, "b")
		}
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, applied)
	assert.Equal(t, []int{1, 2}, store.SaveCalledWith)
}

type StoreStub struct {
	Store[int]

	LoadOutput     int
	LoadError      error
	SaveError      error
	SaveCalledWith []int
}

func (s *StoreStub) Load(context.Context) (int, error) {
	return s.LoadOutput, s.LoadError
}

func (s *StoreStub) Save(_ context.Context, position int) error {
	s.SaveCalledWith = append(s.SaveCalledWith, position)
	return s.SaveError
}
