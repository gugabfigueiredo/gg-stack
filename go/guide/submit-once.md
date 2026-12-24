# Submit once

*Valid.*

- **Problem.** The request that starts expensive work goes through and its answer gets lost, or the program restarts right after. Trying again starts the work twice; not trying again may mean it never started.
- **Fits** an API that lets the caller choose a job's id and refuses one it already has. When the API assigns the ids, look for the running job before starting one, which still leaves a gap.
- **Costs** an id that every retry can work out again, and a check for each earlier try that failed. It holds for as long as the API remembers its ids.

**The id names the work, not the attempt.** It is built from what the work is about, so a retry, a restart or a second process arrives at the same one. A random id or the time of the call gives the protection away.
[httpclient/internal/remoteclients/export.go:69](../httpclient/internal/remoteclients/export.go#L69)
```go
func exportName(operation string, w timewindow.Window) string {
	return fmt.Sprintf("%s-%s-%s", operation, w.From.UTC().Format(idTime), w.To.UTC().Format(idTime))
}
```

**An id that is taken is an answer: go on with that job.** Only a job known to have failed makes room for the next id, and only when the injected decision says that another try can help. A lost answer or a failed check proves nothing, so neither starts new work.
[httpclient/remotejob/start.go:38](../httpclient/remotejob/start.go#L38)
```go
switch status.State {
case Running, Done:
	return id, nil
case Failed:
	if s.Again == nil || !s.Again(try, status) {
		return "", fmt.Errorf("job %s: %w: %s", id, ErrFailed, status.Reason)
	}
```
