# Take in once

*Trial, not proven yet: nothing uses it.*

- **Problem.** The same message or request arrives again, because its sender got no answer or the queue gave it back, and doing its work twice does harm.
- **Fits** work whose whole effect is in one database with transactions. Work stated as a result, "set to 5" instead of "add 5", needs only the right order, see Constraints.
- **Costs** a table of what was taken in, and a sender that repeats a message under the same id.

**Note the id first, in the transaction that does the work, and let a unique constraint decide who was first.** Of two copies at once, the second waits here until the first is done.
[patterns/once/once_example_test.go:79](../patterns/once/once_example_test.go#L79)
```go
const q = `INSERT INTO taken (id, content) VALUES (?, ?) ON CONFLICT (id) DO NOTHING`
```

**Work only when the id is new. Otherwise give the answer that was kept.**
[patterns/once/once.go:44](../patterns/once/once.go#L44)
```go
if !first {
	return repeat(ctx, ledger, id, sum[:])
}
```

**Commit the id, the work and the answer together, or none of them.** After a failure nothing is noted, so the message may come again. A final refusal is an answer too: refuse before changing anything, and keep it with its status.
[patterns/once/once_example_test.go:48](../patterns/once/once_example_test.go#L48)
```go
result, err := once.Take(ctx, ledger{tx}, id, content, func(ctx context.Context) ([]byte, error) {
	return addToStock(ctx, tx, d)
})
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| both copies find nothing noted | insert the id and let the result decide | `TestWarehouse_ManyAtOnce` |
| noted and never done | note the id in the transaction of the work | `killed after the id is noted` |
| done and never noted | the same | `killed after the work` |
| a repeat gets another answer | keep the answer with the id | `killed before it answers`, `comes again after others` |
| something new taken for a repeat | compare the content, and refuse another one | `same id with other content` |
| refused, then done after all | keep the refusal as the answer | `TestWarehouse_ServeHTTP_RefusedStaysRefused` |

## Ask first

| Question | Why it matters |
|---|---|
| Who makes the id, and is it the same on every repeat? | an id made for each sending never matches |
| Is it unique among all senders? | otherwise add the sender, known from its login, to the key in all three statements |
| How long can a repeat still arrive? | an id forgotten earlier counts as new |
| Which answers make the sender stop, which make it repeat? | a wrong one loses it, or brings it back forever |
| Is every effect in this one database? | what happens elsewhere isn't undone by a rollback |

## Constraints

| If | Then |
|---|---|
| the work must also tell another system | save that message in the same transaction: [Save the change with what it owes](save-the-change-with-what-it-owes.md) |
| the work needs another system's answer | first save id and content in a table of their own, not `taken`, and commit. Same content there: go on; other content: refuse. Then [submit it once](submit-once.md) under this id, and use the answer inside the work |
| a repeat differs, such as in the time of sending | leave that out of the content |
| other kinds of message share the table | begin the content with the kind |
| the program changes while repeats may arrive | a message must keep its content: add a new field only when it is set |
| an old message may arrive after a newer one | number the changes of each thing, and answer a lower number as out of date |
| Postgres | keep `ON CONFLICT DO NOTHING`: a failed `INSERT` ends the transaction, and the first answer can't be read |
| MySQL | plain `INSERT`; error 1062 means taken, any other is an error. Read the answer with `FOR SHARE`. Make the id column `VARBINARY`, so that `a` isn't `A` |
| an id can be longer than its column | refuse it for good |
| the database reports a conflict or a deadlock | roll back all of it, never repeat one statement; say it may be sent again |
| the table grows | delete ids older than the last possible repeat, agreed on with the sender |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Result` | done now, or before when `Repeat` is set; the answer is the first one | commit, then answer |
| `ErrOtherContent` | the id belongs to another message | refuse it for good; a person finds out which was meant |
| `ErrNoID` | a repeat couldn't be recognised | refuse it for good |
| `err` | nothing is done, or the commit failed and may have worked | roll back, say it may be sent again |

## Yours to decide

- **How long an id is kept.**

## In use

**A warehouse adds a delivery to its stock, and the scanner may send it twice.**
[patterns/once/once_example_test.go:125](../patterns/once/once_example_test.go#L125)
```go
case errors.Is(err, once.ErrNoID), errors.Is(err, once.ErrOtherContent):
	http.Error(rw, err.Error(), http.StatusUnprocessableEntity)
```

Proven when a real program using it gets a message twice at once, is killed before it answers, and did the work once.
