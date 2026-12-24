package apierror

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRead(t *testing.T) {
	tt := []struct {
		name           string
		header         http.Header
		body           string
		expectedOutput *Error
	}{
		{
			name:           "body in the API's format - should return its code and message",
			body:           `{"code":"missing_scope","message":"items need read"}`,
			expectedOutput: &Error{Status: 418, Code: "missing_scope", Message: "items need read"},
		},
		{
			name:           "body from something in between - should keep it as the message",
			body:           "<h1>Bad gateway</h1>\n",
			expectedOutput: &Error{Status: 418, Message: "<h1>Bad gateway</h1>"},
		},
		{
			name:           "long unreadable body - should cut it",
			body:           strings.Repeat("x", 2*maxMessage),
			expectedOutput: &Error{Status: 418, Message: strings.Repeat("x", maxMessage)},
		},
		{
			name:           "empty body - should still return the status",
			expectedOutput: &Error{Status: 418},
		},
		{
			name:           "wait named - should carry it",
			header:         http.Header{"Retry-After": {"30"}},
			expectedOutput: &Error{Status: 418, Wait: 30 * time.Second},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: 418, Header: tc.header, Body: io.NopCloser(strings.NewReader(tc.body))}
			assert.Equal(t, tc.expectedOutput, Read(resp, parseJSON, fixedNow))
		})
	}
}

func TestRetryAfter(t *testing.T) {
	tt := []struct {
		name           string
		raw            string
		expectedOutput time.Duration
	}{
		{name: "seconds - should return them", raw: "30", expectedOutput: 30 * time.Second},
		{name: "date ahead - should return the time left", raw: "Mon, 21 Dec 2026 09:01:00 GMT", expectedOutput: time.Minute},
		{name: "date gone by - should return no wait", raw: "Mon, 21 Dec 2026 08:00:00 GMT"},
		{name: "negative seconds - should return no wait", raw: "-5"},
		{name: "neither - should return no wait", raw: "soon"},
		{name: "header missing - should return no wait"},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedOutput, RetryAfter(http.Header{"Retry-After": {tc.raw}}, fixedNow))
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
			name:           "everything known - should print the meaning first",
			err:            &Error{Status: 429, Code: "daily_limit", Message: "come back tomorrow", Kind: ErrSpent},
			expectedOutput: "allowance spent: status 429 daily_limit: come back tomorrow",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.EqualError(t, tc.err, tc.expectedOutput)
			assert.Equal(t, tc.err.Kind, errors.Unwrap(tc.err))
		})
	}
}

var fixedNow = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func parseJSON(body []byte) (code, message string) {
	var refusal struct{ Code, Message string }
	_ = json.Unmarshal(body, &refusal)
	return refusal.Code, refusal.Message
}
