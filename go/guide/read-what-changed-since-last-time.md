# Read what changed since last time

*Trial, not proven yet: nothing uses it.* Specializes [Save progress after the work](save-progress-after-the-work.md) for a source that is asked by time of change.

- **Problem.** A regular import asks for what changed since the last run. What shows up late, or is corrected in between, falls behind the mark and is missing for good, without an error.
- **Fits** a source that can be asked for what changed since a time. When it hands out a position of its own, save that instead: [Save progress after the work](save-progress-after-the-work.md).
- **Costs** reading the overlap again in every run, and a store that bears getting an item again.

**Start a little before the mark, and end at a time fixed for the run.** The overlap is how late an item can show up.
[patterns/since/since.go:60](../patterns/since/since.go#L60)
```go
if !mark.IsZero() {
	from = mark.Add(-r.Overlap)
}
```

**Move the mark when all of a window is stored, not before.** So the source may answer in any order.
[patterns/since/since.go:73](../patterns/since/since.go#L73)
```go
newest, err := r.storeAll(ctx, w, &report)
if err != nil {
	return report, err
}
```

**The mark is the newest change that was read, not the time of the run, and only moves forward.** Nothing found leaves it where it is.
[patterns/since/since.go:89](../patterns/since/since.go#L89)
```go
if !newest.After(report.Mark) {
	return nil
}
```

**Store an item over an older version only.**
[patterns/since/since_example_test.go:46](../patterns/since/since_example_test.go#L46)
```go
WHERE excluded.changed >= results.changed`
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| recorded though it failed | move the mark after storing | `storing fails`, `storing the last few fails` |
| recorded past a hole | move it only when the whole window is read | `reading breaks off`, `TestReader_Run_CancelledReadEndsQuietly` |
| recorded from another list | take it from the items that were stored | `later run` |
| unreadable taken for new | return the error; only a mark that was never saved means the start | `mark can't be read` |
| late one missed | read the overlap again | `TestClinic_ImportResults` |
| mark ahead of the source | move it to the end of the window at most | `one dated in the future` |
| mark falls back | keep the later one | `only a late one`, `TestClinic_Save_SlowerRunEndsLast` |
| older version stored last | compare the times in the write | `TestClinic_OlderVersionComesLast` |
| a wrong date in the future keeps corrections out | store the item with now as its time | `TestClinic_CorrectedAfterAWrongDate` |

## Ask first

| Question | Why it matters |
|---|---|
| How long after its change can an item show up at the source? | that is the overlap; what comes later is missed |
| How fine are its times, and do its clocks agree? | the largest difference is added to the overlap. Zones play no part: windows, marks and what `Changed` returns are UTC, made so by the source's client |
| Does it filter by when an item changed, or by when it happened? | a correction keeps the time it happened, and is never seen |
| Does it say so when it cuts an answer short? | the rest is taken for read, and is lost |
| Do its pages shift when an item changes while we read? | the one that moves up is skipped |
| Does it report what was deleted? | otherwise it stays with us forever |
| How far back do we need it, and how far back can it be asked? | what lies before is never read |

## Constraints

| If | Then |
|---|---|
| a run covers too much | set `Step`: it reads one step after the other |
| it leaves out both ends of what is asked for | let `Read` ask from one unit before `From` |
| it cuts an answer short | read every page; without pages, let `Read` return an error when the answer is as long as the limit, and lower `Step` |
| pages are asked for by number | ask for what follows the time and id of the last item instead |
| nobody can say how late an item can be | choose an overlap, and from time to time run once with a much longer one |
| the source doesn't report deletions | from time to time, compare our ids with a complete list of theirs |
| it filters only by when things happened | make the overlap as long as corrections are made, store without comparing times, and let one run at a time |
| two versions can have the same time | compare its version number too; without one, the last one read wins |
| one item can never be stored | let `Store` set it aside with the reason, tell a person and go on |
| two runs may be at work at once | compare times in both writes, the items' and the mark's, as the example does |
| MySQL | its upsert has no `WHERE`: set each column with `IF(VALUES(changed) >= changed, VALUES(…), …)`, `changed` last |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Report` | all that the source showed up to the end is stored | tell a person when `Mark` gets older than is normal |
| `err` | the mark stands before what wasn't stored | run again |

## Yours to decide

- **How often it runs.** The overlap is read each time.

## In use

**A clinic imports lab results, some corrected days later.**
[patterns/since/since_example_test.go:33](../patterns/since/since_example_test.go#L33)
```go
Overlap: 48 * time.Hour,
```

Proven when a real import gets an item that showed up late, and one corrected after it was imported.
