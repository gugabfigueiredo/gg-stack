# Range in windows

*Valid.*

- **Problem.** An API limits how much time one request may cover. Cutting a long range by hand loses the moments between two pieces, or reads them twice.
- **Fits** data that is asked for by time. Not a list with a cursor, which already comes in pieces.
- **Costs** a request per window, also for the empty ones.

**Each window starts where the last one ended, and its end isn't part of it.** The final one is cut short at the end of the range. When the API counts the end as part of the range, its library takes one unit off; the windows stay the same.
[httpclient/timewindow/timewindow.go:33](../httpclient/timewindow/timewindow.go#L33)
```go
if size > 0 && from.Add(size).Before(to) {
	end = from.Add(size)
}
```

**Windows are in UTC, whatever zone the caller's times are in.** There every day has 24 hours. An API whose times are in another zone, or name none, is the business of its own client: it converts at the edge, both ways.
[httpclient/timewindow/timewindow.go:30](../httpclient/timewindow/timewindow.go#L30)
```go
from, to := from.UTC(), to.UTC()
for from.Before(to) {
```

## Ask first

| Question | Why it matters |
|---|---|
| Does the end of the range count? | read wrongly, the moment between two windows is lost or comes twice |
| Which time does it filter on: when it happened, or when it was stored or changed? | items stored late are missed by a window that was read before |
| What is the finest time it tells apart? | bounds are rounded, and a gap opens |
| Does it say so when it cuts an answer short? | a part passes for the whole window |
