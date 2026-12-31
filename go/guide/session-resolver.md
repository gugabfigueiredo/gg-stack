# Session resolver

*Valid.*

- **Problem.** Access tokens expire at any moment, many requests find out together, and with some APIs a refresh retires the old refresh token, so refreshing twice or losing the answer locks the user out.
- **Fits** tokens that expire or can be revoked. Not a fixed key: there is nothing to replace it with.
- **Costs** a request body that can be sent twice, and a database lock held during the exchange when several processes share the token.

**Tell the resolver which token was refused, not just that one was.** A late refusal of an already replaced token must not throw the new one away.
[httpclient/sessionresolver/transport.go:123](../httpclient/sessionresolver/transport.go#L123)
```go
if t.session.Token == refused {
	t.session, t.rejected = Session{}, refused
}
```

**One refresh at a time, its result shared; no caller can cancel it.** Whoever gives up stops waiting, the refresh goes on under its own deadline.
[httpclient/sessionresolver/shared.go:61](../httpclient/sessionresolver/shared.go#L61)
```go
ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
defer cancel()
f.session, f.err = s.resolver.Resolve(ctx, f.rejected)
```

**Across processes, lock the row.** When a refresh token works only once and several processes use it, read, exchange and save under one database lock (`SELECT … FOR UPDATE`), and look again once inside: another process may have refreshed already. A cache or a lock with an expiry can let two through.
[httpclient/internal/remoteclients/session.go:49](../httpclient/internal/remoteclients/session.go#L49)
```go
if stored.AccessToken != rejected && u.now().Before(stored.ExpiresAt.Add(-expiryWindow)) {
	return stored, nil
}
return u.exchange(ctx, stored.RefreshToken)
```

## Ask first

| Question | Why it matters |
|---|---|
| How does it say that a token is refused, and does anything else look the same? | a missing permission is no reason for a refresh |
| Did the refused request do nothing? | sending it again could do it twice |
| Does a refresh retire the old refresh token, and at once? | a lost answer then locks the user out, and processes need the lock |
| Does a new token end the ones before it? | then processes that each fetch their own keep throwing each other out |

## Constraints

| If | Then |
|---|---|
| a failed renewal comes back as the error of the call that needed it | [Call within a call](call-within-a-call.md) (trial) |
