package bookmarkapi

import "time"

type Bookmark struct {
	ID         int64     `json:"id"`
	URL        string    `json:"url"`
	Title      string    `json:"title"`
	TitleTries int       `json:"titleTries,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type AddRequest struct {
	URL string `json:"url"`
}

type SetTitleRequest struct {
	Title string `json:"title"`
}

type DeferTitleRequest struct {
	NextTry time.Time `json:"nextTry"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}
