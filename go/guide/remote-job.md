# Remote job

*Valid.*

- **Problem.** Another system does the work in its own time: it answers "started" at once and has the result minutes or hours later. A call that waits for it holds its caller, and after a restart nobody knows which job was ours.
- **Fits** work that gets an id to ask about it. Not a slow request that answers on the same connection.
- **Costs** three calls instead of one, and an id to keep.

**Starting, checking and fetching each return at once; the caller owns the wait.** A program that can stay around uses `remotejob.Wait`; a workflow uses its own timer.
[httpclient/remotejob/remotejob.go:27](../httpclient/remotejob/remotejob.go#L27)
```go
// Check asks the API once and returns at once.
type Check func(ctx context.Context) (Status, error)
```

**The id is saved before the wait.** The system that takes the job answers with an id; whoever comes back after a restart goes on with that one.
[httpclient/remotejob/remotejob_example_test.go:33](../httpclient/remotejob/remotejob_example_test.go#L33)
```go
if _, ok := savedTickets[film]; !ok {
	ticket, err := lab.start(film)
	if err != nil {
		return err
	}
	savedTickets[film] = ticket
}
```

**A state nobody has seen before ends the wait with an error.**
[httpclient/remoteapi/exports.go:44](../httpclient/remoteapi/exports.go#L44)
```go
case "failed", "expired":
	return remotejob.Status{State: remotejob.Failed, Reason: export.Reason}, nil
}
return remotejob.Status{}, unexpected(0, fmt.Errorf("export state %q", export.State))
```

## Ask first

| Question | Why it matters |
|---|---|
| Is "failed" final, and can part of the work have been done? | a job that still goes on, or left half its work, makes a new start do harm |
| How long does it keep a job and its result? | whoever comes back later finds nothing, and that must not pass for "never started" |
| Can a job stay unfinished for good? | then the wait needs an end, and somebody who hears of it |
| Which states are there, and can new ones come? | an unknown one stops the wait with an error |

## Constraints

| If | Then |
|---|---|
| one run starts several jobs | save each id as soon as it comes, before waiting for any; collect each result on its own, so that one failed job leaves the others their results |
| a second start does no harm | nothing more: a job whose id got lost is started again |
| a second start does harm | [Submit once](submit-once.md): the id may never reach you, so the work needs a name before the first call |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Running` | not finished | keep the id, check again later |
| `Done` | the result is there | fetch it |
| `Failed` | it ended without a result, and checking again won't change that | hand on the reason; let go of the id if the work may be started again |
| `err` | the check failed, or the wait was over first; the job goes on | keep the id, and go on with the same job later |

## Yours to decide

- **How often to check**, and how long to wait in all. `Wait` ends when its context does.
- **Whether a failed check ends the wait.** Here it does; the saved id makes coming back cheap.
- **What the project has already.** Keep its own states and timers. Nothing has to call `Wait`.

## In use

**A run that was cut short goes on with the same job; only a failed one is started again.**
[httpclient/remotejob/remotejob_example_test.go:40](../httpclient/remotejob/remotejob_example_test.go#L40)
```go
check := func(context.Context) (remotejob.Status, error) { return lab.check(savedTickets[film]) }
err := remotejob.Wait(ctx, check, func(int) time.Duration { return time.Hour })
if errors.Is(err, remotejob.ErrFailed) {
	delete(savedTickets, film)
}
return err
```
