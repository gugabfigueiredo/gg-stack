package remoteapi

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
)

// MaxExportRange is the longest time one export may cover.
const MaxExportRange = 30 * 24 * time.Hour

// StartExport asks for the items changed within a window, as an export with the given id.
// It returns remotejob.ErrExists for an id the API knows, whatever became of that export.
func (c *Client) StartExport(ctx context.Context, id string, w timewindow.Window) error {
	err := c.call(ctx, http.MethodPut, exportPath(id), map[string]time.Time{"from": w.From.UTC(), "to": w.To.UTC()}, &struct{}{})
	if refusal, ok := errors.AsType[*apierror.Error](err); ok && refusal.Kind == apierror.ErrRejected && refusal.Status == http.StatusConflict {
		return fmt.Errorf("remoteapi: export %s: %w: %w", id, remotejob.ErrExists, refusal)
	}
	return err
}

// ExportStatus checks an export once.
func (c *Client) ExportStatus(ctx context.Context, id string) (remotejob.Status, error) {
	var export struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	}
	if err := c.call(ctx, http.MethodGet, exportPath(id), nil, &export); err != nil {
		return remotejob.Status{}, err
	}
	switch export.State {
	case "queued", "running":
		return remotejob.Status{State: remotejob.Running}, nil
	case "done":
		return remotejob.Status{State: remotejob.Done}, nil
	case "failed", "expired":
		return remotejob.Status{State: remotejob.Failed, Reason: export.Reason}, nil
	}
	return remotejob.Status{}, unexpected(0, fmt.Errorf("export state %q", export.State))
}

// ExportItems yields what a finished export holds. An error is always the last value.
func (c *Client) ExportItems(ctx context.Context, id string) iter.Seq2[Item, error] {
	return c.items(ctx, exportPath(id)+"/items")
}

func exportPath(id string) string { return "/exports/" + url.PathEscape(id) }
