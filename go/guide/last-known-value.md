# Last known value

*Trial.*

- **Problem.** A program depends on data that another system owns and that changes slowly. Ask every time and it is down whenever the other one is; keep a copy that expires and it goes down a little later, although a usable answer was at hand.
- **Fits** data that is still useful when old: lists, settings, reference data. Not anything where an old answer does harm, such as a permission or a balance.
- **Costs** answers that may be out of date, so set a maximum age. While the source is down each caller waits for a refresh to fail, so keep its timeout short. A `Pause` spares those who come in between: for that long after a failure the old value is served without asking. It doesn't help while nothing is known yet, or once the value is past its maximum age.

**A failed refresh returns the old value, with its age and what went wrong.** The caller can log it, show it or refuse it; a cache that hides it lets data grow old unnoticed. The old value doesn't become fresh by being served, so the next caller tries again, unless a `Pause` is set.
[patterns/lastknown/lastknown.go:116](../patterns/lastknown/lastknown.go#L116)
```go
v.failure, v.failed = err, v.opts.Now()
if v.known == nil || v.tooOld() {
	return Entry[V]{}, err
}
return v.old(), nil
```

**One refresh serves everyone waiting, and outlives the caller that started it.**
[patterns/lastknown/lastknown.go:99](../patterns/lastknown/lastknown.go#L99)
```go
// WHY: others wait for this refresh too, so the caller that started it can't be allowed to take it along when it leaves.
ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), v.opts.RefreshTimeout)
```

## Ask first

| Question | Why it matters |
|---|---|
| How old may the value get before it does harm? | that is `MaxAge`; past it the caller gets the error |
| How long can a caller wait for a source that is down? | that is `RefreshTimeout` |
| How long may it go unnoticed that the source is back? | that is the longest `Pause`; without one, each caller waits for a failing refresh |

## Check

Check what you built, one by one:

- A refresh that gets no answer from the source is given up after seconds, not minutes or hours.
- When a refresh fails, somebody hears of it and why: the caller logs `RefreshError` or shows it.
- A caller who leaves stops waiting at once, and doesn't end the refresh that others wait for.
- Many callers at once cause one request to the source.
- A value past its maximum age isn't served: the caller gets the error.
- A failed refresh leaves the old value's date as it was, and the next caller tries again, or the first one after the `Pause`.

Proven when a second program keeps working through an outage of a source it depends on.
