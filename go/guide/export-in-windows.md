# Export in windows

*Trial.*

- **Problem.** We need more data than one job may cover, each job takes its time, and its result comes in pages. Put together by hand, a failure halfway starts jobs again that had already run, or passes off a part as the whole.
- **Fits** a long range of time from a system that exports it in jobs. Not a range that a few plain requests can read: that is only the first part.
- **Costs** time: one window after the other. A second run reads again what the first had read.

## Made of

1. [Range in windows](range-in-windows.md) cuts the range into pieces one job may cover.
2. [Submit once](submit-once.md) starts the job for a window, or finds the one that is there.
3. [Remote job](remote-job.md) waits for it.
4. [Pages as a sequence](pages-as-a-sequence.md) reads its result.

## Between the parts

**The window names the job.** Its bounds go into the id, so a later run cuts the same windows and finds the same jobs. The range has to be fixed: one that ends "now" cuts others each time.
[httpclient/internal/remoteclients/export.go:69](../httpclient/internal/remoteclients/export.go#L69)
```go
func exportName(operation string, w timewindow.Window) string {
	return fmt.Sprintf("%s-%s-%s", operation, w.From.UTC().Format(idTime), w.To.UTC().Format(idTime))
}
```

**A window is started when the one before it has been read.** A caller that stops early has started nothing it doesn't need.
[httpclient/internal/remoteclients/export.go:29](../httpclient/internal/remoteclients/export.go#L29)
```go
for window := range timewindow.Split(from, to, remoteapi.MaxExportRange) {
	id, err := finishedExport(ctx, client, operation, window, interval)
	if err != nil {
		yield(remoteapi.Item{}, fmt.Errorf("export from %s: %w", window.From.Format(time.DateOnly), err))
		return
	}
```

## Ask first

| Question | Why it matters |
|---|---|
| Can data in a past window still change or arrive late? | a job that is found again gives the old answer |
| How long does a finished job keep its result? | a later run has to start it again, which may cost |
| Is there a limit on jobs, and who else spends it? | a long range can use up what others need |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `item` | the next one, window after window | use it |
| `err` | a window failed; the items so far are a part of the whole | run again with the same name and range: finished jobs are found, not started again |

## Yours to decide

- **What a second run does with items it has seen.** Write them by id, so that twice does no harm, or [save progress after the work](save-progress-after-the-work.md) and begin at the window that failed.
- **Whether windows may run side by side.** Not here; it needs the system's limit on jobs, and the items lose their order.

## In use

**Run again after a failure, it starts no job twice.** `saved` is keyed by id, so items read twice are kept once.
[httpclient/internal/remoteclients/export_example_test.go:25](../httpclient/internal/remoteclients/export_example_test.go#L25)
```go
for item, err := range remoteclients.Export(context.Background(), client, "copy", from, from.AddDate(0, 0, 40), often) {
	if err != nil {
		return err
	}
	saved[item.ID] = item
}
```
