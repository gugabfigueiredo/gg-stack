package remoteclients_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/internal/remoteclients"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
)

func TestExport_InUse(t *testing.T) {
	api := &remoteclients.ExportsFake{Unreadable: "copy-20261031T000000Z-20261110T000000Z-1"}
	srv := httptest.NewServer(api)
	defer srv.Close()
	client := remoteapi.NewClient(remoteapi.Options{BaseURL: srv.URL})
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	often := func(int) time.Duration { return time.Millisecond }
	saved := map[string]remoteapi.Item{}

	copyChanges := func() error {
		for item, err := range remoteclients.Export(context.Background(), client, "copy", from, from.AddDate(0, 0, 40), often) {
			if err != nil {
				return err
			}
			saved[item.ID] = item
		}
		return nil
	}

	assert.EqualError(t, copyChanges(), "items of export copy-20261031T000000Z-20261110T000000Z-1: remoteapi: unavailable: status 502")
	assert.Len(t, saved, 1)

	api.Unreadable = ""
	assert.NoError(t, copyChanges())
	assert.Len(t, saved, 2)
	assert.Equal(t, []string{"2026-10-01/2026-10-31", "2026-10-31/2026-11-10"}, api.Started)
}
