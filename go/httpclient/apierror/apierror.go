package apierror

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// The standard kinds. An API's client may define a narrower one by wrapping the kind it belongs to.
var (
	ErrThrottled    = errors.New("throttled")
	ErrSpent        = errors.New("allowance spent")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrNotFound     = errors.New("not found")
	ErrRejected     = errors.New("rejected")
	ErrUnavailable  = errors.New("unavailable")
	ErrNoAnswer     = errors.New("no answer")
	ErrUnknown      = errors.New("unknown failure")
)

// KindOf places a status by what it means at every API. A client asks it last,
// after the codes and headers in which its own API is more exact.
func KindOf(status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusForbidden:
		return ErrForbidden
	case status == http.StatusNotFound, status == http.StatusGone:
		return ErrNotFound
	case status == http.StatusTooManyRequests:
		return ErrThrottled
	case status == http.StatusRequestTimeout, status/100 == 5:
		return ErrUnavailable
	case status/100 == 4:
		return ErrRejected
	}
	return ErrUnknown
}

// Error is a call that failed: its kind, and what the API said in its own terms.
// Status is zero when it says nothing about the failure; Cause is the error behind it, if there is one.
type Error struct {
	Kind    error
	Status  int
	Code    string
	Message string
	Wait    time.Duration
	Cause   error
}

func (e *Error) Error() string {
	var parts []string
	if e.Kind != nil {
		parts = append(parts, e.Kind.Error())
	}
	if e.Status != 0 {
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("status %d %s", e.Status, e.Code)))
	}
	if e.Message != "" {
		parts = append(parts, e.Message)
	}
	if e.Cause != nil {
		parts = append(parts, e.Cause.Error())
	}
	return strings.Join(parts, ": ")
}

func (e *Error) Unwrap() []error {
	var chain []error
	for _, err := range []error{e.Kind, e.Cause} {
		if err != nil {
			chain = append(chain, err)
		}
	}
	return chain
}

// NoAnswer is the Error for a request that got no answer. It may have arrived all the same;
// its cause says so when it never left. A cause that is an Error already keeps its own kind.
func NoAnswer(cause error) error {
	if _, ok := errors.AsType[*Error](cause); ok {
		return cause
	}
	return &Error{Kind: ErrNoAnswer, Cause: cause}
}
