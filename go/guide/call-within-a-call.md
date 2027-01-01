# Call within a call

*Trial, not proven yet: only the example client does it.* Specializes [Failures by kind](failures-by-kind.md) for a client that makes a second call on its own to finish the first.

- **Problem.** Someone starts an export, and the client finds the login expired and renews it first. When the renewal is answered with 404, "not found" comes back for the export, which was never asked about.
- **Fits** a client that makes the inner call unseen, as one with a session resolver does. When a layer above makes both calls, each keeps its own kind, and this isn't needed.
- **Costs** a decision for each kind: does it hold for the outer call too? Whoever makes the inner call directly gets `ErrUnknown` for the others as well.

**The inner call keeps a kind that holds for both, and gives `ErrUnknown` for the others.** An API in trouble or silent, a limit, or a login that no longer works stops the outer call just the same. "Forbidden", "not found" and "rejected" speak only of what the inner call asked for. The status stays in the error either way.
[httpclient/remoteapi/client.go:95](../httpclient/remoteapi/client.go#L95)
```go
if !aboutTheSession(refusal) {
	refusal.Kind = apierror.ErrUnknown
}
```

**A test makes the inner call fail and looks at what the outer one returns.**
[httpclient/internal/remoteclients/clients_test.go:158](../httpclient/internal/remoteclients/clients_test.go#L158)
```go
{name: "token endpoint not found - should not pass for a missing export", status: 404, expectedKind: apierror.ErrUnknown},
```

## What goes wrong

| Failure | Here | Shown by |
|---|---|---|
| unknown taken for no | a refusal that speaks only of the inner call is given `ErrUnknown`, since nobody has answered the outer one yet | `token endpoint not found`, `token endpoint says conflict` |
| outage taken for a refusal | an API in trouble keeps `ErrUnavailable`, which is true of both calls | `token endpoint in trouble` |

Proven when a second client needs it. Look first at whether the client should make both calls at all: putting calls together may be the work of a layer above it.
