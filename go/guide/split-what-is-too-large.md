# Split what is too large

*Valid.*

- **Problem.** The API refuses a request because its answer would be too large, and nobody can tell beforehand which one. Pieces small enough for the worst case make every other case slow; larger ones fail on the busiest day.
- **Fits** work that can be cut and joined again, when a refused request leaves nothing behind. Not a request that ran out of time while writing: part of it may have been done.
- **Costs** the refused calls, about one for every cut. When nearly everything gets cut, start with smaller pieces.

**Ask for all of it, and cut in half only what is refused as too large.** What counts as too large is injected; any other failure comes back as it is, since smaller pieces would only repeat it.
[httpclient/splitting/splitting.go:23](../httpclient/splitting/splitting.go#L23)
```go
err := do(whole)
if err == nil || !tooLarge(err) {
	return err
}
first, second, ok := halve(whole)
if !ok {
	return &SmallestError[T]{Piece: whole, Err: err}
}
```

**Stop at the finest difference the API can see.** Below it both halves ask for the same thing again. The piece that can't be cut is named in the error, because somebody has to look at it.
[httpclient/timewindow/timewindow.go:17](../httpclient/timewindow/timewindow.go#L17)
```go
half := (w.To.Sub(w.From) / 2).Truncate(step)
if half <= 0 {
	return Window{}, Window{}, false
}
```
