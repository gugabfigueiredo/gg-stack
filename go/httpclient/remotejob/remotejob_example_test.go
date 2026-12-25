package remotejob_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
)

type filmLab struct {
	answers []remotejob.Status
	started []string
	checked []string
}

func (l *filmLab) start(film string) (string, error) {
	ticket := "ticket-" + string(rune('a'+len(l.started)))
	l.started = append(l.started, film)
	return ticket, nil
}

func (l *filmLab) check(ticket string) (remotejob.Status, error) {
	l.checked = append(l.checked, ticket)
	return l.answers[len(l.checked)-1], nil
}

func develop(ctx context.Context, lab *filmLab, savedTickets map[string]string, film string) error {
	if _, ok := savedTickets[film]; !ok {
		ticket, err := lab.start(film)
		if err != nil {
			return err
		}
		savedTickets[film] = ticket
	}
	check := func(context.Context) (remotejob.Status, error) { return lab.check(savedTickets[film]) }
	err := remotejob.Wait(ctx, check, func(int) time.Duration { return time.Hour })
	if errors.Is(err, remotejob.ErrFailed) {
		delete(savedTickets, film)
	}
	return err
}

func TestWait_InUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lab := &filmLab{answers: []remotejob.Status{
			{State: remotejob.Running},
			{State: remotejob.Failed, Reason: "power cut"},
			{State: remotejob.Done},
		}}
		savedTickets := map[string]string{}
		untilClosing, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
		defer cancel()

		assert.ErrorIs(t, develop(untilClosing, lab, savedTickets, "holiday"), context.DeadlineExceeded)
		assert.EqualError(t, develop(context.Background(), lab, savedTickets, "holiday"), "remote job failed: power cut")
		assert.NoError(t, develop(context.Background(), lab, savedTickets, "holiday"))

		assert.Equal(t, []string{"ticket-a", "ticket-a", "ticket-b"}, lab.checked)
		assert.Equal(t, []string{"holiday", "holiday"}, lab.started)
	})
}
