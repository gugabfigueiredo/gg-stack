# Remote job

*Trial.*

- **Problem.** The API answers "started" and has the result minutes or hours later. A client method that waits for it holds its caller, can't be resumed after a restart, and fixes the pace of checking for everyone.
- **Fits** work the API gives an id to. Not a slow request that answers on the same connection.
- **Costs** three calls instead of one, and an id to keep. Save it before waiting, or submit once, or a restart starts the job again.

**The client starts, checks and fetches, and returns at once each time; the caller owns the wait.** A program that can stay around uses `remotejob.Wait`; a workflow uses its own timer. A state nobody has seen before is an error, not a reason to keep waiting.
[httpclient/remoteapi/exports.go:44](../httpclient/remoteapi/exports.go#L44)
```go
	case "failed", "expired":
		return remotejob.Status{State: remotejob.Failed, Reason: export.Reason}, nil
	}
	return remotejob.Status{}, fmt.Errorf("remoteapi: unknown export state %q", export.State)
```
