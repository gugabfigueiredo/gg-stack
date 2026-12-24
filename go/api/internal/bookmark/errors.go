package bookmark

import "errors"

var (
	ErrNotFound   = errors.New("bookmark not found")
	ErrDuplicate  = errors.New("bookmark already exists")
	ErrInvalidURL = errors.New("invalid url")
	ErrEmptyTitle = errors.New("title is empty")
	ErrNoNextTry  = errors.New("next try is missing")
)
