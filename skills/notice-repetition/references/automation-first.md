# Automation-first principle

The single rule this skill embodies and imposes on everything it proposes:

> **Prefer scripts over inference.** Anything deterministic goes in shell. The
> LLM is engaged only for decisions that genuinely require language
> understanding.

We can write scripts to *perform* tasks. We can't write scripts to *decide*
ambiguous things. Tools handle the first; LLMs handle the second. Crossing the
line wastes tokens, slows everything down, and makes outcomes
non-reproducible.

## Why

- **Scripts are cheap.** Zero tokens per run after authoring.
- **Scripts are deterministic.** Same input → same output. Reviewable. Testable.
- **LLMs are expensive and non-deterministic.** Two calls return two answers.
  Trial-and-error loops compound the cost. Hide them behind a script wherever
  possible.
- **Subagents cost a separate context window.** Use them only when the work
  needs autonomous exploration the parent can't do inline. They are not a
  substitute for a shell script.

## Decision table

| Task | Owner | Why |
|---|---|---|
| Tokenize / normalize strings | script (awk/jq) | Deterministic transform. |
| Match by keyword overlap | script (grep/jq) | Lexical, not semantic. |
| Match by semantic similarity | LLM (batched, 1 call) | Needs language understanding. |
| File I/O, git, gh | script | Mechanical. |
| Detect intent in freeform user text | LLM | Natural-language only. |
| Generate prose proposal | script (template slot-fill) | Structured output from data. |
| Decide between ambiguous candidates | LLM (1 call returning choice) | Judgment. |
| `settings.json` / `CLAUDE.md` patching | script (idempotent jq merge) | Mechanical. |
| Cross-file consistency checks | script (grep/diff) | Mechanical. |
| Open-ended exploration of a codebase | subagent — only if inline grep fails | Last resort. |

## Batching

When multiple judgments need an LLM, make **one call returning a JSON array**.
Never N separate calls.

## Documentation requirement

Every skill that uses this framework MUST include a `## Automation Strategy`
section in its SKILL.md enumerating:

- Which steps run as scripts (deterministic).
- Which steps delegate to the LLM, and why language understanding is genuinely
  required.
- Whether multi-judgment calls are batched.

If a step's owner isn't obvious, mark `TODO: fill in` — the absence must be
visible to reviewers.

## When this skill itself violates the principle

If `notice-repetition` ever finds itself making N separate LLM calls where one
batched call would do, or invoking a subagent for work that fits in a shell
pipeline, that is a bug in this skill. File it against
`skills/notice-repetition/`.
