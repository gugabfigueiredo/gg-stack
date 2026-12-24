package delivery

import (
	"context"
	"errors"
	"fmt"
)

// ErrPermanent marks a failure that every delivery of the message would repeat, such as a body nobody can read.
var ErrPermanent = errors.New("permanent failure")

// Message is one delivery. Attempt counts the deliveries of the same message, starting at one.
type Message struct {
	ID      string
	Body    []byte
	Attempt int
}

// Decision is what the queue has to be told about a delivery.
type Decision int

const (
	Redeliver Decision = iota
	Ack
)

// Consumer settles deliveries. Handle must bear seeing a message twice. SetAside keeps one that
// won't be tried again where a person can find it. Without MaxAttempts only the queue sets a limit.
type Consumer struct {
	Handle      func(ctx context.Context, m Message) error
	SetAside    func(ctx context.Context, m Message, cause error) error
	MaxAttempts int
}

// Settle handles one delivery and decides what happens to the message.
// The error is for the log: the decision already takes it into account.
func (c Consumer) Settle(ctx context.Context, m Message) (Decision, error) {
	err := c.Handle(ctx, m)
	if err == nil {
		return Ack, nil
	}
	if ctx.Err() != nil {
		// WHY: a handler cut off by a shutdown says nothing about the message, not even on its last attempt.
		return Redeliver, err
	}
	if !errors.Is(err, ErrPermanent) && !c.lastAttempt(m) {
		return Redeliver, err
	}
	if asideErr := c.SetAside(ctx, m, err); asideErr != nil {
		return Redeliver, errors.Join(err, fmt.Errorf("set message %s aside: %w", m.ID, asideErr))
	}
	return Ack, err
}

func (c Consumer) lastAttempt(m Message) bool {
	return c.MaxAttempts > 0 && m.Attempt >= c.MaxAttempts
}
