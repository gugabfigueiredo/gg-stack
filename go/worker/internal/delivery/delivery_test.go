package delivery

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConsumer_Settle(t *testing.T) {
	errDown := errors.New("database down")
	errUnreadable := fmt.Errorf("decode body: %w", ErrPermanent)
	errAsideDown := errors.New("disk full")

	tt := []struct {
		name               string
		attempt            int
		maxAttempts        int
		stopping           bool
		handleError        error
		aside              *AsideStub
		expectedOutput     Decision
		expectedCalledWith []error
		expectedError      error
	}{
		{
			name:           "handled - should ack",
			attempt:        1,
			maxAttempts:    3,
			aside:          &AsideStub{},
			expectedOutput: Ack,
		},
		{
			name:           "passing failure - should redeliver",
			attempt:        2,
			maxAttempts:    3,
			handleError:    errDown,
			aside:          &AsideStub{},
			expectedOutput: Redeliver,
			expectedError:  errDown,
		},
		{
			name:               "permanent failure on the first attempt - should set it aside and ack",
			attempt:            1,
			maxAttempts:        3,
			handleError:        errUnreadable,
			aside:              &AsideStub{},
			expectedOutput:     Ack,
			expectedCalledWith: []error{errUnreadable},
			expectedError:      errUnreadable,
		},
		{
			name:               "passing failure on the last attempt - should set it aside and ack",
			attempt:            3,
			maxAttempts:        3,
			handleError:        errDown,
			aside:              &AsideStub{},
			expectedOutput:     Ack,
			expectedCalledWith: []error{errDown},
			expectedError:      errDown,
		},
		{
			name:               "can't be set aside - should redeliver instead of losing it",
			attempt:            1,
			maxAttempts:        3,
			handleError:        errUnreadable,
			aside:              &AsideStub{Error: errAsideDown},
			expectedOutput:     Redeliver,
			expectedCalledWith: []error{errUnreadable},
			expectedError:      errors.Join(errUnreadable, fmt.Errorf("set message m1 aside: %w", errAsideDown)),
		},
		{
			name:           "shutdown during the last attempt - should redeliver",
			attempt:        3,
			maxAttempts:    3,
			stopping:       true,
			handleError:    context.Canceled,
			aside:          &AsideStub{},
			expectedOutput: Redeliver,
			expectedError:  context.Canceled,
		},
		{
			name:           "no limit - should leave it to the queue",
			attempt:        100,
			handleError:    errDown,
			aside:          &AsideStub{},
			expectedOutput: Redeliver,
			expectedError:  errDown,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			consumer := Consumer{
				Handle: func(context.Context, Message) error {
					if tc.stopping {
						cancel()
					}
					return tc.handleError
				},
				SetAside:    tc.aside.SetAside,
				MaxAttempts: tc.maxAttempts,
			}

			output, err := consumer.Settle(ctx, Message{ID: "m1", Attempt: tc.attempt})
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCalledWith, tc.aside.SetAsideCalledWith)
		})
	}
}

type AsideStub struct {
	Error              error
	SetAsideCalledWith []error
}

func (s *AsideStub) SetAside(ctx context.Context, m Message, cause error) error {
	s.SetAsideCalledWith = append(s.SetAsideCalledWith, cause)
	return s.Error
}
