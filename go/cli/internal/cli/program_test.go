package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

const usage = `usage: shelf <command>

  put <book>  store a book
  sort        put every book in its place

Reads the shelf from SHELF.
`

func TestProgram_Run(t *testing.T) {
	tt := []struct {
		name         string
		args         []string
		commandError error
		expectedArgs []string
		expectedCode int
		expectedErrs string
	}{
		{
			name:         "a known command - should run it with the arguments after its name",
			args:         []string{"put", "atlas", "-top"},
			expectedArgs: []string{"atlas", "-top"},
		},
		{
			name:         "a command that fails - should print the error and exit 1",
			args:         []string{"put", "atlas"},
			commandError: errors.New("shelf is full"),
			expectedArgs: []string{"atlas"},
			expectedCode: 1,
			expectedErrs: "shelf: shelf is full\n",
		},
		{
			name:         "a command used wrongly - should print the usage and exit 2",
			args:         []string{"put", "atlas"},
			commandError: fmt.Errorf("%w: put takes no atlas", errUsage),
			expectedArgs: []string{"atlas"},
			expectedCode: 2,
			expectedErrs: "shelf: usage: put takes no atlas\n" + usage,
		},
		{
			name:         "no command - should print the usage and exit 2",
			expectedCode: 2,
			expectedErrs: "shelf: usage: expected a command\n" + usage,
		},
		{
			name:         "an unknown command - should print the usage and exit 2",
			args:         []string{"burn"},
			expectedCode: 2,
			expectedErrs: "shelf: usage: unknown command \"burn\"\n" + usage,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var args []string
			program := Program{
				Name:  "shelf",
				Notes: "Reads the shelf from SHELF.",
				Commands: []Command{
					{Name: "put", Args: "<book>", Help: "store a book", Run: func(_ context.Context, given []string) error {
						args = given
						return tc.commandError
					}},
					{Name: "sort", Help: "put every book in its place"},
				},
			}

			var errs bytes.Buffer
			code := program.Run(t.Context(), tc.args, &errs)
			assert.Equal(t, tc.expectedCode, code)
			assert.Equal(t, tc.expectedErrs, errs.String())
			assert.Equal(t, tc.expectedArgs, args)
		})
	}
}
