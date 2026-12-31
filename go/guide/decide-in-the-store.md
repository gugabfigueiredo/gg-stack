# Decide in the store

*Trial, not proven yet: nothing uses it.*

- **Problem.** Two programs read the same data, both decide, and both write. The last place is given away twice, or one wipes out what the other wrote.
- **Fits** data that several programs, workers or requests change, in a store that can check a condition while it writes.
- **Costs** a refusal that every caller has to handle, and a version on what the program decides.

**Put the condition into the write.**
[patterns/decide/decide_example_test.go:34](../patterns/decide/decide_example_test.go#L34)
```go
const q = `UPDATE shows SET standing = standing - ? WHERE id = ? AND standing >= ?`
```

**No row changed is the answer no.**
[patterns/decide/decide_example_test.go:44](../patterns/decide/decide_example_test.go#L44)
```go
changed, err := decide.Changed(t.db.ExecContext(ctx, q, args...))
```

**About a row that isn't there yet, let a unique constraint decide.** Two that look first both find nothing.
[patterns/decide/decide_example_test.go:39](../patterns/decide/decide_example_test.go#L39)
```go
const q = `INSERT INTO seats (show_id, seat, guest) VALUES (?, ?, ?) ON CONFLICT (show_id, seat) DO NOTHING`
```

**When the program has to decide, write only if the version is still the one it read. Otherwise read and decide again.**
[patterns/decide/decide.go:48](../patterns/decide/decide.go#L48)
```go
written, err := store.Write(ctx, id, value, current.Version)
```

**Work that goes on after the decision is a claim: who has it, until when, and its version. Every later write names the version it holds, and gets a new one.** A takeover raises it, so the late one writes nothing and stops.
[patterns/decide/decide_example_test.go:68](../patterns/decide/decide_example_test.go#L68)
```go
c.Until = now.Add(claimed)
return decide.Keep(ctx, halls{t.db}, hall, held, c)
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| both pass the check | check in the write | `TestTheatre_StandingAtOnce` |
| both find nothing there | a unique constraint | `TestTheatre_SeatAtOnce` |
| no row changed taken for success | look at the number | `too few left` |
| an old decision written over a newer one | decide again on what is there now | `changed in between` |
| a late worker overwrites its successor | name the version of the claim in every write | `TestTheatre_LateUsher` |

## Ask first

| Question | Why it matters |
|---|---|
| Does everybody who writes this data state the condition, or raise the version? | one that doesn't spoils it for all |
| Does the rule concern one row or several? | a condition on one row can't see the others |
| Can the store take a condition, and does it keep to it? | one that ignores it overwrites |
| How long can the work under a claim take? | a claim that ends sooner is taken over during the work |

## Constraints

| If | Then |
|---|---|
| the rule concerns several rows | in one transaction, change the total, kept in one row, with its condition first, then the rest. Two that count at once count the same |
| the work under a claim writes other rows | in one transaction, `Keep` the claim first, by a `Store` that writes through it, then write them. Rolled back: hold the old `Record` again |
| the worker also acts outside this store | [submit that once](submit-once.md), under an id made from the work, not the worker |
| the work takes longer than its claim | `Keep` it with a later end in time, one call at a time |
| clocks differ | wait for the largest difference before taking over |
| the write is part of a transaction | a refusal: roll back and tell. `ErrChanged`, a deadlock or a serialization error: roll back and start again from the read, a few times; give `Update` one try |
| the same request may arrive twice | [take it in once](take-in-once.md) |
| the data is behind an API | send its `ETag` back unchanged as `If-Match`, in a loop of your own; 412 means changed |
| the store takes no condition | let one copy of one program do all the writing, one request at a time |
| MySQL | plain `INSERT`, error 1062 means taken; it counts only rows that changed, so raise a version in each update |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Record` | written | hold this one, once committed |
| `Changed` | if false, the condition didn't hold or the row is missing | tell whoever asked |
| `ErrChanged` | nothing is written | try later; if common, put the condition into the write |
| `ErrReplaced` | somebody else has the work now | stop |
| `err` | no answer; it may have been written | read: it is yours if the row names you, by a name new for each claim. A number can't tell: [take the request in once](take-in-once.md) |

## Yours to decide

- **How many tries**, and how long a claim lasts.

## In use

**Ushers share the cleaning of a theatre.**
[patterns/decide/decide_example_test.go:59](../patterns/decide/decide_example_test.go#L59)
```go
if c.Clean || now.Before(c.Until) {
	return Cleaning{}, errHallTaken
}
```

Proven when a real program has two deciders between read and write, and one is refused.
