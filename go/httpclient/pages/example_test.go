package pages_test

import (
	"context"
	"errors"
	"iter"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/pages"
)

func wholeList(songs iter.Seq2[string, error]) ([]string, error) {
	var list []string
	for song, err := range songs {
		if err != nil {
			return nil, err
		}
		list = append(list, song)
	}
	return list, nil
}

func firstMatch(songs iter.Seq2[string, error], prefix string) (string, bool, error) {
	for song, err := range songs {
		if err != nil {
			return "", false, err
		}
		if strings.HasPrefix(song, prefix) {
			return song, true, nil
		}
	}
	return "", false, nil
}

func TestAll_InUse(t *testing.T) {
	errDown := errors.New("api down")
	catalogue := &pages.FetchStub{Outputs: map[string]pages.Page[string]{
		"":   {Items: []string{"aria", "ballad"}, Next: "p2"},
		"p2": {Items: []string{"canon"}},
	}}
	broken := &pages.FetchStub{
		Outputs: map[string]pages.Page[string]{"": {Items: []string{"aria", "ballad"}, Next: "p2"}},
		Errors:  map[string]error{"p2": errDown},
	}
	ctx := context.Background()

	list, err := wholeList(pages.All(ctx, catalogue.Fetch))
	assert.NoError(t, err)
	assert.Equal(t, []string{"aria", "ballad", "canon"}, list)

	list, err = wholeList(pages.All(ctx, broken.Fetch))
	assert.EqualError(t, err, "api down")
	assert.Empty(t, list)

	song, found, err := firstMatch(pages.All(ctx, broken.Fetch), "ball")
	assert.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "ballad", song)

	_, found, err = firstMatch(pages.All(ctx, broken.Fetch), "canon")
	assert.EqualError(t, err, "api down")
	assert.False(t, found)
}
