# Checkpoint, drain, continue as new

*Trial.*

- **Problem.** A workflow that runs for days fills up its history, which has a limit, and keeps running the code it started with. Continuing as new while activities are running loses what they bring back.
- **Fits** many tasks that take turns for longer than one run should last. Not a workflow that surely ends within its history.
- **Costs** some idle slots while the last turns finish, so turns must be short next to the checkpoint. How far each task got is passed on as input, so it has to stay small.

**Past the checkpoint nothing new starts, waits are cut short and what is running finishes.** Then the next run takes over. Temporal's own hint that the history is getting long counts as a checkpoint too.
[temporal/longrun/longrun.go:98](../temporal/longrun/longrun.go#L98)
```go
if r.checkpointDue() {
	r.stopWaits()
	return nil
}
```

[temporal/internal/copying/workflow.go:42](../temporal/internal/copying/workflow.go#L42)
```go
if longrun.Unfinished(folders) {
	input.Folders = folders
	return CopyOutput{}, workflow.NewContinueAsNewError(ctx, CopyWorkflow, input)
}
```
