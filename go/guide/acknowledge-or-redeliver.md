# Acknowledge or redeliver

*Valid.*

- **Problem.** A queue gives a message back until somebody acknowledges it. Acknowledge every failure and work gets lost; acknowledge none and one unreadable message comes back forever, ahead of the good ones.
- **Fits** consumers of a queue that redelivers. Not a stream read by position, where one message holds up all that follow: that is saving progress after the work.
- **Costs** a handler that must bear seeing a message twice ([Take in once](take-in-once.md)), and a place for the messages set aside that somebody looks at.

**The handler's error decides, in one place.** A failure that would repeat is marked permanent and set aside at once; any other comes back until its attempts run out. A handler cut off by a shutdown says nothing about the message.
[worker/internal/delivery/delivery.go:42](../worker/internal/delivery/delivery.go#L42)
```go
if ctx.Err() != nil {
	// WHY: a handler cut off by a shutdown says nothing about the message, not even on its last attempt.
	return Redeliver, err
}
if !errors.Is(err, ErrPermanent) && !c.lastAttempt(m) {
	return Redeliver, err
}
```

**Acknowledge a message you give up on only once it is safe somewhere else.**
[worker/internal/delivery/delivery.go:49](../worker/internal/delivery/delivery.go#L49)
```go
if asideErr := c.SetAside(ctx, m, err); asideErr != nil {
	return Redeliver, errors.Join(err, fmt.Errorf("set message %s aside: %w", m.ID, asideErr))
}
return Ack, err
```

## Ask first

| Question | Why it matters |
|---|---|
| When does the queue give a message back? | work that takes longer is done twice at the same time |
| Does it count attempts, and does it drop a message by itself? | one can be gone before it was set aside |
| Does it keep an order, and does one message hold up the rest? | then a message that waits stops everything behind it |
| Does an acknowledgement that got lost bring the message back? | then the handler sees work it has already done |

## Constraints

| If | Then |
|---|---|
| seeing a message twice does harm | [Take in once](take-in-once.md) |
| work can take longer than the queue waits for an answer | let the queue wait longer: extend the time while the work goes on, or set it above the longest work |
| the queue counts attempts and sets messages aside itself | leave `MaxAttempts` out, so that only one of the two counts |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `Ack` | handled, or safely set aside | acknowledge the message |
| `Redeliver` | neither; it has to come back | give it back, or let the queue's time run out |
| `err` | why it failed; the decision already takes it into account | log it |

## Yours to decide

- **Which failures are permanent.** The handler knows: one that every delivery would repeat.
- **How many attempts** the others get, and how long the queue waits between them.
- **Where messages are set aside**, and who looks there.

## In use

**What nobody can read is set aside at once, "no room now" after three tries.** This queue puts a message that comes back at the end, so the one behind it is handled first.
[worker/internal/delivery/delivery_example_test.go:38](../worker/internal/delivery/delivery_example_test.go#L38)
```go
if err != nil {
	return fmt.Errorf("%w: unreadable seats %q", delivery.ErrPermanent, m.Body)
}
```
