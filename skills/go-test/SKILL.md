---
name: go-test
description: Run Go tests via scripts/go-test.sh (build first, then a compact pass/fail verdict), and write Go tests in the table, Temporal and interaction shapes with whole-struct assertions. Use when the user wants to run tests, debug a failing test, or write new tests in a Go module.
---

# go-test

## Running tests

```bash
<this skill's dir>/scripts/go-test.sh [-C <module-or-worktree>] [pkg ...]
<this skill's dir>/scripts/go-test.sh --full [-C <dir>] <pkg>   # scoped, then full ./...
```

Builds the requested scope first (a compile error otherwise surfaces as dozens
of confusing test failures), then tests it. Output is a verdict: a green run is
one line, a red run is the failing packages and assertion lines only, capped.
Raw `go test ./...` on a large repo emits enormous logs — don't run it directly
and read the whole thing into context.

**Default to the full module (`./...`)** — cross-package breakage is common and
fast feedback beats a few saved seconds. Scope to specific packages while
iterating on one area, then use `--full` before opening a PR.

If it reports `BUILD FAILED`, fix the compile error first; the listed error
sites are deduplicated, so a repeated root cause appears once per call site.

For a one-off flag the script doesn't wrap (`-run`, `-race`, `-count=1`,
`-coverprofile`), call `go test` directly — but pipe it, don't dump the log.

## Writing tests

Pick the shape, then **read the reference file and copy it**. Each one is
self-contained and carries the full worked example:

| Situation | Reference |
|---|---|
| Default. The returned value is the assertion. | `reference/table-test.md` |
| A Temporal workflow or activity. | `reference/temporal-test.md` |
| The *calls* are the assertion, not the return value. | `reference/interaction-test.md` |
| A real dependency is involved. | Integration test — don't mock past it. |

All three are the same model: one table of cases, collaborators supplied as
stubs in the table row, expectations asserted whole.

### The rules, in short

- **Case names are `<scenario> - should <expectation>`.** The scenario says what
  is special about this case (happy path, which collaborator fails, which input
  is over a limit); the expectation states the result and starts with "should".
  Never phrase a name as a claim about what the code does (`sorts the specs`) —
  it must read as the expectation being checked (`specs out of order - should
  return them sorted`). The scenario is never the function under test: `t.Run`
  already nests the case under `TestFoo_Bar`, and a function-name prefix is the
  part that gets copy-pasted wrong into a sibling test.
- **The name is the only statement of the expectation.** No doc comment above a
  test func, none above a case, none inside an expected struct explaining a
  field. If a name needs a comment to be accurate, rename it; two behaviours
  under one vague name become two tests. A comment is fine only for a mechanic
  no name can carry, such as why a time bound is compared with a tolerance.
- **Assert whole structs.** `assert.Equal(t, tc.expectedOutput, output)` on the
  entire value. Extracting `output[0].Field` loses the correlation between
  fields and hides the blast radius when a transformation shifts something else.
  A genuinely non-deterministic field (a timestamp, a generated id) gets zeroed
  or normalised, and the rest is still compared whole.
- **Compare errors by printed text**, with `require.EqualError`, so wrapping,
  joining and order stay free to change. `require.Error` before it is redundant.
  `errors.Is`/`As` only when the sentinel itself is the subject of the test.
- **Keep asserting the output in the error path.** With `expectedOutput` unset it
  pins "no partial output on error". No early `return` in the error branch.
- **Stubs embed the interface they satisfy**, are declared package-level at the
  bottom of the test file, and expose `XOutput` / `XError` per method. A
  `XCalledWith` recorder must be paired with an `expectedXCalledWith` table
  field — an unread recorder is dead code.
- **The loop body stays trivial.** Construct, call, branch on the error, assert.
  Shared immutable setup is hoisted above the loop; per-case data lives in the
  row.
- **Helpers for inputs, never for expectations.** Hiding a constructor the test
  doesn't care about is fine. Hiding expected fields defeats the point.
- **Verbosity across cases is the price of isolation.** Don't refactor cases into
  shared fixtures or a base case with overrides.
- **A no-op logger in plain unit tests** (e.g. `slog.New(slog.DiscardHandler)`,
  or the codebase's own no-op constructor) — never a real one, which writes
  output into failing test logs. A Temporal suite instead sets its own logger on
  the env in `SetupTest`.
- **Interaction tests use testify/mock**: `On(...)` with the concrete argument
  for every input the test is about, `mock.Anything` for an input it doesn't
  care about, and `AssertExpectations(t)` on every mock at the end. Pin the
  calls that must not happen too: a cache-hit case proves the backend was never
  called. Never a `mock.MatchedBy` that checks only the field the change touched.
- **`pkg/` holds the contract** (the types callers compile against) and never
  imports the module's `internal/`. When it does, move the wire types into
  `pkg/` and point the internals at them; splitting the module is not the fix.
- **Cover every way the code can fail**, and every outcome a caller can
  reasonably expect: each returned error, branch and default, a caller that
  cancels, an answer cut short, empty and boundary values. Assert what is left
  behind too: nothing returned, saved or left open. A bug may come from unknown
  or unreasonable input or a broken contract, never from a case nobody covered.

`scripts/style-check.sh` prints `WARN` for lines the branch adds that break these
rules. `go-test.sh` and the `pr` skill's preflight both run it:

- testify hygiene (testifylint), through `golangci-style.yml` as a second pass that never replaces the repo's config
- a comment above a case's `name:`
- a file under `pkg/` importing the module's `internal/` packages

A warning never fails a run, but fix it before the PR.

## Don't

- Don't mock the database when integration tests exist. Mock-vs-real divergence
  is a classic source of green tests over broken code.
- Don't fake a failure that can't be caused. Question the branch first: remove
  it, or inject what fails. If it has to stay, leave it untested and say so.
- Don't commit non-deterministic test data. Fixed seeds, fixed timestamps.
- Don't comment what a case asserts. The `name:` field is the only statement of
  the expectation; a comment restating it is the copy that goes stale.

## Configuration

None. The script takes everything from its flags (`-C`, `--full`, packages).
