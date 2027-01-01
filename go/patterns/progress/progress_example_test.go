package progress_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/progress"
)

type bookmark struct{ page int }

func (b *bookmark) Load(context.Context) (int, error) { return b.page, nil }

func (b *bookmark) Save(_ context.Context, page int) error {
	b.page = page
	return nil
}

func TestRun_InUse(t *testing.T) {
	diary := []string{"snow", "rain", "sun", "wind", "fog"}
	typed := map[string]int{}
	paper := 3
	twoPages := func(_ context.Context, page int) (progress.Batch[string, int], error) {
		next := min(page+2, len(diary))
		return progress.Batch[string, int]{Items: diary[page:next], Next: next, Last: next == len(diary)}, nil
	}
	typeUp := func(_ context.Context, pages []string) error {
		for _, page := range pages {
			if paper == 0 {
				return errors.New("out of paper")
			}
			typed[page]++
			paper--
		}
		return nil
	}

	place := &bookmark{}
	assert.EqualError(t, progress.Run(t.Context(), place, twoPages, typeUp), "apply after 2: out of paper")
	assert.Equal(t, 2, place.page)

	paper = 10
	assert.NoError(t, progress.Run(t.Context(), place, twoPages, typeUp))
	assert.Equal(t, 5, place.page)
	assert.Equal(t, map[string]int{"snow": 1, "rain": 1, "sun": 2, "wind": 1, "fog": 1}, typed)
}
