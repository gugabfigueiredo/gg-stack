package remoteapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
	"github.com/gugabfigueiredo/gg-stack/go/patterns/bulk"
)

// MaxSave is how many items one SaveItems call may hold.
const MaxSave = 100

// ChangeResolution is the finest time the API tells apart.
const ChangeResolution = time.Second

// ErrTooLarge means the answer would be bigger than the API sends: ask for less at a time.
var ErrTooLarge = fmt.Errorf("result too large: %w", apierror.ErrRejected)

// Changed returns the items changed within a window, all of them or none.
func (c *Client) Changed(ctx context.Context, w timewindow.Window) ([]Item, error) {
	query := url.Values{"from": {w.From.UTC().Format(time.RFC3339)}, "to": {w.To.UTC().Format(time.RFC3339)}}
	var changed struct {
		Items []Item `json:"items"`
	}
	if err := c.call(ctx, http.MethodGet, "/items/changed?"+query.Encode(), nil, &changed); err != nil {
		return nil, err
	}
	return changed.Items, nil
}

// SaveItems writes up to MaxSave items. The API answers for each one, in the order they were sent.
func (c *Client) SaveItems(ctx context.Context, items []Item) (bulk.Result[Item], error) {
	var saved struct {
		Results []struct {
			Status  int    `json:"status"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"results"`
	}
	if err := c.call(ctx, http.MethodPost, "/items", map[string][]Item{"items": items}, &saved); err != nil {
		return bulk.Result[Item]{}, err
	}
	if len(saved.Results) != len(items) {
		return bulk.Result[Item]{}, unexpected(0, fmt.Errorf("%d results for %d items", len(saved.Results), len(items)))
	}

	var result bulk.Result[Item]
	for i, r := range saved.Results {
		switch {
		case r.Status/100 == 2:
			result.Accepted = append(result.Accepted, items[i])
		case r.Code == "not_attempted":
			result.Unprocessed = append(result.Unprocessed, items[i])
		default:
			reason := &apierror.Error{
				Kind: kindOf(r.Status, nil, r.Code), Status: r.Status, Code: r.Code, Message: r.Message,
			}
			result.Rejected = append(result.Rejected, bulk.Rejection[Item]{Item: items[i], Reason: reason})
		}
	}
	return result, nil
}
