package titlefetch

import (
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// StatusError is a page's non-2xx answer; Wait is zero when the page didn't say when to come back.
type StatusError struct {
	Code   int
	Reason string
	Wait   time.Duration
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("titlefetch: status %d: %s", e.Code, e.Reason)
}

// RetryAfter is how long the page asked to be left alone.
func (e *StatusError) RetryAfter() time.Duration {
	return e.Wait
}

func retryAfter(h http.Header, now time.Time) time.Duration {
	raw := h.Get("Retry-After")
	if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil {
		return max(0, time.Duration(seconds)*time.Second)
	}
	if at, err := http.ParseTime(raw); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}
