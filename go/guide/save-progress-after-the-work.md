# Save progress after the work

*Valid.*

- **Problem.** Long work remembers how far it got. Saved before the work is safe, a crash in between loses that piece and nobody notices; saved only at the end, a crash starts everything over.
- **Fits** work read in order from a position. Not work that does harm when repeated, unless the target can recognise a repeat.
- **Costs** a repeated batch after a crash, so applying one twice must be harmless, and one more write per batch.

**Apply the batch, then save the position that follows it.**
[patterns/progress/progress.go:39](../patterns/progress/progress.go#L39)
```go
if err := apply(ctx, batch.Items); err != nil {
	return fmt.Errorf("apply after %v: %w", position, err)
}
if err := store.Save(ctx, batch.Next); err != nil {
	return fmt.Errorf("save position %v: %w", batch.Next, err)
}
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| recorded though it failed | save only after the work has returned without an error | `applying fails` |
| recorded past a hole | stop at the first piece that fails, although later ones would work | `TestRun_Hole` |
| recorded from another list | take the position from the batch that was worked on; a new look at the source finds items nobody has worked on | `TestRun_SourceGrows` |
| unreadable taken for new | return an error when the position can't be read, and start from the beginning when none was ever saved | `position unknown` |

## Ask first

| Question | Why it matters |
|---|---|
| Can items still arrive behind the position? | they are never read, and nobody notices |
| Can two items share a position? | stopping between them loses one |
| How long does a position stay valid at the source? | after a long stop it can't be read from any more |
| Does applying a batch twice do no harm? | after a crash that is what happens |

## Constraints

| If | Then |
|---|---|
| pieces finish out of order | keep the finished pieces in a set, and move the position over those that are done without a gap. There is no code for this here yet, so [propose it](../STYLE.md#when-gg-stack-has-no-answer) first |
| the source is asked for what changed since a time | [Read what changed since last time](read-what-changed-since-last-time.md) |
| the work is one Temporal activity, and its progress may end with it | [Resume from the heartbeat](resume-from-the-heartbeat.md) |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `nil` | everything up to the last batch is applied, and the position saved | nothing |
| `err` | the saved position stands before what may not be applied | run again: it goes on from there, and may apply one batch twice |

## Yours to decide

- **How large a batch is.** After a crash that much is done again.
- **When to run again after an error**, and who hears of one that keeps coming back.

## In use

**The paper runs out halfway through two pages: the next run does both, so one is typed twice and none is skipped.**
[patterns/progress/progress_example_test.go:42](../patterns/progress/progress_example_test.go#L42)
```go
assert.EqualError(t, progress.Run(t.Context(), place, twoPages, typeUp), "apply after 2: out of paper")
assert.Equal(t, 2, place.page)
```
