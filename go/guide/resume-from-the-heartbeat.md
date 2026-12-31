# Resume from the heartbeat

*Valid.* Specializes [Save progress after the work](save-progress-after-the-work.md) for progress inside one Temporal activity.

- **Problem.** An activity works for an hour and its worker is restarted. The next attempt starts from the beginning, and with enough restarts it never ends.
- **Fits** long work made of steps. Not a single call that can't be cut in pieces, nor progress that must outlive the activity: once it runs out of attempts, its heartbeats are gone, so save that yourself.
- **Costs** progress small enough to send every time. Heartbeats are sent in groups, so the last few steps may run again and must be harmless to repeat.

**The heartbeat carries the progress, and a new attempt starts from it.**
[temporal/resume/resume.go:17](../temporal/resume/resume.go#L17)
```go
if activity.HasHeartbeatDetails(ctx) {
	var last P
	if err := activity.GetHeartbeatDetails(ctx, &last); err != nil {
		return none, fmt.Errorf("read progress: %w", err)
	}
	progress = last
}
```

## What goes wrong

| Failure | Here | Shown by |
|---|---|---|
| recorded though it failed | a heartbeat is sent only after its step returned without an error | `a step fails` |
| recorded past a hole | steps run one after another, and the first that fails ends the attempt | `a step fails` |
| recorded from another list | what the step returns is recorded, so it returns the position after its own work, never one it looked up again | `first attempt` |
| unreadable taken for new | a heartbeat that can't be read fails the attempt | `unreadable heartbeat` |
