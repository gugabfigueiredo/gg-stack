# Throttled or spent

*Valid.* Specializes [Failures by kind](failures-by-kind.md) for an API with more than one limit.

- **Problem.** An API says "too many requests" both when you go too fast and when the day's allowance is gone. Waiting a second for the second one fails all day; stopping for a day over the first one throws the day away.
- **Fits** an API with more than one limit. With a single one, its wait is all you need.
- **Costs** knowing how this API tells them apart, which is often badly documented.

**Two kinds of failure, each carrying its wait.** The library tells them apart, since that is a fact of the API. Only the first one pauses the pacer; the second goes to the owner of the work, who stops and comes back later.
[httpclient/remoteapi/client.go:140](../httpclient/remoteapi/client.go#L140)
```go
case resp.StatusCode != http.StatusTooManyRequests:
	return nil
case resp.Header.Get("X-Limit") == "daily":
	return apierror.ErrSpent
}
return apierror.ErrThrottled
```

## What goes wrong

| Failure | Here | Shown by |
|---|---|---|
| unknown taken for no | "too many requests" without a mark we know counts as throttled, the kind that passes by itself | `429 with a mark nobody knows` |
| outage taken for a refusal | an API in trouble is neither: it gets neither kind | `API in trouble` |

## Ask first

| Question | Why it matters |
|---|---|
| Which limits are there, and what does each refusal look like? | the wrong kind waits a second all day, or a day for nothing |
| When does the allowance come back: at a fixed time, in which time zone, or bit by bit? | coming back too early only fails again |
| Who else spends it? | it can be gone although we did little |
