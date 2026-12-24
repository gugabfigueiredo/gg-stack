package fanout

import "go.temporal.io/sdk/workflow"

// Group runs a workflow's futures on one selector, so every callback runs alone and may add more work.
type Group struct {
	selector workflow.Selector
	limit    int
	running  int
	pending  int
	queue    []task
}

type task struct {
	start func() workflow.Future
	done  func(workflow.Future)
}

// NewGroup returns a Group that runs at most limit queued tasks at a time.
func NewGroup(ctx workflow.Context, limit int) *Group {
	return &Group{selector: workflow.NewSelector(ctx), limit: max(limit, 1)}
}

// Add calls done when a future that already runs is ready. It takes no slot.
func (g *Group) Add(future workflow.Future, done func(workflow.Future)) {
	g.pending++
	g.selector.AddFuture(future, func(f workflow.Future) {
		g.pending--
		done(f)
	})
}

// Queue starts a task when a slot is free, first come first served.
// A start that returns nil gives its turn away, and done is not called.
func (g *Group) Queue(start func() workflow.Future, done func(workflow.Future)) {
	g.queue = append(g.queue, task{start: start, done: done})
	g.fill()
}

// Wait returns when nothing is running or queued, including what callbacks added.
func (g *Group) Wait(ctx workflow.Context) {
	for g.pending > 0 {
		g.selector.Select(ctx)
	}
}

func (g *Group) fill() {
	for g.running < g.limit && len(g.queue) > 0 {
		next := g.queue[0]
		g.queue = g.queue[1:]

		g.running++
		future := next.start()
		if future == nil {
			g.running--
			continue
		}
		g.Add(future, func(f workflow.Future) {
			g.running--
			next.done(f)
			g.fill()
		})
	}
}
