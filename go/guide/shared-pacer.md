# Shared pacer

*Valid.*

- **Problem.** The API's limit counts everyone, but each client only sees its own requests, so they slow down one by one and keep running into it together.
- **Fits** a limit on the rate of requests. Not an allowance for the day: pacing only spends it more slowly.
- **Costs** one object that everyone sharing the limit has to be given. Across processes the limit is divided, so an idle process wastes its share.

**One pacer per limit, and one refusal pauses everyone.** The refused request itself comes back to its caller, with the wait.
[httpclient/sharedpacer/pacer.go:119](../httpclient/sharedpacer/pacer.go#L119)
```go
if wait, ok := t.throttled(resp); ok {
	t.pacer.Pause(wait)
}
```

**A turn that comes after the deadline fails at once.** The caller gets its remaining time back.
[httpclient/sharedpacer/pacer.go:54](../httpclient/sharedpacer/pacer.go#L54)
```go
if deadline, ok := ctx.Deadline(); ok && next.After(deadline) {
```

## Ask first

| Question | Why it matters |
|---|---|
| Whom does the limit count: a key, a user, an account, an address? | the pacer has to be shared by exactly those |
| What does it count: requests, or a cost for each? | evenly paced requests can still go over it |
| Do refused requests count too? | trying again then makes it longer |
| Who else uses the same limit? | our share is smaller than what the documentation says |
