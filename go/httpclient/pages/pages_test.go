package pages

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAll(t *testing.T) {
	errDown := errors.New("api down")

	tt := []struct {
		name               string
		api                *FetchStub
		stopAfter          int
		expectedOutput     []string
		expectedCalledWith []string
		expectedError      error
	}{
		{
			name: "several pages - should yield every item in order",
			api: &FetchStub{Outputs: map[string]Page[string]{
				"":   {Items: []string{"a", "b"}, Next: "p2"},
				"p2": {Items: []string{"c"}},
			}},
			expectedOutput:     []string{"a", "b", "c"},
			expectedCalledWith: []string{"", "p2"},
		},
		{
			name: "empty page before the last - should go on",
			api: &FetchStub{Outputs: map[string]Page[string]{
				"":   {Next: "p2"},
				"p2": {Items: []string{"a"}},
			}},
			expectedOutput:     []string{"a"},
			expectedCalledWith: []string{"", "p2"},
		},
		{
			name: "caller stops early - should not ask for the next page",
			api: &FetchStub{Outputs: map[string]Page[string]{
				"": {Items: []string{"a", "b"}, Next: "p2"},
			}},
			stopAfter:          2,
			expectedOutput:     []string{"a", "b"},
			expectedCalledWith: []string{""},
		},
		{
			name: "page fails - should yield the items before it and the error last",
			api: &FetchStub{
				Outputs: map[string]Page[string]{"": {Items: []string{"a"}, Next: "p2"}},
				Errors:  map[string]error{"p2": errDown},
			},
			expectedOutput:     []string{"a"},
			expectedCalledWith: []string{"", "p2"},
			expectedError:      errDown,
		},
		{
			name: "cursor repeated - should end with ErrStalled",
			api: &FetchStub{Outputs: map[string]Page[string]{
				"":   {Items: []string{"a"}, Next: "p2"},
				"p2": {Items: []string{"b"}, Next: "p2"},
			}},
			expectedOutput:     []string{"a", "b"},
			expectedCalledWith: []string{"", "p2"},
			expectedError:      fmt.Errorf("%w at cursor %q", ErrStalled, "p2"),
		},
		{
			name: "cursors going in circles - should end with ErrStalled",
			api: &FetchStub{Outputs: map[string]Page[string]{
				"":   {Next: "p2"},
				"p2": {Next: "p3"},
				"p3": {Next: "p2"},
			}},
			expectedCalledWith: []string{"", "p2", "p3"},
			expectedError:      fmt.Errorf("%w at cursor %q", ErrStalled, "p2"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var output []string
			var err error
			for item, itemErr := range All(context.Background(), tc.api.Fetch) {
				if itemErr != nil {
					err = itemErr
					continue
				}
				output = append(output, item)
				if len(output) == tc.stopAfter {
					break
				}
			}
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, tc.api.CalledWith)
		})
	}
}

type FetchStub struct {
	CalledWith []string
	Outputs    map[string]Page[string]
	Errors     map[string]error
}

func (s *FetchStub) Fetch(ctx context.Context, cursor string) (Page[string], error) {
	s.CalledWith = append(s.CalledWith, cursor)
	return s.Outputs[cursor], s.Errors[cursor]
}
