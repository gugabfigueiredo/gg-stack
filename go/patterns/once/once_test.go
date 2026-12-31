package once

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTake(t *testing.T) {
	five := sha256.Sum256([]byte("5 boxes"))
	nine := sha256.Sum256([]byte("9 boxes"))
	tt := []struct {
		name           string
		id             string
		ledger         *LedgerStub
		workOutput     string
		workError      error
		expectedOutput Result
		expectedCalls  []string
		expectedError  string
	}{
		{
			name:           "first time - should note the id, work and keep the answer",
			id:             "a",
			ledger:         &LedgerStub{ClaimOutput: true},
			workOutput:     "done",
			expectedOutput: Result{Answer: []byte("done")},
			expectedCalls:  []string{"claim a", "work", "keep a: done"},
		},
		{
			name:           "came before - should give the first answer without working",
			id:             "a",
			ledger:         &LedgerStub{KeptContent: five[:], KeptAnswer: []byte("done then")},
			expectedOutput: Result{Answer: []byte("done then"), Repeat: true},
			expectedCalls:  []string{"claim a", "kept a"},
		},
		{
			name:          "came before with other content - should refuse it without working",
			id:            "a",
			ledger:        &LedgerStub{KeptContent: nine[:], KeptAnswer: []byte("done then")},
			expectedCalls: []string{"claim a", "kept a"},
			expectedError: "message a: id was taken with other content",
		},
		{
			name:          "no id - should refuse it before anything is noted",
			ledger:        &LedgerStub{ClaimOutput: true},
			expectedError: "message has no id",
		},
		{
			name:          "id can't be noted - should not work",
			id:            "a",
			ledger:        &LedgerStub{ClaimError: errors.New("no connection")},
			expectedCalls: []string{"claim a"},
			expectedError: "claim message a: no connection",
		},
		{
			name:          "work fails - should keep no answer",
			id:            "a",
			ledger:        &LedgerStub{ClaimOutput: true},
			workError:     errors.New("no such item"),
			expectedCalls: []string{"claim a", "work"},
			expectedError: "message a: no such item",
		},
		{
			name:          "work gives no answer - should return an error, not keep nothing",
			id:            "a",
			ledger:        &LedgerStub{ClaimOutput: true},
			expectedCalls: []string{"claim a", "work"},
			expectedError: "message a: no answer to keep for a repeat",
		},
		{
			name:          "id was noted without an answer - should not pass for done",
			id:            "a",
			ledger:        &LedgerStub{KeptContent: five[:]},
			expectedCalls: []string{"claim a", "kept a"},
			expectedError: "read answer to message a: no answer to keep for a repeat",
		},
		{
			name:          "answer can't be kept - should return the error",
			id:            "a",
			ledger:        &LedgerStub{ClaimOutput: true, KeepError: errors.New("disk full")},
			workOutput:    "done",
			expectedCalls: []string{"claim a", "work", "keep a: done"},
			expectedError: "keep answer to message a: disk full",
		},
		{
			name:          "earlier answer can't be read - should not work again",
			id:            "a",
			ledger:        &LedgerStub{KeptError: errors.New("no connection")},
			expectedCalls: []string{"claim a", "kept a"},
			expectedError: "read answer to message a: no connection",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := Take(t.Context(), tc.ledger, tc.id, []byte("5 boxes"), func(context.Context) ([]byte, error) {
				tc.ledger.Calls = append(tc.ledger.Calls, "work")
				return []byte(tc.workOutput), tc.workError
			})
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalls, tc.ledger.Calls)
			if len(tc.expectedCalls) > 0 {
				assert.Equal(t, five[:], tc.ledger.ClaimedContent)
			}
		})
	}
}

type LedgerStub struct {
	ClaimOutput bool
	ClaimError  error
	KeepError   error
	KeptContent []byte
	KeptAnswer  []byte
	KeptError   error
	Calls       []string

	ClaimedContent []byte
}

func (s *LedgerStub) Claim(_ context.Context, id string, content []byte) (bool, error) {
	s.ClaimedContent = content
	s.Calls = append(s.Calls, "claim "+id)
	return s.ClaimOutput, s.ClaimError
}

func (s *LedgerStub) Keep(_ context.Context, id string, answer []byte) error {
	s.Calls = append(s.Calls, "keep "+id+": "+string(answer))
	return s.KeepError
}

func (s *LedgerStub) Kept(_ context.Context, id string) ([]byte, []byte, error) {
	s.Calls = append(s.Calls, "kept "+id)
	return s.KeptContent, s.KeptAnswer, s.KeptError
}
