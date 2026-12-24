# Reconcile what is declared with what is live

*Valid.*

- **Problem.** Schedules are declared in the code and live on the server. Created only when missing, a changed one never arrives; deleted and created again at every start, they lose their history, and one that somebody paused starts running.
- **Fits** a small set of named things that the code owns, such as schedules. Not things that people edit on the server: the next start would undo their work.
- **Costs** reading every one of them at each start, and a translation from what is live back to what is declared.

**Read the live one back into the declared type and compare the two whole.** A field added to the declaration is then compared as well; a list of comparisons written by hand forgets it. What no declaration could describe reads as the zero value, and so gets replaced.
[temporal/reconcile/reconcile.go:64](../temporal/reconcile/reconcile.go#L64)
```go
case current == declared:
	report.Unchanged = append(report.Unchanged, name)
default:
	if err := live.Update(ctx, name, declared); err != nil {
		return fmt.Errorf("update: %w", err)
	}
```

**Report what nobody declares, and never delete it.** A declaration can be missing by mistake. One failure doesn't stop the others.
[temporal/reconcile/reconcile.go:47](../temporal/reconcile/reconcile.go#L47)
```go
if _, ok := declared[name]; !ok {
	report.Undeclared = append(report.Undeclared, name)
}
```

**Several programs start at once, and people touch what is live.** Finding that another one created it first leads to an update, and an update leaves alone what isn't declared, such as a pause.
[temporal/internal/copying/schedules.go:93](../temporal/internal/copying/schedules.go#L93)
```go
if errors.Is(err, temporal.ErrScheduleAlreadyRunning) {
	// WHY: several workers start at once, and another one got here first.
	return s.Update(ctx, library, plan)
}
```
