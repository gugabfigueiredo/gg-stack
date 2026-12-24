# Range in windows

*Valid.*

- **Problem.** An API limits how much time one request may cover. Cutting a long range by hand loses the moments between two pieces, or reads them twice.
- **Fits** data that is asked for by time. Not a list with a cursor, which already comes in pieces.
- **Costs** a request per window, also for the empty ones.

**Each window starts where the last one ended, and its end isn't part of it.** The final one is cut short at the end of the range. When the API counts the end as part of the range, its library takes one unit off; the windows stay the same.
[httpclient/timewindow/timewindow.go:31](../httpclient/timewindow/timewindow.go#L31)
```go
if size > 0 && from.Add(size).Before(to) {
	end = from.Add(size)
}
```
