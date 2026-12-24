# Injected meaning

*Trial, not proven yet: nothing uses it.*

- **Problem.** APIs disagree about 401 and 403, and what one means depends on the application as much as on the API. A withdrawn permission may mean "ask the user to connect again" even though the token still works. A client that decides this forces one application's answer on all of them.
- **Fits** refusals with consequences outside the request: asking a user for something, turning work off. Not limits or missing records, which mean the same to everyone.
- **Costs** a meaning that has to be injected wherever a client is made. Create clients in one place, or two callers read the same refusal differently.

**The client reports what the API said; whoever uses it injects what that means.** The meaning travels inside the error, so callers check it with `errors.Is` and the facts are still there. Without a classifier the client gives none.
[httpclient/internal/remoteclients/clients.go:78](../httpclient/internal/remoteclients/clients.go#L78)
```go
case refusal.Code == "access_withdrawn":
	// WHY: the token still works, but only connecting again brings back what the user took away.
	return ErrReconnect
case refusal.Status == http.StatusForbidden:
	return ErrNotAllowed
}
```

Proven when a second application uses the same client with another meaning, or when a meaning changes without touching the client.
