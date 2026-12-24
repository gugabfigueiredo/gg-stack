# Pages as a sequence

*Valid.*

- **Problem.** An API hands out a list in pages. Every caller that handles cursors repeats the same loop, and one that trusts them never ends when a cursor comes back unchanged.
- **Fits** reading a list from start to end. Not work that must resume halfway after a crash: that needs the cursor, so ask for the pages yourself and save it.
- **Costs** an error that shows up in the middle of a loop, after items were already used.

**The caller ranges over items; the error is the last value.** A cursor seen before is an error.
[httpclient/pages/pages.go:42](../httpclient/pages/pages.go#L42)
```go
if seen[page.Next] {
	yield(none, fmt.Errorf("%w at cursor %q", ErrStalled, page.Next))
	return
}
```
