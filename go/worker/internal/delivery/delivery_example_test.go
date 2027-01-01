package delivery_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/worker/internal/delivery"
)

type mailbox struct {
	waiting []delivery.Message
}

func (q *mailbox) work(ctx context.Context, consumer delivery.Consumer) {
	for len(q.waiting) > 0 {
		message := q.waiting[0]
		q.waiting = q.waiting[1:]
		if decision, _ := consumer.Settle(ctx, message); decision == delivery.Redeliver {
			message.Attempt++
			q.waiting = append(q.waiting, message)
		}
	}
}

func TestConsumer_InUse(t *testing.T) {
	booked := map[string]int{}
	forAPerson := map[string]string{}
	var handled []string
	consumer := delivery.Consumer{
		Handle: func(_ context.Context, m delivery.Message) error {
			handled = append(handled, m.ID)
			seats, err := strconv.Atoi(string(m.Body))
			if err != nil {
				return fmt.Errorf("%w: unreadable seats %q", delivery.ErrPermanent, m.Body)
			}
			if seats > 10 {
				return errors.New("no room now")
			}
			booked[m.ID] = seats
			return nil
		},
		SetAside: func(_ context.Context, m delivery.Message, cause error) error {
			forAPerson[m.ID] = cause.Error()
			return nil
		},
		MaxAttempts: 3,
	}

	queue := &mailbox{waiting: []delivery.Message{
		{ID: "ana", Body: []byte("two"), Attempt: 1},
		{ID: "ben", Body: []byte("12"), Attempt: 1},
		{ID: "cleo", Body: []byte("4"), Attempt: 1},
	}}
	queue.work(t.Context(), consumer)

	assert.Equal(t, map[string]int{"cleo": 4}, booked)
	assert.Equal(t, map[string]string{
		"ana": `permanent failure: unreadable seats "two"`,
		"ben": "no room now",
	}, forAPerson)
	assert.Equal(t, []string{"ana", "ben", "cleo", "ben", "ben"}, handled)
}
