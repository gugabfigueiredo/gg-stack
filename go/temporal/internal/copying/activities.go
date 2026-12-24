package copying

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/resume"
	"github.com/gugabfigueiredo/gg-stack/go/temporal/turns"
)

const (
	defaultTurnTime = 10 * time.Minute
	defaultMinWait  = time.Second
)

type Deps struct {
	Storage  Storage
	TurnTime time.Duration
	MinWait  time.Duration
	Now      func() time.Time
}

type Activities struct {
	deps Deps
}

func NewActivities(deps Deps) *Activities {
	if deps.TurnTime <= 0 {
		deps.TurnTime = defaultTurnTime
	}
	if deps.MinWait <= 0 {
		deps.MinWait = defaultMinWait
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Activities{deps: deps}
}

type CopyFilesInput struct {
	Folder string
	After  string
}

// CopyFiles copies files until the folder ends, the storage is busy or its turn is over.
func (a *Activities) CopyFiles(ctx context.Context, input CopyFilesInput) (turns.Turn[string], error) {
	stopAt := a.deps.Now().Add(a.deps.TurnTime)
	start := turns.Turn[string]{Progress: input.After}

	return resume.Run(ctx, start, func(ctx context.Context, turn turns.Turn[string]) (turns.Turn[string], bool, error) {
		file, err := a.deps.Storage.CopyNext(ctx, input.Folder, turn.Progress)
		if busy, ok := errors.AsType[*BusyError](err); ok {
			turn.ResumeAt = a.deps.Now().Add(max(busy.Wait, a.deps.MinWait))
			return turn, false, nil
		}
		if err != nil {
			return turn, false, fmt.Errorf("copy %s after %q: %w", input.Folder, turn.Progress, err)
		}
		if file == "" {
			turn.Done = true
			return turn, false, nil
		}
		turn.Progress = file
		return turn, a.deps.Now().Before(stopAt), nil
	})
}
