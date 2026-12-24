package longrun

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/fanout"
	"github.com/gugabfigueiredo/gg-stack/go/temporal/turns"
)

const defaultCheckpointEvery = 12 * time.Hour

// Task is how far one task got. It is finished when it is Done or Failed says why it won't go on.
type Task[P comparable] struct {
	Name     string
	Progress P
	ResumeAt time.Time `json:",omitzero"`
	Done     bool      `json:",omitzero"`
	Failed   string    `json:",omitzero"`
}

// Start runs one turn of a task: an activity that returns a turns.Turn.
type Start[P comparable] func(workflow.Context, Task[P]) workflow.Future

// Options limits how many turns run at once, and for how long before a new run should take over.
type Options struct {
	Limit           int
	CheckpointEvery time.Duration
}

// Run gives every task its turns until all are finished or the checkpoint has come, and returns how far each got.
// While Unfinished, the workflow should continue as new with what Run returned.
func Run[P comparable](ctx workflow.Context, tasks []Task[P], opts Options, start Start[P]) ([]Task[P], error) {
	if opts.CheckpointEvery <= 0 {
		opts.CheckpointEvery = defaultCheckpointEvery
	}
	r := &run[P]{
		ctx:          ctx,
		tasks:        slices.Clone(tasks),
		work:         fanout.NewGroup(ctx, opts.Limit),
		start:        start,
		checkpointAt: workflow.Now(ctx).Add(opts.CheckpointEvery),
	}
	r.waitCtx, r.stopWaits = workflow.WithCancel(ctx)
	defer r.stopWaits()

	for i := range r.tasks {
		if !r.tasks[i].finished() {
			r.resume(&r.tasks[i])
		}
	}
	r.work.Wait(ctx)
	return r.tasks, ctx.Err()
}

// Unfinished reports whether any task still has work left.
func Unfinished[P comparable](tasks []Task[P]) bool {
	return slices.ContainsFunc(tasks, func(t Task[P]) bool { return !t.finished() })
}

func (t Task[P]) finished() bool {
	return t.Done || t.Failed != ""
}

type run[P comparable] struct {
	ctx          workflow.Context
	tasks        []Task[P]
	work         *fanout.Group
	start        Start[P]
	checkpointAt time.Time
	waitCtx      workflow.Context
	stopWaits    workflow.CancelFunc
}

func (r *run[P]) resume(t *Task[P]) {
	until := t.ResumeAt
	if until.After(r.checkpointAt) {
		until = r.checkpointAt
	}
	wait := until.Sub(workflow.Now(r.ctx))
	if wait <= 0 {
		r.queue(t)
		return
	}
	r.work.Add(workflow.NewTimer(r.waitCtx, wait), func(workflow.Future) { r.queue(t) })
}

func (r *run[P]) queue(t *Task[P]) {
	r.work.Queue(func() workflow.Future {
		if r.ctx.Err() != nil {
			return nil
		}
		if r.checkpointDue() {
			r.stopWaits()
			return nil
		}
		return r.start(r.ctx, *t)
	}, func(f workflow.Future) { r.advance(t, f) })
}

func (r *run[P]) checkpointDue() bool {
	return r.waitCtx.Err() != nil ||
		!workflow.Now(r.ctx).Before(r.checkpointAt) ||
		workflow.GetInfo(r.ctx).GetContinueAsNewSuggested()
}

func (r *run[P]) advance(t *Task[P], f workflow.Future) {
	var turn turns.Turn[P]
	if err := f.Get(r.ctx, &turn); err != nil {
		if r.ctx.Err() == nil {
			// WHY: an error may carry no message, and an empty Failed reads as unfinished, which would restart the workflow forever.
			t.Failed = cmp.Or(reason(err), "turn failed without a message")
		}
		return
	}
	if turn.Stalled(t.Progress, workflow.Now(r.ctx)) {
		t.Failed = turns.ErrStalled.Error()
		return
	}
	t.Progress, t.Done, t.ResumeAt = turn.Progress, turn.Done, turn.ResumeAt
	if !t.Done {
		r.resume(t)
	}
}

func reason(err error) string {
	if cause, ok := errors.AsType[*temporal.ApplicationError](err); ok {
		return cause.Message()
	}
	if activity, ok := errors.AsType[*temporal.ActivityError](err); ok {
		return activity.Unwrap().Error()
	}
	return err.Error()
}
