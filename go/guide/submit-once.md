# Submit once

*Valid.* Specializes [Remote job](remote-job.md) for when a second start does harm.

- **Problem.** The request that starts the work goes through and its answer gets lost, or the program restarts right after. Trying again starts the work twice; not trying again may mean it never started.
- **Fits** work that does harm when it is done twice: money, messages, hours of computing.
- **Costs** a name that every retry can work out again, and a check for each earlier try that failed.

**The id names the work, not the attempt.** It is built from what the work is about, so a retry, a restart or a second process arrives at the same one. A random id or the time of the call gives the protection away.
[httpclient/remotejob/start.go:24](../httpclient/remotejob/start.go#L24)
```go
id := fmt.Sprintf("%s-%d", operation, try)
err := s.Submit(ctx, id)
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

**Work that can change before the next try is saved with its id first.** "Everything that is waiting" is something else a minute later. Until that is settled every run submits the same; what came in since waits for the next number.
[httpclient/remotejob/start_example_test.go:48](../httpclient/remotejob/start_example_test.go#L48)
```go
if s.next == nil {
	s.saveNext()
}
```

## Constraints

| What the other system offers | Then |
|---|---|
| it takes an id from you and recognizes it | this pattern, for as long as it remembers the id |
| it gives its own id, and finds a job by a reference of yours | not solved here yet. Raise it, and propose: save the reference first, look for it before starting again. Weaker: a new job may not be found at once |
| it takes your id, but the same id could name other work | an id that is taken counts as yours only when you had saved, before an earlier try, that you were sending it. On a first try it is somebody else's: yours wasn't accepted |
| neither | nothing makes it safe. Raise it: perhaps twice, perhaps never, or a person checks |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `id` | the one job that does this work, from this try or an earlier one; it may be done | save it, then wait for the job or fetch its result |
| `ErrFailed` | the job ended without a result, and `Again` allows no more | hand on the reason; the same name only finds this job again, so a new attempt needs a new one |
| `err` | refused, answer lost, or the check failed; a job may be running | call `Start` again later, with the same name |

## Yours to decide

- **What names the work.** Two requests for the same work must get the same name, and work that is wanted again, such as today's run, a different one.
- **Which failures deserve another try**, and how many: that is `Again`.
- **When to stop after a refusal.** One that says the request is wrong has started nothing and won't pass later: put the work back and give a person the reason. A timeout isn't a refusal.
- **What the project has already.** Keep its own states and ids if they name the work. Nothing has to call `Start`.

## In use

**Each outcome settles the saved work, or leaves it as it is for the next run.**
[httpclient/remotejob/start_example_test.go:51](../httpclient/remotejob/start_example_test.go#L51)
```go
id, err := kiln(s.next.pots).Start(ctx, fmt.Sprintf("firing-%d", s.next.number))
if errors.Is(err, remotejob.ErrFailed) {
	s.putBack()
	return err
}
if err != nil {
	return err
}
s.started(id)
return nil
```
