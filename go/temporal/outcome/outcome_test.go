package outcome

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errFull = errors.New("disk full")

func TestOf(t *testing.T) {
	tt := []struct {
		name           string
		err            error
		expectedOutput Result[int]
		expectedError  string
	}{
		{
			name:           "no error - should return the value",
			expectedOutput: Result[int]{Value: 3},
		},
		{
			name:           "expected refusal - should keep the value and say why it ended",
			err:            fmt.Errorf("write file 4: %w", errFull),
			expectedOutput: Result[int]{Value: 3, Refused: "disk full"},
		},
		{
			name:          "any other error - should stay an error",
			err:           errors.New("connection reset"),
			expectedError: "connection reset",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Of(3, tc.err, errFull)
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}
