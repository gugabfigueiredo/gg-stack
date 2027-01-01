# Injected retry

*Trial, not proven yet: nothing uses it.*

- **Problem.** Some failures pass if you try again, and the client is the only place that can repeat a request safely. But it doesn't know whether the work can wait, whether repeating does harm, or whether something above it already retries, and then the tries multiply.
- **Fits** short failures under a caller that is waiting, such as a request handler. Not work that a queue or a job runner already repeats, nor waits longer than the caller's deadline.
- **Costs** a timeout that now covers all the tries and the waits between them, and failures nobody sees unless the policy reports them.

A session resolver sends a request again too, but as a repair: it does so because something changed, the token, and once is enough. A retry changes nothing except the time, so how often, how long and for what are a decision.

**The transport knows how to repeat a request; the injected policy decides whether.** The transport replays the whole body, closes the answer it drops, and gives up when the wait goes past the deadline. Without a policy it sends once.
[httpclient/retrypolicy/transport.go:22](../httpclient/retrypolicy/transport.go#L22)
```go
type Policy func(Attempt) (wait time.Duration, again bool)
```

**A policy sees the request, not only the failure.** A read can be repeated; a write whose answer got lost may have worked. The wait is random: callers that failed together would otherwise come back together. When the API names a wait, wait at least that long and add the random part.
[httpclient/internal/remoteclients/clients_test.go:227](../httpclient/internal/remoteclients/clients_test.go#L227)
```go
if a.Request.Method != http.MethodGet || a.Number == 3 {
	return 0, false
}
passing := a.Err != nil || a.Response.StatusCode == http.StatusServiceUnavailable
return rand.N(time.Duration(a.Number) * 10 * time.Millisecond), passing
```

## Ask first

| Question | Why it matters |
|---|---|
| Who already repeats this: the caller, a queue, a job runner, a library below? | the tries multiply: three levels with three tries each send 27 requests. Then leave the policy out, or take the other one out |
| Does a second time do harm when the answer to the first got lost? | then the policy repeats only requests that change nothing |
| How long can the caller wait? | all tries and waits have to fit in that |

Proven when it replaces a retry built into a real client, and two callers of that client use different policies.
