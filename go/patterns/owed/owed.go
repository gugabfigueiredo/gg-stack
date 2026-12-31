package owed

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	defaultBatch   = 100
	defaultTimeout = 10 * time.Second
)

// ErrRefused marks an answer that every sending of the message would get again.
var ErrRefused = errors.New("refused for good")

// Message is what another system has to be told. Its ID is given when it is saved, and stays the same however often it is sent.
type Message struct {
	ID   string
	Body []byte
}

// Store holds the messages, each saved in the transaction of the change it tells about.
// None of its methods may change a sent message, or fail because of what a cause says: clean and shorten it.
type Store interface {
	// Unsent returns messages neither sent nor set aside, the one whose turn came first at the front.
	Unsent(ctx context.Context, limit int) ([]Message, error)
	MarkSent(ctx context.Context, id string) error
	// TryLater puts the message behind those waiting now, and ahead of those still to come.
	TryLater(ctx context.Context, id string, cause error) error
	SetAside(ctx context.Context, id string, cause error) error
}

// Sender sends what is owed. A lost answer or a crash sends a message again, so whoever gets it must recognise its ID.
// Timeout is for each message, so a silent receiver holds up a run for Batch times as long at most.
type Sender struct {
	Store   Store
	Send    func(ctx context.Context, m Message) error
	Batch   int
	Timeout time.Duration
}

// Report counts what became of a batch.
type Report struct {
	Sent     int
	Waiting  int
	SetAside int
}

// Run sends one batch. Its error means that the store failed or ctx ended; what wasn't settled goes again next time.
// End ctx only to stop: a message cut off by it keeps its turn. To shorten a run, lower Batch or Timeout.
func (s Sender) Run(ctx context.Context) (Report, error) {
	if s.Batch <= 0 {
		s.Batch = defaultBatch
	}
	if s.Timeout <= 0 {
		s.Timeout = defaultTimeout
	}
	messages, err := s.Store.Unsent(ctx, s.Batch)
	if err != nil {
		return Report{}, fmt.Errorf("read unsent messages: %w", err)
	}

	var report Report
	for _, m := range messages {
		if err := s.settle(ctx, m, &report); err != nil {
			return report, fmt.Errorf("message %s: %w", m.ID, err)
		}
	}
	return report, nil
}

func (s Sender) settle(ctx context.Context, m Message, report *Report) error {
	err := s.sendInTime(ctx, m)
	switch {
	case err == nil:
		if err := s.Store.MarkSent(ctx, m.ID); err != nil {
			return fmt.Errorf("mark as sent: %w", err)
		}
		report.Sent++
	case ctx.Err() != nil:
		return fmt.Errorf("send: %w", err)
	case errors.Is(err, ErrRefused):
		if err := s.Store.SetAside(ctx, m.ID, err); err != nil {
			return fmt.Errorf("set aside: %w", err)
		}
		report.SetAside++
	default:
		if err := s.Store.TryLater(ctx, m.ID, err); err != nil {
			return fmt.Errorf("try later: %w", err)
		}
		report.Waiting++
	}
	return nil
}

func (s Sender) sendInTime(ctx context.Context, m Message) error {
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	return s.Send(ctx, m)
}
