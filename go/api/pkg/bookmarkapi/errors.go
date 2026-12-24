package bookmarkapi

import (
	"errors"
	"fmt"
	"net/http"
)

var (
	ErrInvalid   = errors.New("invalid request")
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
	ErrStalled   = errors.New("paging stalled")
)

func failure(status int, reason string) error {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %s", ErrInvalid, reason)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, reason)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", ErrDuplicate, reason)
	default:
		return fmt.Errorf("status %d: %s", status, reason)
	}
}
