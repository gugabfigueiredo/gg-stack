# Submit once

*Valid.* Specializes [Remote job](remote-job.md) for when a second start does harm.

- **Problem.** The request that starts the work goes through and its answer gets lost, or the program restarts right after. Trying again starts the work twice; not trying again may mean it never started.
- **Fits** work that does harm when it is done twice: money, messages, hours of computing.
- **Costs** a name that every retry can work out again, and a check for each earlier try that failed.

**The id names the work, not the attempt.** It is built from what the work is about, so a retry, a restart or a second process arrives at the same one.
[httpclient/remotejob/start.go:25](../httpclient/remotejob/start.go#L25)
```go
id := fmt.Sprintf("%s-%d", operation, try)
err := s.Submit(ctx, id)
```

**When an id is taken, the job that holds it decides.** One that runs or is done is used; one known to have failed makes room for the next id, if `Again` allows it.
[httpclient/remotejob/start.go:39](../httpclient/remotejob/start.go#L39)
```go
switch status.State {
case Running, Done:
	return id, nil
case Failed:
	if s.Again == nil || !s.Again(try, status) {
		return "", fmt.Errorf("job %s: %w: %s", id, ErrFailed, status.Reason)
	}
```

**Work that can change before the next try is saved with its id and creation time first.** "Everything that is waiting" is something else a minute later. Until that is settled every run submits the same, and what came in since waits for the next number. Once the API may have forgotten the id, freeze the work as unknown.
[httpclient/remotejob/start_example_test.go:66](../httpclient/remotejob/start_example_test.go#L66)
```go
if s.next == nil {
	s.saveNext()
}
if s.retention > 0 && s.currentTime().Sub(s.next.createdAt) > s.retention {
	s.freezeUnknown()
	return remotejob.ErrOutcomeUnknown
}
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| lost answer taken for no | send the same id again while the API remembers it, then freeze the work as unknown | `TestStarter_Start_AnswerLost` |
| id a retry can't find again | work it out from the work, or make it once and save it before the first call | `still running from an earlier call` |
| id collision | look at the job that holds the id, then use it, or return an error from `Check` | `TestStarter_Start_JobTurnedDown` |

## Ask first

| Question | Why it matters |
|---|---|
| Does it take an id from us, and what does it do with one it has seen? | it may refuse it, answer with the first job, or start a second one |
| How long does it remember an id? | after that the same id starts the work again |
| Can other work get the same id? | then a taken id may hold a job we didn't expect |
| What does "not found" mean, and when? | never arrived, not visible yet, or forgotten |
| Which refusals prove that nothing was started? | only those free the work for another id |
| Is "failed" final, and can part of the work have been done? | a new id would do that part twice |

## Constraints

| Once we know that | Then |
|---|---|
| it recognizes our id | this pattern, for as long as it remembers the id |
| it gives its own id, and finds a job by a reference of ours | save our reference first and look for it before starting again; no code yet: [propose it](../STYLE.md#when-gg-stack-has-no-answer) |
| it does neither | send once; after a lost answer, a person looks before another try |
| nobody can tell | hold the work with its id until whoever runs the API has answered |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `id` | the one job that does this work, from this try or an earlier one; it may be done | save it, then wait for the job or fetch its result |
| `ErrFailed` | the job ended without a result, and `Again` allows no more | set aside for inspection or splitting, out of automatic retry |
| `ErrOutcomeUnknown` | the idempotency retention window passed before the outcome was known | freeze and escalate; retrying now could run the work twice |
| `err` | refused, answer lost, or the check failed; a job may be running | your own error from `Check`: yours to decide. Any other: call `Start` again later with the same name while within retention |

## Yours to decide

- **What names the work.** Two requests for the same work must get the same name, and work that is wanted again, such as today's run, a different one.
- **Whether to use the job that holds a taken id**, and how to tell. `Check` is asked only when `Submit` returns `ErrExists`.
- **Which failures get another try**, and how many: that is `Again`.
- **When to stop after a refusal.** One that is known to start nothing and won't pass later: put the work back and give a person the reason. After a timeout, send the same id again.
- **What the project has already.** Keep its own states and ids if they name the work.

## In use

**Each outcome settles the saved work, quarantines terminal failures, or leaves it for retry within retention.**
[httpclient/remotejob/start_example_test.go:73](../httpclient/remotejob/start_example_test.go#L73)
```go
id, err := kiln(s.next.pots).Start(ctx, fmt.Sprintf("firing-%d", s.next.number))
if errors.Is(err, remotejob.ErrFailed) {
	s.quarantine()
	return err
}
if err != nil {
	return err
}
s.started(id)
return nil
```
