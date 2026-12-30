---
name: notice-repetition
description: >-
  Use when the user describes a recurring procedure ("we keep doing X", "every
  time I…"), when the weekly session-start summary lists recurring patterns,
  or via direct `/notice-repetition`. Scans the agents' transcripts for the
  last week, clusters similar tool calls, and proposes reusable scripts or
  skills targeting the best-matching repo under NOTICE_REPETITION_ROOT. Also
  shows what agents do in a row and why (procedure, failure with a fallback,
  loop), to find guardrails for small models.
allowed-tools: [Bash, Read, Edit, Write, Grep]
metadata:
  version: 2.1.0
  author: gugabfigueiredo
---

# Notice Repetition

## Overview

Spots repeated agent actions across sessions and proposes turning them into
reusable scripts or skills. Embodies and emits the **automation > inference**
framework: every step that can run in shell does, and every artifact it
proposes carries the same mandatory `## Automation Strategy` declaration.

Scope: one interval of transcripts (`NOTICE_REPETITION_INTERVAL`, 7d), 3+
occurrences threshold, host repo discovered by tool-affinity against the repos
under NOTICE_REPETITION_ROOT (no hardcoded targets).

## Agents

The core never reads an agent's files. Each agent plugs in under
`agents/<name>/`:

- `extract.sh <cutoff-epoch>` (required): prints one TSV row per tool call
  made since the cutoff — `tool \t session \t epoch \t input \t sample`. Map
  the agent's tools onto the canonical names: `Bash` (input = the command),
  `WebFetch` (the url), `WebSearch` (the query), `mcp__*` (sorted input keys
  joined by space); any other tool keeps its name with an empty input. Prefix
  `session` with the agent name. Print nothing when the agent has no
  transcripts.
- `steps.sh <cutoff-epoch>` (optional): the same calls for the sequence report,
  in order, one JSON object per line: `session`, `at`, `done`, `tool`, `input`,
  `error` (empty when it worked), `thought` (what the model thought before it).
  A memory shortening is a line with `session`, `at` and `mark`.
- `skill-dirs.sh` (optional): prints the agent's own skill folders, one per
  line, for the overlap check. `~/.agents/skills` is always scanned.
- A session hook (optional), wired in the agent's own settings, that runs
  `scripts/notice-repetition.sh --due` and shows its output when there is any.

Shipped: `claude` (transcripts in `~/.claude/projects`, SessionStart hook) and
`goose` (its `sessions.db`, with `steps.sh`).

## Sequences: ask why before proposing anything

```bash
scripts/notice-repetition.sh --sequences [--window=7d] [--min-count=3]
NOTICE_REPETITION_GOOSE=~/.local/share/battletest scripts/notice-repetition.sh --sequences
```

A count says that something repeats, not why. The report shows what failed, what
came next until something worked, changes that left the tests red, the first
steps after a memory shortening, and sequences that come back. It gives no
verdict. For each one, ask:

| Why does it happen? | What to propose |
|---|---|
| A procedure the model chose | Nothing, or a script |
| Something fails and it falls back | Go straight to what works: a guard or a tool less |
| The same thing keeps failing | A stop that makes it rethink |
| It forgot where it was | Keep its state, not a script for starting over |

Check the fallback before proposing it: "works every time" can move the problem
elsewhere. Say how many sessions and models it rests on, and test one change at a time.

## Automation Strategy

- **Scripts (deterministic):**
  - `find-repetition.sh` — runs every adapter, awk normalization, jq grouping.
  - `merge-clusters.sh` — coalesce by `(tool, binary, primary-subcommand)`.
  - `classify-cluster.sh` — rule-based kind/parameterized/suggested_name.
  - `discover-target-host.sh` — filesystem + keyword affinity scoring of
    candidate repos. No language judgment.
  - `check-overlap.sh` — grep + jq overlap on names/descriptions.
  - `draft-proposal.sh` — template slot-fill from `references/`.
  - `apply-proposal.sh` — file write, branch, commit. `gh` for cross-repo PRs.
  - `find-sequences.py` — sequences, failures and fallbacks, from the adapters'
    `steps.sh`. Tests: `test-find-sequences.py`.
  - `notice-repetition.sh --due` — the weekly gate the session hooks call.
- **Inference (decision-making only):**
  - Mid-confidence overlap judgment (similarity 0.4–0.7): ONE batched LLM
    call returning a JSON verdict array. Never N separate calls.
  - User refinement during approval (rename, scope, custom tweak).
  - Recognising that the user just described a recurring procedure.
- **Batched LLM calls:** all multi-cluster judgment goes through one call.
- **No agentic loops, no subagents.** Every LLM touchpoint is a single,
  short, structured call.

## Prerequisites

- `jq`, `awk`, `find`, `git`, `gh` on PATH.
- At least one agent adapter whose transcripts exist.

## Configuration

- `NOTICE_REPETITION_INTERVAL`: how often `--due` scans, and the window it
  scans (`7d`, `72h`). Default `7d`. Also the default `--window`.
- `NOTICE_REPETITION_ROOT`: directory whose child git repos are the candidate
  hosts for proposals. Unset: every proposal is `host-tbd`.
- `NOTICE_REPETITION_GOOSE`: a Goose `sessions.db`, or a folder to search for
  them, such as battle-test results. Default: the user's own.
- `NOTICE_REPETITION_AUTHOR`: `metadata.author` for proposed skills. Unset:
  the `<author>` placeholder stays.

State (scan cache, last `--due` run) lives in
`$AGENT_STATE_DIR/notice-repetition/`.

## Workflow Steps

1. **Scan.** `notice-repetition.sh --full` runs the full pipeline
   (`find-repetition.sh | merge-clusters.sh | per-cluster classify → discover
   → check-overlap → draft-proposal`).
2. **Surface proposals.** Print verbatim.
3. **Batched LLM judgment** for `needs_review: true` clusters: one call
   returning a JSON array of verdicts.
4. **User judgment.** Accept all, accept subset, rename, skip. For
   `host-tbd`, user picks a target repo.
5. **Apply.** `notice-repetition.sh --apply --ids=<list>`. Writes the
   artifact, creates a branch from `origin/main`, commits. Cross-repo: prints
   the `gh pr create --draft` invocation (does not push without user consent).

## Edge Cases & Pitfalls

- **Empty window:** scanner returns `[]`; `--full` and `--summary` say "no
  recurring patterns above threshold", `--due` prints nothing.
- **`--due` stamps before scanning**, so a failed scan waits a full interval.
  Delete `$AGENT_STATE_DIR/notice-repetition/last-run` to force the next one.
- **No host above affinity threshold (< 0.2):** proposal is `host-tbd`. User
  picks a repo at approval time.
- **Anchor missing for `extend-existing`:** falls back to `new-*` and notes
  the missing anchor.
- **Push policy:** never auto-push. `apply-proposal.sh` commits locally and
  prints the `gh pr create` command for cross-repo. User runs it.

## Verification Requirements

- `find-repetition.sh --json | jq length` returns ≥ 0 against live
  transcripts.
- `notice-repetition.sh --due` run twice in a row prints at most once.
- Every emitted skill proposal carries the canonical frontmatter and a
  `## Automation Strategy` section (populated or `TODO: fill in`).
- The skill's own SKILL.md passes that same check (this file).

## References (the embedded framework)

- `references/automation-first.md` — principle + decision table.
- `references/skill-template.md` — canonical SKILL.md template (used by
  `draft-proposal.sh` for new-skill proposals).
- `references/script-template.md` — canonical bash skeleton with the
  `<!-- notice-repetition: extend here -->` anchor.
- `references/install-template.md` — canonical idempotent install.sh shape.
- `references/extend-template.md` — for `extend-existing` proposals.
- `references/host-tbd-template.md` — for proposals with no clear host.
