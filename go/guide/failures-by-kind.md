# Failures by kind

*Valid.*

- **Problem.** Every API fails in its own way: a status, a code in the body, a page from a proxy in between, or no answer at all. Whoever calls it gets text, and has to learn that API again.
- **Fits** the client of any other system. It is the layer that knows how that system fails, so it turns each failure into the same standard error.
- **Costs** a type and a set of kinds that everything built on the client comes to depend on.

**Every failed call comes back as one type, with one kind.** It keeps the API's own status, code, message and wait, and the error behind it.
[httpclient/apierror/apierror.go:46](../httpclient/apierror/apierror.go#L46)
```go
type Error struct {
	Kind    error
	Status  int
	Code    string
	Message string
	Wait    time.Duration
	Cause   error
}
```

**The API's own codes choose the kind first, then the status does.** One API answers 403 for a session that ran out, another 400 for a result that is too large. What the client doesn't know goes to `KindOf`, which places a status by what it means at every API.
[httpclient/remoteapi/client.go:140](../httpclient/remoteapi/client.go#L140)
```go
case code == "invalid_grant":
	return ErrGrantRefused
case code == "result_too_large":
	return ErrTooLarge
case status == http.StatusForbidden && header.Get("X-Auth-Error") == "token_expired":
	return apierror.ErrUnauthorized
case status == http.StatusTooManyRequests && header.Get("X-Limit") == "daily":
	return apierror.ErrSpent
}
return apierror.KindOf(status)
```

**A request without an answer gets its kind where it is sent.** It may have arrived all the same, and only the client can tell that from a refusal. The error behind it says so when the request never left. A request that couldn't be built is our own mistake, and stays a plain error.
[httpclient/remoteapi/client.go:218](../httpclient/remoteapi/client.go#L218)
```go
resp, err := c.http.Do(req)
if err != nil {
	return nil, fmt.Errorf("remoteapi: send request: %w", apierror.NoAnswer(err))
}
```

**An API's own kind wraps a standard one,** so both can be found in the error.
[httpclient/remoteapi/items.go:22](../httpclient/remoteapi/items.go#L22)
```go
var ErrTooLarge = fmt.Errorf("result too large: %w", apierror.ErrRejected)
```

## The kinds

| The client gets | It gives | And adds |
|---|---|---|
| 429, too many requests at once | `ErrThrottled` | the wait, if the API names one |
| 429, the allowance is used up | `ErrSpent` | the wait until it renews, if the API names one |
| 401, or the API's own way to say the login no longer works | `ErrUnauthorized` | |
| 403 | `ErrForbidden` | |
| 404 or 410 | `ErrNotFound` | |
| any other 4xx | `ErrRejected` | |
| 5xx, or 408 | `ErrUnavailable` | the wait, if the API names one |
| a timeout, or a connection that failed or broke off | `ErrNoAnswer` | the error behind it |
| anything else, such as an answer it can't read | `ErrUnknown` | the error behind it, if there is one |

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| unknown taken for no | give what the client can't place the kind `ErrUnknown`, with the API's words or the error behind it | `redirected instead of answered`, `answer of another shape` |
| outage taken for a refusal | give an API in trouble `ErrUnavailable`, and silence `ErrNoAnswer` | `API in trouble`, `API never answers` |

A call made on the way, such as renewing a login, can fail too. Its kind is kept where it holds for the outer call as well, such as `ErrUnavailable`; the others become `ErrUnknown`, so that a missing token endpoint isn't read as a missing record (`TestClients_ForUser_ExchangeFails`).

## Ask first

| Question | Why it matters |
|---|---|
| Which codes and headers does the API use, and where are they more exact than the status? | they choose the kind before the status does |
| Can an answer repeat what we sent, such as credentials? | then the error carries the kind, the status and the wait, and leaves the API's words out |

## Constraints

| If | Then |
|---|---|
| the API has more than one limit | [Throttled or spent](throttled-or-spent.md) |
