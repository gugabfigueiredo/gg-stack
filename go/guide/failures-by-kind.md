# Failures by kind

*Valid.*

- **Problem.** A caller has to react to why a request was refused, and all it gets is text, or nothing when the answer wasn't in the API's format.
- **Fits** any API whose callers do more than give up. When nobody looks at the reason, the status and body in the error are enough.
- **Costs** a type that callers come to depend on.

**One type for every refusal, with the API's own status, code, message and wait.** A body that can't be read is still an error worth reading: a proxy in front of the API answers in its own format.
[httpclient/apierror/apierror.go:27](../httpclient/apierror/apierror.go#L27)
```go
type Error struct {
	Status  int
	Code    string
	Message string
	Wait    time.Duration
	Kind    error
}
```

**Only a refusal we recognize has consequences.** Disconnecting a user or giving up for good needs the API's own word for it; a status alone rarely says enough. Everything else stays an error without a meaning.
[httpclient/remoteapi/client.go:101](../httpclient/remoteapi/client.go#L101)
```go
if apierror.Read(resp, parseRefusal, c.now()).Code == "invalid_grant" {
	return Token{}, ErrGrantRefused
}
// WHY: token endpoints can echo the credentials they were sent, and errors end up in logs.
return Token{}, fmt.Errorf("remoteapi: exchange token: status %d", resp.StatusCode)
```

## What goes wrong

| Failure | Rule | Shown by |
|---|---|---|
| unknown taken for no | a refusal nobody recognizes gets no kind, and keeps the API's own words except where credentials travel | `nobody classifies`, `refused for another reason` |
| outage taken for a refusal | no answer, or one that only says the API is in trouble, proves nothing about the request | `token endpoint down`, `TestClient_Exchange_NoAnswer` |

## Constraints

| If | Then |
|---|---|
| the API has more than one limit | [Throttled or spent](throttled-or-spent.md) |
