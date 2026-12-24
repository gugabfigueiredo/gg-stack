package stopping

import "go.temporal.io/sdk/workflow"

// Stopper cancels everything started on its Context at once, and keeps the first reason to do so.
type Stopper struct {
	ctx     workflow.Context
	cancel  workflow.CancelFunc
	stopped bool
	reason  string
}

// New returns a Stopper for work under ctx. The rest of ctx is never cancelled by it.
func New(ctx workflow.Context) *Stopper {
	inner, cancel := workflow.WithCancel(ctx)
	return &Stopper{ctx: inner, cancel: cancel}
}

// Context is the one to start the work on.
func (s *Stopper) Context() workflow.Context {
	return s.ctx
}

// Stop cancels the work. Only the first call counts; it reports whether this was the one.
func (s *Stopper) Stop(reason string) bool {
	if s.stopped {
		return false
	}
	s.stopped, s.reason = true, reason
	s.cancel()
	return true
}

// Reason is empty when nothing called Stop, also when the whole workflow was cancelled.
func (s *Stopper) Reason() string {
	return s.reason
}
