package remotejob_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
)

type firing struct {
	number int
	pots   []string
}

type savedShelf struct {
	waiting   []string
	next      *firing
	number    int
	startedIn map[string]string
}

func (s *savedShelf) saveNext() {
	s.number++
	s.next = &firing{number: s.number, pots: s.waiting}
	s.waiting = nil
}

func (s *savedShelf) putBack() {
	s.waiting = append(s.next.pots, s.waiting...)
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
	id, err := kiln(s.next.pots).Start(ctx, fmt.Sprintf("firing-%d", s.next.number))
	if errors.Is(err, remotejob.ErrFailed) {
		s.putBack()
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
	shelf := &savedShelf{waiting: []string{"bowl"}, startedIn: map[string]string{}}

	assert.EqualError(t, shelf.fire(context.Background(), kiln), "job firing-1-1: remote job failed: too full")
	assert.NoError(t, shelf.fire(context.Background(), kiln))
	assert.Equal(t, map[string]string{"bowl": "firing-2-1"}, shelf.startedIn)
}
