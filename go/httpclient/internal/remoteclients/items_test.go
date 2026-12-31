package remoteclients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
	"github.com/gugabfigueiredo/gg-stack/go/patterns/bulk"
)

func TestChanged(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tt := []struct {
		name           string
		api            *ChangesFake
		expectedOutput []remoteapi.Item
		expectedAsked  []string
		expectedError  error
	}{
		{
			name:           "too many for one answer - should ask for halves where needed and join them in order",
			api:            &ChangesFake{Limit: 2, At: []time.Time{from, from.Add(5 * time.Second), from.Add(6 * time.Second), from.Add(7 * time.Second)}},
			expectedOutput: []remoteapi.Item{{ID: "0"}, {ID: "1"}, {ID: "2"}, {ID: "3"}},
			expectedAsked:  []string{"00:00/00:08", "00:00/00:04", "00:04/00:08", "00:04/00:06", "00:06/00:08"},
		},
		{
			name:          "too many within the API's resolution - should fail instead of asking the same again",
			api:           &ChangesFake{Limit: 1, At: []time.Time{from, from}},
			expectedAsked: []string{"00:00/00:08", "00:00/00:04", "00:00/00:02", "00:00/00:01"},
			expectedError: errors.New("{2026-12-01 00:00:00 +0000 UTC 2026-12-01 00:00:01 +0000 UTC} can't be split any further: " +
				"remoteapi: result too large: rejected: status 400 result_too_large"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.api)
			defer srv.Close()
			client := remoteapi.NewClient(remoteapi.Options{BaseURL: srv.URL})

			output, err := Changed(context.Background(), client, timewindow.Window{From: from, To: from.Add(8 * time.Second)})
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedAsked, tc.api.Asked)
		})
	}
}

func TestSave(t *testing.T) {
	items := make([]remoteapi.Item, remoteapi.MaxSave+1)
	for i := range items {
		items[i] = remoteapi.Item{ID: fmt.Sprint(i), Name: "n"}
	}
	items[1].Name = ""
	var batches []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct{ Items []remoteapi.Item }
		_ = json.NewDecoder(r.Body).Decode(&sent)
		batches = append(batches, len(sent.Items))
		results := make([]map[string]any, len(sent.Items))
		for i, item := range sent.Items {
			results[i] = map[string]any{"status": http.StatusOK}
			if item.Name == "" {
				results[i] = map[string]any{"status": http.StatusUnprocessableEntity, "code": "name_missing"}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer srv.Close()

	output, err := Save(context.Background(), remoteapi.NewClient(remoteapi.Options{BaseURL: srv.URL}), items)
	assert.NoError(t, err)
	assert.Equal(t, bulk.Result[remoteapi.Item]{
		Accepted: append([]remoteapi.Item{items[0]}, items[2:]...),
		Rejected: []bulk.Rejection[remoteapi.Item]{{
			Item:   items[1],
			Reason: &apierror.Error{Kind: apierror.ErrRejected, Status: http.StatusUnprocessableEntity, Code: "name_missing"},
		}},
	}, output)
	assert.Equal(t, []int{remoteapi.MaxSave, 1}, batches)
}

type ChangesFake struct {
	Limit int
	At    []time.Time
	Asked []string
}

func (f *ChangesFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	from, _ := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, _ := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	f.Asked = append(f.Asked, from.Format("04:05")+"/"+to.Format("04:05"))

	var items []remoteapi.Item
	for i, at := range f.At {
		if !at.Before(from) && at.Before(to) {
			items = append(items, remoteapi.Item{ID: fmt.Sprint(i)})
		}
	}
	if len(items) > f.Limit {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"code":"result_too_large"}`)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
}
