# Resume from the heartbeat

*Valid.*

- **Problem.** An activity works for an hour and its worker is restarted. The next attempt starts from the beginning, and with enough restarts it never ends.
- **Fits** long work made of steps. Not a single call that can't be cut in pieces, nor progress that must outlive the activity: once it runs out of attempts, its heartbeats are gone, so [save that yourself](save-progress-after-the-work.md).
- **Costs** progress small enough to send every time. Heartbeats are sent in groups, so the last few steps may run again and must be harmless to repeat.

**The heartbeat carries the progress, and a new attempt starts from it.** Progress that can't be read is an error, not a reason to start over.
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
