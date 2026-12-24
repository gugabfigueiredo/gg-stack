package bulk

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSend(t *testing.T) {
	errDown := errors.New("api down")
	errInvalid := errors.New("invalid")

	tt := []struct {
		name               string
		items              []int
		size               int
		api                *WriterStub
		expectedOutput     Result[int]
		expectedCalledWith [][]int
		expectedError      error
	}{
		{
			name:  "item rejected in the first batch - should report it and send the rest",
			items: []int{1, 2, 3},
			size:  2,
			api: &WriterStub{Outputs: []Result[int]{
				{Accepted: []int{1}, Rejected: []Rejection[int]{{Item: 2, Reason: errInvalid}}},
				{Accepted: []int{3}},
			}},
			expectedOutput: Result[int]{
				Accepted: []int{1, 3},
				Rejected: []Rejection[int]{{Item: 2, Reason: errInvalid}},
			},
			expectedCalledWith: [][]int{{1, 2}, {3}},
		},
		{
			name:  "items the API didn't get to - should report them apart from the rejected",
			items: []int{1, 2},
			size:  2,
			api:   &WriterStub{Outputs: []Result[int]{{Accepted: []int{1}, Unprocessed: []int{2}}}},
			expectedOutput: Result[int]{
				Accepted:    []int{1},
				Unprocessed: []int{2},
			},
			expectedCalledWith: [][]int{{1, 2}},
		},
		{
			name:  "second call fails - should keep the first result and tell its batch from what was never sent",
			items: []int{1, 2, 3},
			size:  1,
			api:   &WriterStub{Outputs: []Result[int]{{Accepted: []int{1}}, {}}, Errors: map[int]error{2: errDown}},
			expectedOutput: Result[int]{
				Accepted:    []int{1},
				Unprocessed: []int{3},
				Unknown:     []int{2},
			},
			expectedCalledWith: [][]int{{1}, {2}},
			expectedError:      fmt.Errorf("write batch: %w", errDown),
		},
		{
			name:               "answer leaves an item out - should fail instead of losing it",
			items:              []int{1, 2},
			size:               2,
			api:                &WriterStub{Outputs: []Result[int]{{Accepted: []int{1}}}},
			expectedOutput:     Result[int]{Unknown: []int{1, 2}},
			expectedCalledWith: [][]int{{1, 2}},
			expectedError:      fmt.Errorf("write batch: %w: 1 of 2", ErrUnaccounted),
		},
		{
			name:               "no size - should send them all at once",
			items:              []int{1, 2, 3},
			api:                &WriterStub{Outputs: []Result[int]{{Accepted: []int{1, 2, 3}}}},
			expectedOutput:     Result[int]{Accepted: []int{1, 2, 3}},
			expectedCalledWith: [][]int{{1, 2, 3}},
		},
		{
			name:  "one answer doesn't tell about an item - should report it as unknown and send the rest",
			items: []int{1, 2, 3},
			size:  2,
			api: &WriterStub{Outputs: []Result[int]{
				{Accepted: []int{1}, Unknown: []int{2}},
				{Accepted: []int{3}},
			}},
			expectedOutput:     Result[int]{Accepted: []int{1, 3}, Unknown: []int{2}},
			expectedCalledWith: [][]int{{1, 2}, {3}},
		},
		{
			name: "nothing to send - should make no call",
			size: 2,
			api:  &WriterStub{},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Send(context.Background(), tc.items, tc.size, tc.api.Write)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, tc.api.WriteCalledWith)
		})
	}
}

type WriterStub struct {
	Outputs         []Result[int]
	Errors          map[int]error
	WriteCalledWith [][]int
}

func (s *WriterStub) Write(ctx context.Context, batch []int) (Result[int], error) {
	s.WriteCalledWith = append(s.WriteCalledWith, batch)
	call := len(s.WriteCalledWith)
	return s.Outputs[call-1], s.Errors[call]
}
