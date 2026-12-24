package remoteclients

import (
	"context"
	"errors"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/bulk"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/splitting"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
)

// Changed returns the items changed within a window, asking for less at a time only where there are too many.
func Changed(ctx context.Context, client *remoteapi.Client, window timewindow.Window) ([]remoteapi.Item, error) {
	var items []remoteapi.Item
	read := func(w timewindow.Window) error {
		changed, err := client.Changed(ctx, w)
		items = append(items, changed...)
		return err
	}
	tooLarge := func(err error) bool { return errors.Is(err, remoteapi.ErrTooLarge) }
	halve := func(w timewindow.Window) (first, second timewindow.Window, ok bool) {
		return w.Halve(remoteapi.ChangeResolution)
	}
	err := splitting.Do(window, read, tooLarge, halve)
	return items, err
}

// Save writes the items, however many calls that takes, and says what became of each one.
func Save(ctx context.Context, client *remoteapi.Client, items []remoteapi.Item) (bulk.Result[remoteapi.Item], error) {
	return bulk.Send(ctx, items, remoteapi.MaxSave, client.SaveItems)
}
