# Shared memory budget

*Trial.*

- **Problem.** Every job is small enough by itself, and enough of them at once use up the memory and take the whole process down. A limit on how many run at once is a guess that is wrong as soon as their sizes differ.
- **Fits** jobs that have to hold their data in memory and have a known maximum. When the data can be streamed, stream it.
- **Costs** memory that stands idle, because each job holds its maximum even when it needs less. The share has to count bytes as they are in memory, which can be several times what was sent.

**A job takes its whole share before it starts.** Jobs that ask for more as they go can all end up holding some and waiting for the rest.
[patterns/memorybudget/memorybudget.go:32](../patterns/memorybudget/memorybudget.go#L32)
```go
if err := b.shares.Acquire(ctx, b.share); err != nil {
	return fmt.Errorf("wait for %d bytes of memory: %w", b.share, err)
}
defer b.shares.Release(b.share)
return job(ctx, &Share{size: b.share})
```

**A job that outgrows its share fails, by itself and with the numbers.** A share larger than the budget is refused at the start, because it would wait forever.
[patterns/memorybudget/memorybudget.go:47](../patterns/memorybudget/memorybudget.go#L47)
```go
if used := s.used.Add(bytes); used > s.size {
	return fmt.Errorf("%w: %d of %d bytes", ErrOverShare, used, s.size)
}
```

Proven when a second program holds its memory under a load that used to bring it down.
