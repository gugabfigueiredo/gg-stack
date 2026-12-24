package splitting

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

var (
	errTooLarge = errors.New("too large")
	errDown     = errors.New("api down")
)

func TestDo(t *testing.T) {
	tt := []struct {
		name               string
		api                *ReaderFake
		expectedOutput     []int
		expectedCalledWith [][]int
		expectedError      error
	}{
		{
			name:               "small enough - should do it in one call",
			api:                &ReaderFake{Limit: 10},
			expectedOutput:     []int{1, 2, 3, 4},
			expectedCalledWith: [][]int{{1, 2, 3, 4}},
		},
		{
			name:               "too large once - should do each half in one call",
			api:                &ReaderFake{Limit: 4, Sizes: map[int]int{4: 3}},
			expectedOutput:     []int{1, 2, 3, 4},
			expectedCalledWith: [][]int{{1, 2, 3, 4}, {1, 2}, {3, 4}},
		},
		{
			name:               "one half still too large - should cut only that one and repeat nothing that worked",
			api:                &ReaderFake{Limit: 4, Sizes: map[int]int{4: 4}},
			expectedOutput:     []int{1, 2, 3, 4},
			expectedCalledWith: [][]int{{1, 2, 3, 4}, {1, 2}, {3, 4}, {3}, {4}},
		},
		{
			name:               "one too large by itself - should name it and stop there",
			api:                &ReaderFake{Limit: 4, Sizes: map[int]int{3: 9}},
			expectedOutput:     []int{1, 2},
			expectedCalledWith: [][]int{{1, 2, 3, 4}, {1, 2}, {3, 4}, {3}},
			expectedError:      &SmallestError[[]int]{Piece: []int{3}, Err: errTooLarge},
		},
		{
			name:               "any other failure - should return it without splitting",
			api:                &ReaderFake{Limit: 10, Error: errDown},
			expectedCalledWith: [][]int{{1, 2, 3, 4}},
			expectedError:      errDown,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			tooLarge := func(err error) bool { return errors.Is(err, errTooLarge) }
			err := Do([]int{1, 2, 3, 4}, tc.api.Read, tooLarge, halveList)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, tc.api.Output)
			assert.Equal(t, tc.expectedCalledWith, tc.api.ReadCalledWith)
		})
	}
}

func halveList(list []int) (first, second []int, ok bool) {
	half := len(list) / 2
	return list[:half], list[half:], half > 0
}

type ReaderFake struct {
	Limit          int
	Sizes          map[int]int
	Error          error
	Output         []int
	ReadCalledWith [][]int
}

func (f *ReaderFake) Read(ids []int) error {
	f.ReadCalledWith = append(f.ReadCalledWith, slices.Clone(ids))
	if f.Error != nil {
		return f.Error
	}
	size := 0
	for _, id := range ids {
		size += max(1, f.Sizes[id])
	}
	if size > f.Limit {
		return errTooLarge
	}
	f.Output = append(f.Output, ids...)
	return nil
}

func TestSmallestError_Unwrap(t *testing.T) {
	err := error(&SmallestError[int]{Piece: 1, Err: assert.AnError})
	assert.ErrorIs(t, err, assert.AnError)
}
