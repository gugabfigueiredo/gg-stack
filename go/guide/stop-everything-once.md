# Stop everything once

*Valid.*

- **Problem.** One of many running activities finds out that none of them can succeed. The others keep trying, and when they are cancelled their "canceled" errors bury the reason.
- **Fits** a failure that all the work shares. Not the failure of one item, which mustn't stop the rest.
- **Costs** work cut off halfway, which must be safe to leave there.

**The first reason cancels the work and is the one reported.** Only the work's own context is cancelled, so the workflow can still save and answer.
[temporal/stopping/stopper.go:26](../temporal/stopping/stopper.go#L26)
```go
if s.stopped {
	return false
}
s.stopped, s.reason = true, reason
s.cancel()
```
