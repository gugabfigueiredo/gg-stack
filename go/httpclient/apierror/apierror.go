package apierror

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxBody    = 64 << 10
	maxMessage = 512
)

// ErrThrottled means too many requests at once: the same request works after a short wait.
var ErrThrottled = errors.New("throttled")

// ErrSpent means the allowance is used up: nothing works until it renews.
var ErrSpent = errors.New("allowance spent")

// Error is what an API said when it turned a request down, in its own terms.
// Kind is what that means to whoever reads it, nil when nobody gave it a meaning.
type Error struct {
	Status  int
	Code    string
	Message string
	Wait    time.Duration
	Kind    error
}

func (e *Error) Error() string {
	var text strings.Builder
	if e.Kind != nil {
		fmt.Fprintf(&text, "%s: ", e.Kind)
	}
	fmt.Fprintf(&text, "status %d", e.Status)
	if e.Code != "" {
		fmt.Fprintf(&text, " %s", e.Code)
	}
	if e.Message != "" {
		fmt.Fprintf(&text, ": %s", e.Message)
	}
	return text.String()
}

func (e *Error) Unwrap() error { return e.Kind }

// Parse finds the API's own code and message in the body of a refusal.
type Parse func(body []byte) (code, message string)

// Read turns a refusal into an Error. A body that parse can't read is kept as the message:
// a proxy in front of the API answers in its own format.
func Read(resp *http.Response, parse Parse, now time.Time) *Error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	code, message := parse(body)
	if code == "" && message == "" {
		message = string(bytes.TrimSpace(body[:min(len(body), maxMessage)]))
	}
	return &Error{Status: resp.StatusCode, Code: code, Message: message, Wait: RetryAfter(resp.Header, now)}
}

// RetryAfter reads the wait an API asked for, in seconds or as a date; zero when it named none.
func RetryAfter(h http.Header, now time.Time) time.Duration {
	raw := h.Get("Retry-After")
	if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil {
		return max(0, time.Duration(seconds)*time.Second)
	}
	if at, err := http.ParseTime(raw); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}
