package remoteclients

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
)

const (
	maxExportTries = 3
	idTime         = "20060102T150405.999999999Z"
)

// Export yields the items changed between from and to, however many exports that takes, and waits for
// each one. Called again under the same operation it goes on with the exports it already started.
func Export(
	ctx context.Context,
	client *remoteapi.Client,
	operation string,
	from, to time.Time,
	interval remotejob.Interval,
) iter.Seq2[remoteapi.Item, error] {
	return func(yield func(remoteapi.Item, error) bool) {
		for window := range timewindow.Split(from, to, remoteapi.MaxExportRange) {
			id, err := finishedExport(ctx, client, operation, window, interval)
			if err != nil {
				yield(remoteapi.Item{}, fmt.Errorf("export from %s: %w", window.From.Format(time.DateOnly), err))
				return
			}
			for item, err := range client.ExportItems(ctx, id) {
				if err != nil {
					yield(remoteapi.Item{}, fmt.Errorf("items of export %s: %w", id, err))
					return
				}
				if !yield(item, nil) {
					return
				}
			}
		}
	}
}

func finishedExport(
	ctx context.Context,
	client *remoteapi.Client,
	operation string,
	window timewindow.Window,
	interval remotejob.Interval,
) (string, error) {
	starter := remotejob.Starter{
		Submit: func(ctx context.Context, id string) error { return client.StartExport(ctx, id, window) },
		Check:  client.ExportStatus,
		Again:  exportAgain,
	}
	id, err := starter.Start(ctx, exportName(operation, window))
	if err != nil {
		return "", err
	}
	return id, remotejob.Wait(ctx, func(ctx context.Context) (remotejob.Status, error) {
		return client.ExportStatus(ctx, id)
	}, interval)
}

func exportName(operation string, w timewindow.Window) string {
	return fmt.Sprintf("%s-%s-%s", operation, w.From.UTC().Format(idTime), w.To.UTC().Format(idTime))
}

func exportAgain(try int, failed remotejob.Status) bool {
	return try < maxExportTries && failed.Reason == "interrupted"
}
