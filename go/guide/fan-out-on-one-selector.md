# Fan-out on one selector

*Valid.*

- **Problem.** A workflow runs many activities at once and each result leads to more work. Waiting for them in order leaves slots empty behind the slowest, and starting all of them floods the workers.
- **Fits** work that grows while it runs, or more of it than should run at once. For a few fixed activities, start them and call `Get` on each.
- **Costs** callbacks instead of code that reads from top to bottom.

**One selector drives everything.** Every callback runs alone, so state needs no locks, and a callback may add the next piece of work. Never block inside one, other than a `Get` on the future it was given: everyone else would wait for it.
[temporal/fanout/group.go:24](../temporal/fanout/group.go#L24)
```go
// Add calls done when a future that already runs is ready. It takes no slot.
func (g *Group) Add(future workflow.Future, done func(workflow.Future)) {
	g.pending++
	g.selector.AddFuture(future, func(f workflow.Future) {
		g.pending--
		done(f)
	})
}
```

**Bounded and fair.** Queued work takes a slot in the order it came, and whoever goes on after a turn goes to the back.
[temporal/fanout/group.go:48](../temporal/fanout/group.go#L48)
```go
for g.running < g.limit && len(g.queue) > 0 {
	next := g.queue[0]
	g.queue = g.queue[1:]
```
