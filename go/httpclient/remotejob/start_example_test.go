package remotejob_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
)

type firing struct {
	number    int
	pots      []string
	createdAt time.Time
}

type savedShelf struct {
	waiting     []string
	next        *firing
	number      int
	startedIn   map[string]string
	quarantined []firing
	unknown     []firing
	retention   time.Duration
	now         func() time.Time
}

func (s *savedShelf) currentTime() time.Time {
	if s.now == nil {
		return time.Now()
	}
	return s.now()
}

func (s *savedShelf) saveNext() {
	s.number++
	s.next = &firing{number: s.number, pots: s.waiting, createdAt: s.currentTime()}
	s.waiting = nil
}

func (s *savedShelf) quarantine() {
	s.quarantined = append(s.quarantined, *s.next)
	s.next = nil
}

func (s *savedShelf) freezeUnknown() {
	s.unknown = append(s.unknown, *s.next)
	s.next = nil
}

func (s *savedShelf) started(id string) {
	for _, pot := range s.next.pots {
		s.startedIn[pot] = id
	}
	s.next = nil
}

func (s *savedShelf) fire(ctx context.Context, kiln func(pots []string) remotejob.Starter) error {
	if s.next == nil && len(s.waiting) == 0 {
		return nil
	}
	if s.next == nil {
		s.saveNext()
	}
	if s.retention > 0 && s.currentTime().Sub(s.next.createdAt) > s.retention {
		s.freezeUnknown()
		return remotejob.ErrOutcomeUnknown
	}
	id, err := kiln(s.next.pots).Start(ctx, fmt.Sprintf("firing-%d", s.next.number))
	if errors.Is(err, remotejob.ErrFailed) {
		s.quarantine()
		return err
	}
	if err != nil {
		return err
	}
	s.started(id)
	return nil
}

func TestStarter_InUse(t *testing.T) {
	jobs := &remotejob.JobsFake{LoseAnswer: errors.New("connection reset")}
	var loads [][]string
	kiln := func(pots []string) remotejob.Starter {
		submit := func(ctx context.Context, id string) error {
			err := jobs.Submit(ctx, id)
			if !errors.Is(err, remotejob.ErrExists) {
				loads = append(loads, pots)
			}
			return err
		}
		return remotejob.Starter{Submit: submit, Check: jobs.Check}
	}
	ctx := context.Background()
	shelf := &savedShelf{waiting: []string{"bowl", "cup"}, startedIn: map[string]string{}}

	assert.EqualError(t, shelf.fire(ctx, kiln), "submit job firing-1-1: connection reset")

	jobs.LoseAnswer = nil
	shelf.waiting = append(shelf.waiting, "vase")
	assert.NoError(t, shelf.fire(ctx, kiln))
	assert.NoError(t, shelf.fire(ctx, kiln))

	assert.Equal(t, [][]string{{"bowl", "cup"}, {"vase"}}, loads)
	assert.Equal(t, map[string]string{"bowl": "firing-1-1", "cup": "firing-1-1", "vase": "firing-2-1"}, shelf.startedIn)
}

func TestStarter_InUse_Failed(t *testing.T) {
	jobs := &remotejob.JobsFake{Jobs: map[string]remotejob.Status{
		"firing-1-1": {State: remotejob.Failed, Reason: "too full"},
	}}
	kiln := func([]string) remotejob.Starter {
		return remotejob.Starter{Submit: jobs.Submit, Check: jobs.Check}
	}
	t0 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	shelf := &savedShelf{waiting: []string{"bowl"}, startedIn: map[string]string{}, now: func() time.Time { return t0 }}

	assert.EqualError(t, shelf.fire(context.Background(), kiln), "job firing-1-1: remote job failed: too full")
	assert.NoError(t, shelf.fire(context.Background(), kiln))
	assert.Equal(t, map[string]string{}, shelf.startedIn)
	assert.Equal(t, []firing{{number: 1, pots: []string{"bowl"}, createdAt: t0}}, shelf.quarantined)
}

func TestStarter_InUse_RetentionExpired(t *testing.T) {
	jobs := &remotejob.JobsFake{LoseAnswer: errors.New("connection reset")}
	kiln := func([]string) remotejob.Starter {
		return remotejob.Starter{Submit: jobs.Submit, Check: jobs.Check}
	}
	clock := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	shelf := &savedShelf{
		waiting:   []string{"bowl"},
		startedIn: map[string]string{},
		retention: 24 * time.Hour,
		now:       func() time.Time { return clock },
	}

	assert.EqualError(t, shelf.fire(context.Background(), kiln), "submit job firing-1-1: connection reset")

	jobs.LoseAnswer = nil
	clock = clock.Add(25 * time.Hour)
	assert.EqualError(t, shelf.fire(context.Background(), kiln), remotejob.ErrOutcomeUnknown.Error())
	assert.Equal(t, []string{"firing-1-1"}, jobs.Started)
	assert.Equal(t, []firing{{number: 1, pots: []string{"bowl"}, createdAt: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}}, shelf.unknown)
}
