package apierror

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKindOf(t *testing.T) {
	tt := []struct {
		name           string
		statuses       []int
		expectedOutput error
	}{
		{name: "login refused - should be unauthorized", statuses: []int{401}, expectedOutput: ErrUnauthorized},
		{name: "not allowed - should be forbidden", statuses: []int{403}, expectedOutput: ErrForbidden},
		{name: "missing or gone - should be not found", statuses: []int{404, 410}, expectedOutput: ErrNotFound},
		{name: "too many requests - should be throttled", statuses: []int{429}, expectedOutput: ErrThrottled},
		{name: "any other 4xx - should be rejected", statuses: []int{400, 409, 413, 422, 499}, expectedOutput: ErrRejected},
		{name: "server in trouble - should be unavailable", statuses: []int{408, 500, 502, 503, 504, 599}, expectedOutput: ErrUnavailable},
		{name: "status that says nothing about a failure - should be unknown", statuses: []int{0, 200, 302, 600}, expectedOutput: ErrUnknown},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			for _, status := range tc.statuses {
				assert.Equal(t, tc.expectedOutput, KindOf(status), status)
			}
		})
	}
}

func TestNoAnswer(t *testing.T) {
	errReset := errors.New("connection reset")
	answered := fmt.Errorf("refresh: %w", &Error{Kind: ErrUnauthorized, Status: 401})

	tt := []struct {
		name           string
		cause          error
		expectedOutput error
	}{
		{
			name:           "connection broke - should be no answer with its cause",
			cause:          errReset,
			expectedOutput: &Error{Kind: ErrNoAnswer, Cause: errReset},
		},
		{
			name:           "a call on the way was refused - should keep the kind of that refusal",
			cause:          answered,
			expectedOutput: answered,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedOutput, NoAnswer(tc.cause))
		})
	}
}

func TestError_Error(t *testing.T) {
	tt := []struct {
		name           string
		err            *Error
		expectedOutput string
	}{
		{
			name:           "status alone - should print it",
			err:            &Error{Status: 500},
			expectedOutput: "status 500",
		},
		{
			name:           "everything the API said - should print the kind first",
			err:            &Error{Kind: ErrSpent, Status: 429, Code: "daily_limit", Message: "come back tomorrow"},
			expectedOutput: "allowance spent: status 429 daily_limit: come back tomorrow",
		},
		{
			name:           "no answer - should print the cause and no status",
			err:            &Error{Kind: ErrNoAnswer, Cause: context.DeadlineExceeded},
			expectedOutput: "no answer: context deadline exceeded",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.EqualError(t, tc.err, tc.expectedOutput)
		})
	}
}

func TestError_Unwrap(t *testing.T) {
	err := fmt.Errorf("list items: %w", &Error{Kind: ErrNoAnswer, Cause: context.Canceled})
	assert.ErrorIs(t, err, ErrNoAnswer)
	assert.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, ErrUnavailable)
	assert.Empty(t, (&Error{Status: 500}).Unwrap())
}
