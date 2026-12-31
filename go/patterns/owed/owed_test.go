package owed

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSender_Run(t *testing.T) {
	tt := []struct {
		name           string
		store          *StoreStub
		answers        map[string]error
		expectedOutput Report
		expectedAsked  []string
		expectedStore  []string
		expectedError  string
	}{
		{
			name:           "receiver takes them - should mark each as sent after sending it",
			store:          &StoreStub{UnsentOutput: messages("a", "b")},
			expectedOutput: Report{Sent: 2},
			expectedAsked:  []string{"a", "b"},
			expectedStore:  []string{"sent a", "sent b"},
		},
		{
			name:  "nothing is owed - should send nothing",
			store: &StoreStub{},
		},
		{
			name:           "one refused for good - should set it aside with the reason and go on",
			store:          &StoreStub{UnsentOutput: messages("a", "b")},
			answers:        map[string]error{"a": fmt.Errorf("%w: no such patient", ErrRefused)},
			expectedOutput: Report{Sent: 1, SetAside: 1},
			expectedAsked:  []string{"a", "b"},
			expectedStore:  []string{"aside a: refused for good: no such patient", "sent b"},
		},
		{
			name:           "one without an answer - should keep it for later and go on",
			store:          &StoreStub{UnsentOutput: messages("a", "b")},
			answers:        map[string]error{"a": errors.New("timeout")},
			expectedOutput: Report{Sent: 1, Waiting: 1},
			expectedAsked:  []string{"a", "b"},
			expectedStore:  []string{"later a: timeout", "sent b"},
		},
		{
			name:          "messages can't be read - should return the error",
			store:         &StoreStub{UnsentError: errors.New("no connection")},
			expectedError: "read unsent messages: no connection",
		},
		{
			name:          "sent but not marked - should stop, to send it again next time",
			store:         &StoreStub{UnsentOutput: messages("a", "b"), SettleError: errors.New("disk full")},
			expectedAsked: []string{"a"},
			expectedStore: []string{"sent a"},
			expectedError: "message a: mark as sent: disk full",
		},
		{
			name:          "refused but not set aside - should stop with the error",
			store:         &StoreStub{UnsentOutput: messages("a", "b"), SettleError: errors.New("disk full")},
			answers:       map[string]error{"a": ErrRefused},
			expectedAsked: []string{"a"},
			expectedStore: []string{"aside a: refused for good"},
			expectedError: "message a: set aside: disk full",
		},
		{
			name:          "no answer and not saved - should stop with the error",
			store:         &StoreStub{UnsentOutput: messages("a", "b"), SettleError: errors.New("disk full")},
			answers:       map[string]error{"a": errors.New("timeout")},
			expectedAsked: []string{"a"},
			expectedStore: []string{"later a: timeout"},
			expectedError: "message a: try later: disk full",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var asked []string
			output, err := Sender{Store: tc.store, Send: func(_ context.Context, m Message) error {
				asked = append(asked, m.ID)
				return tc.answers[m.ID]
			}}.Run(t.Context())

			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedAsked, asked)
			assert.Equal(t, tc.expectedStore, tc.store.Settled)
		})
	}
}

func TestSender_Run_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	store := &StoreStub{UnsentOutput: messages("a", "b")}
	output, err := Sender{Store: store, Send: func(ctx context.Context, _ Message) error {
		cancel()
		return fmt.Errorf("%w: %w", ErrRefused, ctx.Err())
	}}.Run(ctx)

	require.EqualError(t, err, "message a: send: refused for good: context canceled")
	assert.Equal(t, Report{}, output)
	assert.Empty(t, store.Settled)
}

func TestSender_Run_Silent(t *testing.T) {
	tt := []struct {
		name         string
		timeout      time.Duration
		expectedWait time.Duration
	}{
		{name: "receiver silent - should give up after the default time and go on", expectedWait: defaultTimeout},
		{name: "receiver silent, time set - should give up after that and go on", timeout: time.Second, expectedWait: time.Second},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				store := &StoreStub{UnsentOutput: messages("silent", "good")}
				output, err := Sender{Store: store, Timeout: tc.timeout, Send: func(ctx context.Context, m Message) error {
					if m.ID == "silent" {
						<-ctx.Done()
					}
					return ctx.Err()
				}}.Run(t.Context())

				require.NoError(t, err)
				assert.Equal(t, Report{Sent: 1, Waiting: 1}, output)
				assert.Equal(t, []string{"later silent: context deadline exceeded", "sent good"}, store.Settled)
				assert.Equal(t, tc.expectedWait, time.Since(start))
			})
		})
	}
}

func TestSender_Run_Batch(t *testing.T) {
	tt := []struct {
		name          string
		batch         int
		expectedLimit int
	}{
		{name: "size not set - should use the default", expectedLimit: defaultBatch},
		{name: "size set - should ask for that many", batch: 5, expectedLimit: 5},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			store := &StoreStub{}
			_, err := Sender{Store: store, Batch: tc.batch}.Run(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tc.expectedLimit, store.UnsentCalledWith)
		})
	}
}

func messages(ids ...string) []Message {
	var out []Message
	for _, id := range ids {
		out = append(out, Message{ID: id})
	}
	return out
}

type StoreStub struct {
	UnsentOutput     []Message
	UnsentError      error
	UnsentCalledWith int
	SettleError      error
	Settled          []string
}

func (s *StoreStub) Unsent(_ context.Context, limit int) ([]Message, error) {
	s.UnsentCalledWith = limit
	return s.UnsentOutput, s.UnsentError
}

func (s *StoreStub) MarkSent(_ context.Context, id string) error {
	return s.settle("sent " + id)
}

func (s *StoreStub) TryLater(_ context.Context, id string, cause error) error {
	return s.settle(fmt.Sprintf("later %s: %v", id, cause))
}

func (s *StoreStub) SetAside(_ context.Context, id string, cause error) error {
	return s.settle(fmt.Sprintf("aside %s: %v", id, cause))
}

func (s *StoreStub) settle(what string) error {
	s.Settled = append(s.Settled, what)
	return s.SettleError
}
