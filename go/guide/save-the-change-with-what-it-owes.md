# Save the change with what it owes

*Trial, not proven yet: nothing uses it.*

- **Problem.** We change our data and must tell another system. A crash between the two leaves a change nobody hears about, or news of a change that was never saved.
- **Fits** a message that must arrive, about a change in a database with transactions. When it may get lost, send it after the change and log a failure. A workflow engine that runs the steps can send it.
- **Costs** a table, a sender beside the program, a delay, and a receiver that has to recognise a repeat.

**Save the message in the transaction that saves the change.** A change that touched no row owes nothing. The message gets its id here, so every sending carries the same one.
[patterns/owed/owed_example_test.go:51](../patterns/owed/owed_example_test.go#L51)
```go
if _, err := tx.ExecContext(ctx, q, rand.Text(), reminder, now, now); err != nil {
	return fmt.Errorf("save reminder: %w", err)
}
```

**A separate sender sends what is saved, then marks it.** Call `Run` on a timer, beside the requests and not inside one. After a crash or a lost answer it sends the message again.
[patterns/owed/owed.go:77](../patterns/owed/owed.go#L77)
```go
case err == nil:
	if err := s.Store.MarkSent(ctx, m.ID); err != nil {
```

**Pick what isn't sent yet, in the order of their turns; a failed try gives a new turn, behind those waiting now.** Going on from the last one sent passes over a message that was committed late.
[patterns/owed/owed_example_test.go:64](../patterns/owed/owed_example_test.go#L64)
```go
const q = `SELECT id, body FROM owed WHERE state = 'waiting' ORDER BY turn LIMIT ?`
```

## What goes wrong

| Failure | Do | Shown by |
|---|---|---|
| changed and never told | save both in one transaction | `killed after the commit` |
| told and never changed | send only what is committed, and save no message when no row changed | `killed while saving the reminder`, `TestClinic_Move_NoAppointment` |
| lost answer taken for no | send it again under the same id | `killed after sending`, `killed while marking it` |
| late one passed over | pick by what isn't sent | `TestClinic_EarlierOneCommitsLater` |
| one message holds up the rest | limit the time of each, set aside what is refused for good, give the others a new turn | `receiver silent`, `TestClinic_StuckMessage` |

## Ask first

| Question | Why it matters |
|---|---|
| Can both be saved in one transaction? | if not, a crash still separates them |
| Does the receiver recognise an id, for how long, and when both arrive at once? | otherwise a repeat counts as new |
| Which answers mean that it will never take this message? | only those set it aside |
| Does the order matter? | a message that waits is overtaken |

## Constraints

| If | Then |
|---|---|
| the change itself may be tried again | make the id from the change, such as its request id: [the id names the work](submit-once.md). A collision means it is already saved: answer as the first time |
| the receiver forgets ids | set aside what has waited longer than it remembers, for a person to check |
| several senders may run at once | let one run at a time, under a lock; otherwise each message goes out twice |
| several receivers must hear of it | save one message for each, with its own id |
| the order matters | number the changes of each thing, and hold back a later one while an earlier one waits; no code yet: [propose it](../STYLE.md#when-gg-stack-has-no-answer) |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Sent` | the receiver has it | delete it once the change can no longer be tried again |
| `Waiting` | no usable answer; it may have arrived | run again; tell a person when the oldest `saved` in the table is too old |
| `SetAside` | refused for good, kept with the reason | a person looks; to send it again, set it to waiting, same id |
| `err` | our store failed, or we are stopping | run again; what wasn't settled is still there |

## Yours to decide

- **How often it runs, how many messages a run takes and how long each may take.** A silent receiver costs the last two multiplied.

## In use

**A clinic moves an appointment and owes a reminder.**
[patterns/owed/owed_example_test.go:119](../patterns/owed/owed_example_test.go#L119)
```go
case resp.StatusCode == http.StatusUnprocessableEntity:
	return fmt.Errorf("%w: status %d", owed.ErrRefused, resp.StatusCode)
```

Proven when a real program using it is killed at every step and no message is lost.
