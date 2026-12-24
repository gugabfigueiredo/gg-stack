package setup

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVerify(t *testing.T) {
	errDown := errors.New("connection refused")
	errOld := errors.New("version 1 is too old")
	pass := func(context.Context) error { return nil }
	fail := func(err error) func(context.Context) error { return func(context.Context) error { return err } }
	never := func(context.Context) error { panic("ran without what it needs") }

	tt := []struct {
		name          string
		checks        []Check
		expectedError error
	}{
		{
			name: "nothing to check - should be ready",
		},
		{
			name:   "all pass - should be ready",
			checks: []Check{{Name: "server", Run: pass}, {Name: "login", Needs: []string{"server"}, Run: pass}},
		},
		{
			name: "several fail - should return all of them",
			checks: []Check{
				{Name: "server", Run: fail(errDown), Hint: "start it first"},
				{Name: "disk", Run: pass},
				{Name: "client", Run: fail(errOld)},
			},
			expectedError: &NotReadyError{Findings: []Finding{
				{Check: "server", Reason: errDown, Hint: "start it first"},
				{Check: "client", Reason: errOld},
			}},
		},
		{
			name: "needs one that failed - should skip it and what needs it in turn",
			checks: []Check{
				{Name: "server", Run: fail(errDown)},
				{Name: "login", Needs: []string{"server"}, Run: never},
				{Name: "rights", Needs: []string{"login"}, Run: never},
			},
			expectedError: &NotReadyError{Findings: []Finding{{Check: "server", Reason: errDown}}},
		},
		{
			name:          "needs one nobody listed - should fail instead of skipping it in silence",
			checks:        []Check{{Name: "server", Run: fail(errDown)}, {Name: "login", Needs: []string{"sever"}, Run: never}},
			expectedError: errors.New("check login needs sever, which isn't listed before it"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, text(tc.expectedError), text(Verify(context.Background(), tc.checks)))
		})
	}
}

func TestVerify_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := Verify(ctx, []Check{{Name: "server", Run: func(ctx context.Context) error { return ctx.Err() }}})
	assert.EqualError(t, err, "check server: context canceled")
}

func TestNotReadyError_Error(t *testing.T) {
	err := &NotReadyError{Findings: []Finding{
		{Check: "server", Reason: errors.New("connection refused"), Hint: "start it first"},
		{Check: "client", Reason: errors.New("too old")},
	}}
	assert.EqualError(t, err, "not ready: server: connection refused (start it first); client: too old")
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
