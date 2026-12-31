package decide

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdate(t *testing.T) {
	tt := []struct {
		name            string
		store           *StoreStub
		tries           int
		nextError       error
		expectedOutput  Record[int]
		expectedDecided []int
		expectedWritten []Record[int]
		expectedError   string
	}{
		{
			name:            "nobody else writes - should write the decision",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}}},
			tries:           3,
			expectedOutput:  Record[int]{Value: 11, Version: 5},
			expectedDecided: []int{10},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
		},
		{
			name:            "changed in between - should decide again on what is there now",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}, {Value: 20, Version: 5}}},
			tries:           3,
			expectedOutput:  Record[int]{Value: 21, Version: 6},
			expectedDecided: []int{10, 20},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}, {Value: 21, Version: 5}},
		},
		{
			name:            "changed at every try - should give up and say so",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}, {Value: 20, Version: 5}, {Value: 30, Version: 6}}},
			tries:           2,
			expectedDecided: []int{10, 20},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}, {Value: 21, Version: 5}},
			expectedError:   "a: changed by others in the meantime",
		},
		{
			name:            "tries not given - should try once",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}}},
			expectedOutput:  Record[int]{Value: 11, Version: 5},
			expectedDecided: []int{10},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
		},
		{
			name:            "decision is no - should write nothing",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}}},
			tries:           3,
			nextError:       errors.New("sold out"),
			expectedDecided: []int{10},
			expectedError:   "a: sold out",
		},
		{
			name:          "can't be read - should not decide",
			store:         &StoreStub{ReadError: errors.New("no connection")},
			tries:         3,
			expectedError: "read a: no connection",
		},
		{
			name:          "read gives no version, as for a missing record - should say so and not decide",
			store:         &StoreStub{Reads: []Record[int]{{}}},
			tries:         3,
			expectedError: "read a: record has no version",
		},
		{
			name:            "write without an answer - should not try again",
			store:           &StoreStub{Reads: []Record[int]{{Value: 10, Version: 4}}, WriteError: errors.New("timeout")},
			tries:           3,
			expectedDecided: []int{10},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
			expectedError:   "write a: timeout",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var decided []int
			output, err := Update(t.Context(), tc.store, "a", tc.tries, func(n int) (int, error) {
				decided = append(decided, n)
				return n + 1, tc.nextError
			})
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedDecided, decided)
			assert.Equal(t, tc.expectedWritten, tc.store.Written)
		})
	}
}

func TestKeep(t *testing.T) {
	tt := []struct {
		name            string
		store           *StoreStub
		held            Record[int]
		expectedOutput  Record[int]
		expectedWritten []Record[int]
		expectedError   string
	}{
		{
			name:            "still held - should write it and return the new version",
			store:           &StoreStub{},
			held:            Record[int]{Value: 10, Version: 4},
			expectedOutput:  Record[int]{Value: 11, Version: 5},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
		},
		{
			name:            "taken over - should say so and not try again",
			store:           &StoreStub{Reads: []Record[int]{{Value: 20, Version: 5}}},
			held:            Record[int]{Value: 10, Version: 4},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
			expectedError:   "a: somebody else has it now",
		},
		{
			name:          "never held - should write nothing",
			store:         &StoreStub{},
			expectedError: "a: record has no version",
		},
		{
			name:            "no answer - should return the error",
			store:           &StoreStub{WriteError: errors.New("timeout")},
			held:            Record[int]{Value: 10, Version: 4},
			expectedWritten: []Record[int]{{Value: 11, Version: 4}},
			expectedError:   "write a: timeout",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Keep(t.Context(), tc.store, "a", tc.held, 11)
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedWritten, tc.store.Written)
		})
	}
}

// StoreStub returns Reads one after the other, and takes a write only after the last of them.
type StoreStub struct {
	Reads      []Record[int]
	ReadError  error
	WriteError error
	Written    []Record[int]
}

func (s *StoreStub) Read(context.Context, string) (Record[int], error) {
	if s.ReadError != nil {
		return Record[int]{}, s.ReadError
	}
	r := s.Reads[0]
	s.Reads = s.Reads[1:]
	return r, nil
}

func (s *StoreStub) Write(_ context.Context, _ string, value int, version int64) (bool, error) {
	s.Written = append(s.Written, Record[int]{Value: value, Version: version})
	return s.WriteError == nil && len(s.Reads) == 0, s.WriteError
}
