package remoteclients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
)

func TestExport(t *testing.T) {
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	tt := []struct {
		name            string
		to              time.Time
		api             *ExportsFake
		expectedOutput  []remoteapi.Item
		expectedStarted []string
		expectedError   error
	}{
		{
			name:            "range longer than an export may cover - should join adjacent exports",
			to:              from.AddDate(0, 0, 40),
			api:             &ExportsFake{ChecksUntilDone: 2},
			expectedOutput:  []remoteapi.Item{{ID: "copy-20261001T000000Z-20261031T000000Z-1"}, {ID: "copy-20261031T000000Z-20261110T000000Z-1"}},
			expectedStarted: []string{"2026-10-01/2026-10-31", "2026-10-31/2026-11-10"},
		},
		{
			name:            "second export fails - should return the first one's items and what failed",
			to:              from.AddDate(0, 0, 40),
			api:             &ExportsFake{Failing: map[string]string{"copy-20261031T000000Z-20261110T000000Z-1": "too big"}},
			expectedOutput:  []remoteapi.Item{{ID: "copy-20261001T000000Z-20261031T000000Z-1"}},
			expectedStarted: []string{"2026-10-01/2026-10-31", "2026-10-31/2026-11-10"},
			expectedError:   fmt.Errorf("export from 2026-10-31: %w: too big", remotejob.ErrFailed),
		},
		{
			name: "export started by an earlier call - should wait for that one instead of starting another",
			to:   from.AddDate(0, 0, 1),
			api: &ExportsFake{
				Known:           map[string]bool{"copy-20261001T000000Z-20261002T000000Z-1": true},
				ChecksUntilDone: 2,
			},
			expectedOutput: []remoteapi.Item{{ID: "copy-20261001T000000Z-20261002T000000Z-1"}},
		},
		{
			name: "earlier export was interrupted - should start the next one",
			to:   from.AddDate(0, 0, 1),
			api: &ExportsFake{
				Known:   map[string]bool{"copy-20261001T000000Z-20261002T000000Z-1": true},
				Failing: map[string]string{"copy-20261001T000000Z-20261002T000000Z-1": "interrupted"},
			},
			expectedOutput:  []remoteapi.Item{{ID: "copy-20261001T000000Z-20261002T000000Z-2"}},
			expectedStarted: []string{"2026-10-01/2026-10-02"},
		},
		{
			name:            "items of the second can't be read - should return the first one's items and the error",
			to:              from.AddDate(0, 0, 40),
			api:             &ExportsFake{Unreadable: "copy-20261031T000000Z-20261110T000000Z-1"},
			expectedOutput:  []remoteapi.Item{{ID: "copy-20261001T000000Z-20261031T000000Z-1"}},
			expectedStarted: []string{"2026-10-01/2026-10-31", "2026-10-31/2026-11-10"},
			expectedError:   errors.New("items of export copy-20261031T000000Z-20261110T000000Z-1: remoteapi: unavailable: status 502"),
		},
		{
			name:            "export can't be started - should return the reason",
			to:              from.AddDate(0, 0, 1),
			api:             &ExportsFake{Closed: true},
			expectedStarted: []string{"2026-10-01/2026-10-02"},
			expectedError:   errors.New("export from 2026-10-01: submit job copy-20261001T000000Z-20261002T000000Z-1: remoteapi: unavailable: status 503"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.api)
			defer srv.Close()
			client := remoteapi.NewClient(remoteapi.Options{BaseURL: srv.URL})
			often := func(int) time.Duration { return time.Millisecond }

			output, err := collect(Export(context.Background(), client, "copy", from, tc.to, often))
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedStarted, tc.api.Started)
		})
	}
}

func TestExport_ConsumerStops(t *testing.T) {
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	api := &ExportsFake{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	client := remoteapi.NewClient(remoteapi.Options{BaseURL: srv.URL})

	often := func(int) time.Duration { return time.Millisecond }

	for _, err := range Export(context.Background(), client, "copy", from, from.AddDate(0, 0, 40), often) {
		assert.NoError(t, err)
		break
	}
	assert.Equal(t, []string{"2026-10-01/2026-10-31"}, api.Started)
}

type ExportsFake struct {
	ChecksUntilDone int
	Known           map[string]bool
	Failing         map[string]string
	Closed          bool
	Unreadable      string
	Started         []string

	checks int
}

func (f *ExportsFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := strings.Split(r.URL.Path+"//", "/")[2]
	switch {
	case r.Method == http.MethodPut:
		f.start(w, r, id)
	case strings.HasSuffix(r.URL.Path, "/items") && id == f.Unreadable:
		w.WriteHeader(http.StatusBadGateway)
	case strings.HasSuffix(r.URL.Path, "/items"):
		fmt.Fprintf(w, `{"items":[{"id":%q}]}`, id)
	case f.Failing[id] != "":
		fmt.Fprintf(w, `{"state":"failed","reason":%q}`, f.Failing[id])
	case f.checks < f.ChecksUntilDone:
		f.checks++
		fmt.Fprint(w, `{"state":"running"}`)
	default:
		fmt.Fprint(w, `{"state":"done"}`)
	}
}

func (f *ExportsFake) start(w http.ResponseWriter, r *http.Request, id string) {
	if f.Known[id] {
		w.WriteHeader(http.StatusConflict)
		return
	}
	var window struct{ From, To time.Time }
	_ = json.NewDecoder(r.Body).Decode(&window)
	f.Started = append(f.Started, window.From.Format(time.DateOnly)+"/"+window.To.Format(time.DateOnly))
	if f.Closed {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if f.Known == nil {
		f.Known = map[string]bool{}
	}
	f.Known[id] = true
	fmt.Fprint(w, `{}`)
}
