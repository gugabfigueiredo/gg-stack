# Expected outcomes are data

*Valid.*

- **Problem.** An activity that returns an error loses its result and is retried. For something you know will happen, such as a full disk after nine files out of ten, that throws the nine away and tries again for nothing.
- **Fits** an ending the workflow has a plan for. Not a failure that may pass by itself: leave that an error, and Temporal retries it.
- **Costs** a result the workflow must look into: a nil error no longer means that everything went well.

**What you expect comes back in the result, next to what got done; an error is for what you don't.**
[temporal/outcome/outcome.go:13](../temporal/outcome/outcome.go#L13)
```go
for _, refusal := range expected {
	if errors.Is(err, refusal) {
		return Result[T]{Value: value, Refused: refusal.Error()}, nil
	}
}
```
