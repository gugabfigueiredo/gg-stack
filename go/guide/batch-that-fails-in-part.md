# Batch that fails in part

*Valid.*

- **Problem.** A batch is answered with success, and inside the answer some of its items were turned down. Read as a success those are lost without a trace; read as a failure the good ones are sent again, and one bad item blocks the rest for good.
- **Fits** writes in batches with an answer for each item, whoever takes them: another system, a queue, a store that writes row by row. Not a batch that is written completely or not at all.
- **Costs** callers that have to look at the result as well as the error.

**Every item ends up in one of four outcomes.** An error is about the call, never about an item.
[patterns/bulk/bulk.go:20](../patterns/bulk/bulk.go#L20)
```go
type Result[T any] struct {
	Accepted    []T
	Rejected    []Rejection[T]
	Unprocessed []T
	Unknown     []T
}
```

**When a call fails, return what is known so far.** Its own batch may have been written before the answer got lost; what comes after it was never sent. An answer that doesn't cover the batch is a failure too.
[patterns/bulk/bulk.go:44](../patterns/bulk/bulk.go#L44)
```go
if err != nil {
	total.Unknown = append(total.Unknown, batch...)
	total.Unprocessed = append(total.Unprocessed, items[len(batch):]...)
	return total, fmt.Errorf("write batch: %w", err)
}
```

## Ask first

| Question | Why it matters |
|---|---|
| Does the answer name each item, and how: by id, or by its place in the batch? | matched wrongly, the good ones are sent again and the bad ones are lost |
| Which refusals are for good? | one that would have passed later is lost as `Rejected`; one that never passes comes back in every run |
| Can a failed call have written some items? | then they are `Unknown`, not `Unprocessed` |
| Does it recognize an item it has seen, and for how long? | only then does a second time do no harm |

## Constraints

| If | Then |
|---|---|
| a second time does no harm | an `Unknown` item is sent again like an unprocessed one |
| the items together replace a whole table or list | write them beside the old one and swap only when none is `Unprocessed` or `Unknown`; until then the old one stays |
| a second time does harm | whoever is killed during a call never sees its result. The function that writes a batch saves it as "being sent" before the call; what still says so when a run starts is `Unknown` |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Accepted` | it is written | mark it done, and count only these |
| `Rejected` | turned down for good; the same item is refused again | keep the reason, show it to who can fix the item, don't send it again |
| `Unprocessed` | not written: turned down for now, or never sent | leave it waiting for the next run |
| `Unknown` | its call failed, so it may be written | send it again only if a second time does no harm; otherwise look it up, or have a person check |

## Yours to decide

- **Whether a list may replace the old one without its `Rejected` items.** If not, the old one stays, and a person hears which items hold it up.
- **Which refusals are only for now.** The function that writes a batch sorts the answers into outcomes. A code nobody has explained isn't yours to sort: ask.
- **Whether a second time does harm.** One who recognizes an item by its id makes it harmless; look for that in the documentation.
- **What the project has already.** Keep its own batches, limit on tries and states, and take only the outcomes from here. Nothing has to call `Send`.

## In use

**The caller handles each outcome, then the error.** What is unprocessed needs nothing: it is still waiting.
[patterns/bulk/example_test.go:14](../patterns/bulk/example_test.go#L14)
```go
result, err := bulk.Send(context.Background(), waiting, 2, write)
for _, name := range result.Accepted {
	postcards[name] = "sent"
}
for _, rejection := range result.Rejected {
	postcards[rejection.Item] = "refused: " + rejection.Reason.Error()
}
for _, name := range result.Unknown {
	postcards[name] = "check before sending twice"
}
return err
```
