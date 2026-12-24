package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRun_InvalidConfig(t *testing.T) {
	t.Setenv("BOOKMARKS_REFRESH_BATCH", "0")
	assert.EqualError(t, run(), `config: BOOKMARKS_REFRESH_BATCH must be a positive integer, got "0"`)
}

func TestWork(t *testing.T) {
	tt := []struct {
		name             string
		lists            []Answer
		expectedMessages []string
	}{
		{
			name:             "a title is missing - should refresh it and log how many",
			lists:            []Answer{{Status: http.StatusOK, Untitled: true}, {Status: http.StatusOK, Last: true}},
			expectedMessages: []string{"worker started", "titles refreshed", "worker stopping"},
		},
		{
			name:             "nothing to refresh - should stay quiet",
			lists:            []Answer{{Status: http.StatusOK}, {Status: http.StatusOK, Last: true}},
			expectedMessages: []string{"worker started", "worker stopping"},
		},
		{
			name:             "a refresh fails - should log it and try again at the next tick",
			lists:            []Answer{{Status: http.StatusBadGateway}, {Status: http.StatusOK, Untitled: true}, {Status: http.StatusOK, Last: true}},
			expectedMessages: []string{"worker started", "title refresh failed", "titles refreshed", "worker stopping"},
		},
		{
			name:             "stopped during a refresh - should not log it as a failure",
			lists:            []Answer{{Last: true, Hang: true}},
			expectedMessages: []string{"worker started", "worker stopping"},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()

			page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, "<title>Go</title>")
			}))
			defer page.Close()

			asked := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				answer := tc.lists[min(asked, len(tc.lists)-1)]
				asked++
				if answer.Last {
					stop()
				}
				if answer.Hang {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(answer.Status)
				if answer.Untitled {
					fmt.Fprintf(w, `[{"id":1,"url":%q}]`, page.URL)
					return
				}
				fmt.Fprint(w, `[]`)
			}))
			defer api.Close()

			messages := &MessagesStub{}
			cfg := config{
				APIURL: api.URL, FetchTimeout: time.Second, Interval: time.Millisecond,
				Batch: 5, FirstRetry: time.Minute, MaxRetry: time.Hour,
			}
			work(ctx, cfg, slog.New(messages))
			assert.Equal(t, tc.expectedMessages, messages.Logged)
		})
	}
}

type Answer struct {
	Status   int
	Untitled bool
	Last     bool
	Hang     bool
}

type MessagesStub struct {
	slog.Handler

	mu     sync.Mutex
	Logged []string
}

func (m *MessagesStub) Enabled(ctx context.Context, level slog.Level) bool {
	return true
}

func (m *MessagesStub) Handle(ctx context.Context, record slog.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Logged = append(m.Logged, record.Message)
	return nil
}
