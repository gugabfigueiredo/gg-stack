# Throttled or spent

*Valid.* Specializes [Failures by kind](failures-by-kind.md) for an API with more than one limit.

- **Problem.** An API says "too many requests" both when you go too fast and when the day's allowance is gone. Waiting a second for the second one fails all day; stopping for a day over the first one throws the day away.
- **Fits** an API with more than one limit. With a single one, its wait is all you need.
- **Costs** knowing how this API tells them apart, which is often badly documented.

**The client gives each its own kind, with the wait the API named.** How to tell them apart is a fact of the API, so its client knows it. A pacer in the client pauses on the first kind only.
[httpclient/remoteapi/client.go:146](../httpclient/remoteapi/client.go#L146)
```go
case status == http.StatusTooManyRequests && header.Get("X-Limit") == "daily":
	return apierror.ErrSpent
}
return apierror.KindOf(status)
```

## What goes wrong

| Failure | Here | Shown by |
|---|---|---|
| unknown taken for no | "too many requests" without a mark we know is given `ErrThrottled`, the kind that passes by itself | `too many requests with a mark nobody knows` |
| outage taken for a refusal | an API in trouble is given `ErrUnavailable` | `API in trouble` |

## Ask first

| Question | Why it matters |
|---|---|
| Which limits are there, and what does each refusal look like? | the client gives the wrong kind without it |
| When does the allowance come back: at a fixed time, in which time zone, or bit by bit? | it is the wait the error carries |
| Who else spends it? | it can be gone although we did little |
| Does it limit how many requests run at once, and what does that refusal look like? | a pause alone runs into it again |

## Constraints

| If | Then |
|---|---|
| it limits how many run at once | all who share the limit together run no more than that, and start the next when one has ended; across processes, divide it |
