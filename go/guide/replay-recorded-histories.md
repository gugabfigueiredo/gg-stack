# Replay recorded histories

*Valid.*

- **Problem.** A deploy changes the order in which a workflow decides things. Tests with a fresh start pass, and every workflow already running gets stuck.
- **Fits** any workflow that may be running during a deploy, and any package that decides for one: a change in `longrun` changes every workflow that uses it.
- **Costs** recorded files to keep for as long as a workflow of that age may still run. They hold inputs and results, so record them from made-up data.

**A history recorded before a change must still replay after it.** A change that alters the decisions of running workflows goes behind `workflow.GetVersion`, with a history recorded on each side of it.
[temporal/internal/copying/replay_test.go:34](../temporal/internal/copying/replay_test.go#L34)
```go
assert.NoError(t, replayer.ReplayWorkflowHistoryFromJSONFile(log.NewStructuredLogger(slog.New(slog.DiscardHandler)), path))
```
