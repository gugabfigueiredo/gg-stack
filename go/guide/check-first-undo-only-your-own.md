# Check first, undo only your own

*Trial.*

- **Problem.** A command sets up several things outside the program. Something it needs is missing, so it stops halfway and leaves the rest behind; cleaning up by name then removes something that was there before, or that someone else made.
- **Fits** environments, test fixtures and other things made and removed as a set. Not what has to be kept in line with a declaration, which is reconciling.
- **Costs** a mark on everything created, and a place that can hold one. Something replaced between looking at the mark and removing it is still removed, unless the place can compare the two itself.

**Check everything before the first change, and report all that is missing at once.** A check is skipped when one it needs failed, since it would only repeat the same news.
[patterns/setup/check.go:56](../patterns/setup/check.go#L56)
```go
if slices.ContainsFunc(c.Needs, func(need string) bool { return !passed[need] }) {
	continue
}
if err := c.Run(ctx); err != nil {
	findings = append(findings, Finding{Check: c.Name, Reason: err, Hint: c.Hint})
	continue
}
```

**Create, never take over, and remove only what carries this run's mark.** The mark is read from the live thing, not from memory or from its name. When it can't be read, the thing stays.
[patterns/setup/setup.go:79](../patterns/setup/setup.go#L79)
```go
if owner != run {
	return fmt.Errorf("remove %s: %w", name, ErrNotOurs)
}
```

Proven when a second command sets up and removes something it shares a place with.
