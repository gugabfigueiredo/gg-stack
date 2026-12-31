package apierror

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	maxBody    = 64 << 10
	maxMessage = 512
)

// Parse finds the API's own code and message in the body of a refusal.
type Parse func(body []byte) (code, message string)

// Read turns a refusal into an Error of the kind its status has. A body that parse can't read is kept as the message:
// a proxy in front of the API answers in its own format.
func Read(resp *http.Response, parse Parse, now time.Time) *Error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	code, message := parse(body)
	if code == "" && message == "" {
		message = string(bytes.TrimSpace(body[:min(len(body), maxMessage)]))
	}
	return &Error{Kind: KindOf(resp.StatusCode), Status: resp.StatusCode, Code: code, Message: message, Wait: RetryAfter(resp.Header, now), Cause: err}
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
