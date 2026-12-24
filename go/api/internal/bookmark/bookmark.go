package bookmark

import "time"

type Bookmark struct {
	ID             int64
	URL            string
	Title          string
	TitleFetchedAt time.Time
	TitleTries     int
	CreatedAt      time.Time
}
