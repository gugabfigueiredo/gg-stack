# Rules and what enforces them

Prose asks, a check makes sure. When a mistake comes back, move its rule as far up this list as it goes:

1. **Design**: the mistake can't be written, such as a type that only a checking constructor makes.
2. **Check**: a script refuses it or warns, and its message names the way on.
3. **Words**: a rule in a skill or guide. The last resort, because small models don't follow prose reliably.

`test/rules_test.py` fails when a check is missing here, a row names a check that is gone, or a test it names
doesn't mention the check.

- **Stops**: work can't go on. **Fails**: the script ends with an error, and whoever runs it decides. **Warns**: it only says so.
- **Proven by**: a test in which the check catches the mistake. **none** is work still to do.

## Go code

`gocheck` runs with the `go-test` skill, on the lines a branch adds. There it only warns, and it keeps quiet about a
rule that the package already broke three times before: there the repo's own way wins. gg-stack's own code is held to
all of them: `go/scripts/test.sh` fails on any.

| Rule | Check | Effect | Proven by |
|---|---|---|---|
| An HTTP client has a timeout | `http-client-timeout` | warns | `go/gocheck/check_test.go` |
| What is read from outside has a limit | `unbounded-read` | warns | `go/gocheck/check_test.go` |
| A failed close is a failed write | `close-error-unused` | warns | `go/gocheck/check_test.go` |
| Log an error or return it, never both | `log-and-return` | warns | `go/gocheck/check_test.go` |
| A wrapped error keeps its cause | `error-not-wrapped` | warns | `go/gocheck/check_test.go` |
| An error says what was done, without "failed to" | `error-failed-to` | warns | `go/gocheck/check_test.go` |
| An error starts in lowercase | `error-uppercase` | warns | `go/gocheck/check_test.go` |
| `"error"` is the key for errors in a log | `log-error-key` | warns | `go/gocheck/check_test.go` |
| Return an error, don't panic | `panic` | warns | `go/gocheck/check_test.go` |
| Start-up work is in a constructor or `main`, not in `init` | `init-func` | warns | `go/gocheck/check_test.go` |
| The logger and the clock are passed in | `package-logger-or-clock` | warns | `go/gocheck/check_test.go` |
| A package is named after what it provides | `layer-package-name` | warns | `go/gocheck/check_test.go` |
| An interface is named for what it does, without an `I` in front | `interface-i-prefix` | warns | `go/gocheck/check_test.go` |
| A test case says what it expects | `test-case-name` | warns | `go/gocheck/check_test.go` |
| No comment above a test case; `pkg/` doesn't import `internal/` | `style-check.sh` | warns | `skills/go-test/scripts/test-style-check.sh` |

## While an agent works

Which agent runs which guard: [hooks/README.md](hooks/README.md).

| Rule | Check | Effect | Proven by |
|---|---|---|---|
| A comment gives a reason from outside the code | `comment-guard.py` | stops | `hooks/comment-guard_test.py` |
| Look the problem up before the first Go code | `gg-stack-guard.py` | stops, once | `hooks/gg-stack-guard_test.py` |
| Production code is changed in a worktree | `worktree-guard.py` | stops | `hooks/worktree-guard_test.py` |
| A branch or PR starts through its skill; merging and force-pushing are for people | `skill-route-guard.py` | asks or stops | `hooks/skill-route-guard_test.py` |
| Work from the latest default branch | `fresh-guard.py` | stops | `hooks/fresh-guard_test.py` |
| One session in a file, no write from an old version | `file-guard.py` | stops | `hooks/file-guard_test.py` |
| After two failed fixes, another cause first; in Goose also: a test fails before the fix and passes after it | `bug-fix-guard.py` | stops | `hooks/bug-fix-guard_test.py` |
| A plan made in plan mode has the CATS shape | `plan-gate.sh` | stops | `test/setup_test.py` |

## Cards, PRs and messages

| Rule | Check | Effect | Proven by |
|---|---|---|---|
| A card or PR has the CATS shape | `cats-check.sh` | fails | `skills/cats/scripts/test-cats-check.sh` |
| A plan has a Case, an Approach, a Target and one place marked as now, and is never saved from an old copy | `plan.sh` | fails | `skills/plan/scripts/test-plan.sh` |
| A branch is complete, ahead and tested when it is pushed; without tests to run it says so | `pr-preflight.sh` | fails | `skills/pr/scripts/test-preflight.sh` |
| A PR says what its diff holds | `pr-verify-body.sh` | warns | `skills/pr/scripts/test-verify-body.sh` |
| A push doesn't close a PR that builds on the branch | `pr-push-guard.sh` | fails | `skills/pr/scripts/test-push-guard.sh` |
| A version marker names the module that was changed, and `!` says what breaks | `commit-check.sh` | warns | `skills/pr/scripts/test-commit-check.sh` |
| A merge doesn't undo the base's work | `merge-scope-check.sh` | warns | `skills/pr/scripts/test-merge-scope-check.sh` |
| A card in a message is a link, nobody is told "no rush", and a reply describes only what is pushed | `comms-check.sh` | fails | `skills/comms/scripts/test-check.sh` |
| A draft counts only when it was saved | `draft-check.sh` | warns | `skills/slack/scripts/test-draft-check.sh` |
| A deck shows its slides and cites the report | `deck-check.sh` | fails | `skills/weekly-review/scripts/test-deck-check.sh` |

## gg-stack itself

| Rule | Check | Effect | Proven by |
|---|---|---|---|
| A page quotes the code as it is | `check-guide.sh` | fails | `go/scripts/test-check-guide.sh` |
| A package has a role, and imports only what that allows | `check-imports.sh` | fails | `go/scripts/test-check-imports.sh` |
| No private names in files, paths, commits or tags | `check-names.sh` | fails | `go/scripts/test-check-names.sh` |
| Every playbook ends with the same three verdicts | `check-verdicts.py` | fails | `skills/playbook/scripts/test-check-verdicts.py` |

## Only in words

Rules a script could decide, and nothing decides yet.

| Rule | Where it stands | What could check it |
|---|---|---|
| A Temporal activity states its full `RetryPolicy` | `go/STYLE.md` | `gocheck` |
| A workflow is called by its function, not by a string | `go/STYLE.md` | `gocheck` |
| A waiting loop also ends when its context does | `go/STYLE.md` | `gocheck` |
| `main` only puts the program together: no types, methods or flags in `package main` | `go/STYLE.md` | `gocheck` |
| A package imports no package of ours to build what it declares | `go/STYLE.md` | `check-imports.sh` holds the CLI example to it; `gocheck` could do it in any project |
| A small interface is declared by its consumer | `go/STYLE.md` | `gocheck` |
| Tests follow testify's own habits | `skills/go-test/SKILL.md` | `style-check.sh` runs `testifylint` where it is installed; no test shows it |
| A constructor starts no goroutine | `skills/code-style/SKILL.md` | `gocheck` |
| No solution code before the questions are answered | `skills/build-new/SKILL.md` | a guard that reads the record |
| A report's `Verdict: Done` has a command and its output | `skills/playbook/SKILL.md` | a check of the report. For a bug in Go, `bug-fix-guard.py` runs the tests itself, but doesn't read the report |

What needs judgment stays in words, such as whether a package has one responsibility.
