# Cleanup that survives cancellation

*Valid.*

- **Problem.** A workflow takes something it must give back: a lock, a temporary table, a reservation. When it is cancelled, every new activity on its context is cancelled too, the cleanup included.
- **Fits** cleanup that must run however the work ended. Not a workflow that continues as new while it holds the thing: that would give it back after every run. Nor one that is terminated, where no code runs any more: what it took needs an expiry.
- **Costs** a cancelled workflow that goes on until the cleanup is done.

**The undo runs on a disconnected context, and its failure is added to the work's, not put in its place.**
[temporal/cleanup/cleanup.go:13](../temporal/cleanup/cleanup.go#L13)
```go
free, cancel := workflow.NewDisconnectedContext(ctx)
defer cancel()
if err := undo(free); err != nil {
	return errors.Join(workErr, err)
}
return workErr
```
