package remoteapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
	"github.com/gugabfigueiredo/gg-stack/go/patterns/bulk"
)

func TestClient_Changed(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const path = "/items/changed?from=2026-12-01T00%3A00%3A00Z&to=2026-12-02T00%3A00%3A00Z"

	tt := []struct {
		name           string
		response       response
		expectedOutput []Item
		expectedKind   error
		expectedError  error
	}{
		{
			name:           "small enough - should return the items",
			response:       response{body: `{"items":[{"id":"a"}]}`},
			expectedOutput: []Item{{ID: "a"}},
		},
		{
			name:          "too large - should return ErrTooLarge",
			response:      response{status: http.StatusBadRequest, body: `{"code":"result_too_large"}`},
			expectedKind:  ErrTooLarge,
			expectedError: errors.New("remoteapi: result too large: rejected: status 400 result_too_large"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(map[string]response{path: tc.response}))
			defer srv.Close()

			output, err := NewClient(Options{BaseURL: srv.URL}).
				Changed(context.Background(), timewindow.Window{From: from, To: from.AddDate(0, 0, 1)})
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
				assert.ErrorIs(t, err, tc.expectedKind)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestClient_SaveItems(t *testing.T) {
	items := []Item{{ID: "a"}, {ID: "b"}, {ID: "c"}}

	tt := []struct {
		name           string
		response       response
		expectedOutput bulk.Result[Item]
		expectedError  error
	}{
		{
			name: "a different answer for each - should sort them by what became of them",
			response: response{body: `{"results":[
				{"status":200},
				{"status":422,"code":"name_missing","message":"name is required"},
				{"status":503,"code":"not_attempted"}
			]}`},
			expectedOutput: bulk.Result[Item]{
				Accepted: []Item{{ID: "a"}},
				Rejected: []bulk.Rejection[Item]{{
					Item:   Item{ID: "b"},
					Reason: &apierror.Error{Kind: apierror.ErrRejected, Status: 422, Code: "name_missing", Message: "name is required"},
				}},
				Unprocessed: []Item{{ID: "c"}},
			},
		},
		{
			name:          "fewer results than items - should fail instead of guessing which is which",
			response:      response{body: `{"results":[{"status":200}]}`},
			expectedError: errors.New("remoteapi: unknown failure: 1 results for 3 items"),
		},
		{
			name:          "whole call refused - should return the refusal",
			response:      response{status: http.StatusTooManyRequests},
			expectedError: fmt.Errorf("remoteapi: %w: status 429", apierror.ErrThrottled),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(map[string]response{"/items": tc.response}))
			defer srv.Close()

			output, err := NewClient(Options{BaseURL: srv.URL}).SaveItems(context.Background(), items)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}
