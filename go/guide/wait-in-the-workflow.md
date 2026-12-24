# Wait in the workflow

*Trial.*

- **Problem.** The work has to stop for minutes or hours: something is busy, or an allowance is spent. An activity that sleeps holds a worker's slot all that time, and one that fails uses up its attempts.
- **Fits** waits longer than an activity's own retries should cover. For a few seconds, let the retry policy do it.
- **Costs** an activity that has to return how far it got, so that the next one can go on.

**An activity takes a turn and says when to come back; the workflow waits on a timer.** The timer costs nothing and survives a restart.
[temporal/turns/turns.go:39](../temporal/turns/turns.go#L39)
```go
if err := workflow.Sleep(ctx, turn.ResumeAt.Sub(workflow.Now(ctx))); err != nil {
	return progress, err
}
```

**A turn that neither moved nor asked to wait is an error.** The next one would do the same, forever.
[temporal/turns/turns.go:22](../temporal/turns/turns.go#L22)
```go
return !t.Done && t.Progress == from && !t.ResumeAt.After(now)
```
