package apibookmarks

import (
	"context"
	"iter"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/cli"
)

// Bookmarks gives the commands the bookmarks that the API keeps.
type Bookmarks struct {
	client *bookmarkapi.Client
}

func New(client *bookmarkapi.Client) *Bookmarks {
	return &Bookmarks{client: client}
}

func (s *Bookmarks) Add(ctx context.Context, pageURL string) (cli.Bookmark, error) {
	b, err := s.client.Add(ctx, pageURL)
	return shown(b), err
}

func (s *Bookmarks) Get(ctx context.Context, id int64) (cli.Bookmark, error) {
	b, err := s.client.Get(ctx, id)
	return shown(b), err
}

func (s *Bookmarks) List(ctx context.Context, limit int) ([]cli.Bookmark, error) {
	bms, err := s.client.List(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]cli.Bookmark, 0, len(bms))
	for _, b := range bms {
		out = append(out, shown(b))
	}
	return out, nil
}

func (s *Bookmarks) All(ctx context.Context) iter.Seq2[cli.Bookmark, error] {
	return func(yield func(cli.Bookmark, error) bool) {
		for b, err := range s.client.All(ctx) {
			if !yield(shown(b), err) {
				return
			}
		}
	}
}

func shown(b bookmarkapi.Bookmark) cli.Bookmark {
	return cli.Bookmark{ID: b.ID, URL: b.URL, Title: b.Title}
}
