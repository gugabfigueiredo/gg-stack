# Batch that fails in part

*Valid.*

- **Problem.** The API answers a batch with success, and inside says that some of its items were turned down. Read as a success those are lost without a trace; read as a failure the good ones are sent again, and one bad item blocks the rest for good.
- **Fits** writes in batches with an answer for each item. Not a batch that is written completely or not at all.
- **Costs** callers that have to look at the result as well as the error.

**Every item ends up accepted, rejected with a reason, or unprocessed.** Fix a rejected one; send an unprocessed one again. An error is about the call, never about an item.
[httpclient/bulk/bulk.go:20](../httpclient/bulk/bulk.go#L20)
```go
type Result[T any] struct {
	Accepted    []T
	Rejected    []Rejection[T]
	Unprocessed []T
}
```

**When a call fails, return what is known so far, and count its whole batch as unprocessed.** It may have been written before the answer got lost, so sending an item twice must be harmless. An answer that doesn't cover the batch is a failure too.
[httpclient/bulk/bulk.go:43](../httpclient/bulk/bulk.go#L43)
```go
if err != nil {
	total.Unprocessed = append(total.Unprocessed, items...)
	return total, fmt.Errorf("write batch: %w", err)
}
```
