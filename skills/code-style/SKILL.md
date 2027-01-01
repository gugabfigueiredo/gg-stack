---
name: code-style
description: The house coding style for Go, shell, Python and SQL — naming, errors, functions, config, logging, commits — plus how to scope a change and the hooks and gates that enforce the rules. Go patterns are looked up by problem in gg-stack (~/.local/share/gg-stack/current/go/README.md); the rest in reference/<lang>.md. Comments are governed by the comment-guard hook and Go tests by the go-test skill; this skill defers to both. Use before writing or reviewing code in any repo, when starting a new project, or when asked how code should look here.
---

# code-style

One rule outranks the rest: **in a repo with its own conventions, match the
repo.** A linter config, an existing `I`-prefix habit, a logger wrapper, the
module's try/except shape — the surrounding code wins over this guide. This
guide decides only where the repo is silent, and for new projects.

## Language references

Read the one you are writing before the first edit:

| Language | Reference |
|---|---|
| Go | gg-stack: the problems in `~/.local/share/gg-stack/current/go/README.md`, then only the pattern that is yours in `guide/`, found with `find-pattern.sh`; general rules in `STYLE.md` (gg-stack-guard shows you the problems on the first Go write) |
| Shell (bash) | `reference/shell.md` |
| Python | `reference/python.md` |
| SQL and migrations | `reference/sql.md` |

TypeScript has no house rules: match the repo.

## Every language

- **Names carry intent.** A name that needs a comment is the wrong name.
  Comments follow the comment-guard hook: `WHY:` plus external context, or a
  short doc on an exported identifier, nothing else.
- **Small functions, about 20–30 lines.** A longer one is a list of steps
  that each want a name.
- **Standard library first.** Add a dependency only for what the stdlib
  cannot do reasonably (a driver, a protocol, a parser). No frameworks for DI,
  config or CLI parsing in new code.
- **Config from the environment, validated at startup.** Required values fail
  fast with `X is required`; defaults are explicit next to the read.
- **Errors say what failed and, when a human reads them, what to do next.**
  `"%s already exists and is the source of truth; edit it, or pass -force to
  replace it"`. Lowercase, no trailing period.
- **Hand-written SQL, no ORM.** Plain queries are easier to read, review and
  tune.
- **Fakes over mocking frameworks** where the language allows: a small
  hand-written type that records calls and returns canned values.
- **A fake of an external service can be a real binary** (`cmd/fake-<svc>`),
  so local runs exercise the real wire.

- **Preconditions are enforced, not promised.** A function rejects input that
  breaks its contract, or the contract becomes a type whose only constructor
  checks it (parse, don't validate). Fail loudly.

## How to change code

- **Smallest change that achieves the goal.** No version gates, feature
  flags or legacy branches unless you can name the in-flight risk they cover.
  No "implement now, clean up later" PR splits. No wrapper type around two or
  three plain fields. Small never means untested: tests cover every
  way the changed code can fail and every outcome a caller can reasonably
  expect.
- **Implement a tight directive exactly**: no added gates, helper types or
  prose.
- **Additive config changes.** When extending a config, a scope choice
  applies only to what you add; never rescope or refactor what already works.
- **Audit the layer underneath.** When a change builds on earlier work, ask
  whether that layer still earns its keep, and offer the removal in the same
  change.
- **The spec is the single source of truth.** Write a decision into it when
  it is made; check it is current before building from it.
- **Pull before reasoning about a checkout** (`git pull --ff-only`); local
  clones go stale by months. Pin the dependency version `go.mod` references
  before reading a module cache.
- **Tools through mise.** Install with `mise use`, run with
  `mise exec -- <cmd>`, aliases with `mise shell-alias`. A broken shim gets
  fixed (`mise use -g tool@ver`), never bypassed by absolute path.
- **When unsure an action is safe, hand it to the human.** Commits, service
  start/stop and anything touching the agent's own runtime default to the
  human.

## Hooks and gates

These run whether or not you remember them. Work with them; never route
around one.

| Gate | When | What it enforces |
|---|---|---|
| `~/.agents/hooks/comment-guard.py` | before every file write, and a sweep when the turn ends | Only `WHY:` comments, directives, banners and ≤2-line docs on exported identifiers |
| `~/.agents/hooks/gg-stack-guard.py` | first write of a session in a language gg-stack has a table of problems for | The problems gg-stack has a pattern for are seen once; only the pattern that fits is read |
| `~/.agents/hooks/fresh-guard.py` | first tool call into a repo each session | A checkout on its default branch must not be behind origin: `git pull --ff-only` first; if it cannot fast-forward, report to the human |
| `~/.agents/hooks/bug-fix-guard.py` | once the `bug-fix` skill is loaded or the user's message asks for a fix, where it is wired (Goose) | Code changes only after your own test failed; no ending on failing, hung or untested code, nor in Go with tests the change broke, or own tests that don't fail on the original code |
| `~/.agents/hooks/session-digest.sh` | session start | Repo, branch, ahead/behind, dirty count — don't re-run those git calls |
| `pr` skill → `pr-preflight.sh` | before any push | Feature branch, clean tree, commits ahead, `gh` authenticated, the tests green (`$PR_TEST_CMD`, or the root Go module and every one the branch touches) |
| `pr` skill → `pr-verify-body.sh`, `cats` → `cats-check.sh` | when a PR body is saved | Notes where the body and the diff differ; it stops nothing |
| `go-test` skill → `go-test.sh` | every Go test run | Build first, compact verdict |
| Repo linters and CI (`.golangci.y*ml`, `just lint`, `.github/workflows`) | per repo | Whatever the repo set; it outranks this guide |

A failed gate prints its reason: fix that cause, don't re-run the underlying
commands to investigate, and never skip it (`--no-verify`, deleting the hook,
editing through the shell to dodge it).

## Commits

Conventional Commits, scoped by the area touched:

```
fix(crm): name the permissions a refused object needs
```

- The subject states the **effect**, not the edit: `stop revoking credentials
  on a 403`, not `change error handling in client.go`.
- Lowercase after the prefix, imperative, no trailing period.
- A body when the why is not obvious: one prose paragraph, then bullets.
- Prefix the ticket id when the repo does (`[ABC-123] fix(crm): …`).

## Don't

- Don't import this guide's preferences into a repo that already decided
  otherwise — consistency inside a codebase beats personal style.
- Don't add a library to save ten lines.
- Don't log an error and also return it; one of the two owns it.
- Don't start goroutines or background loops from a constructor.
