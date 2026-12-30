# Save progress after the work

*Valid.*

- **Problem.** Long work remembers how far it got. Saved before the work is safe, a crash in between loses that piece and nobody notices; saved only at the end, a crash starts everything over.
- **Fits** work read in order from a position. Not work that does harm when repeated, unless the target can recognise a repeat.
- **Costs** a repeated batch after a crash, so applying one twice must be harmless, and one more write per batch.

**Apply the batch, then save the position that follows it.** When the position can't be read, stop: starting over is a decision, not a fallback.
[patterns/progress/progress.go:39](../patterns/progress/progress.go#L39)
```go
if err := apply(ctx, batch.Items); err != nil {
	return fmt.Errorf("apply after %v: %w", position, err)
}
if err := store.Save(ctx, batch.Next); err != nil {
	return fmt.Errorf("save position %v: %w", batch.Next, err)
}
```

## Ask first

| Question | Why it matters |
|---|---|
| Can items still arrive behind the position? | they are never read, and nobody notices |
| Can two items share a position? | stopping between them loses one |
| How long does a position stay valid at the source? | after a long stop it can't be read from any more |
| Does applying a batch twice do no harm? | after a crash that is what happens |
