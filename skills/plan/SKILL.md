---
name: plan
description: The local plan of a project — why it exists, its slices and their own slices, where the work is now, and everything put off for later with what should bring it back. Runs scripts/plan.sh to show, save, list, refresh and archive plans; the body follows CATS (the `cats` skill) and the state of cards and PRs is read live. Use when asked what the plan is, what we are working on or where we are, to resume or plan a task, when an approach is settled or changes, and whenever something is put off, left open or waits for an answer, so that it is written down instead of remembered.
---

# plan

**Never hold deferred work in memory; write it in the plan.** Whenever you put
something off (a finding outside the task, an open question to the user, a step
that waits for another), add it to `## Deferred` in the same turn, with what
should bring it back. Then you can forget it: `show` brings it back. Unload
whatever else you are carrying whenever it makes sense, and always before a long
run, a handover or the end of a session. See [Deferred](#deferred-write-it-down-instead-of-remembering-it).

## One plan per project

**New work in a project is a slice of its plan, not a new plan.** Before a
`save` under a new name, run `list --all`: when the project has a plan, add a
`###` there, or a `####` under the slice it belongs to. Several plans for one
thing drift apart, and one decision then has to be written in each.

A project gets its own plan when it stands alone: it would go on if the other
one stopped. A repo isn't a reason by itself; one plan may span several.

**Keep it small enough to read whole**, about 3,000 words. What was measured or
learned goes to a document in the repo, next to what it is about, and the slice
keeps one line and the path. A finished slice shrinks to what it left behind.

## Commands

A task's plan is local and lives outside every repo, in `$PR_PLAN_DIR`, one
markdown file per task. **The issue tracker is the outward record — the plan is
not uploaded there.**

```bash
scripts/plan.sh show  [--task <slug> [--archived]] [--part <text in a heading>]
scripts/plan.sh list  [--all | --archived]
scripts/plan.sh open  --task <slug>      # a copy to edit; prints its path
scripts/plan.sh save  --task <slug> [--repos a,b] [--file <that copy>]
scripts/plan.sh refresh [--task <slug>]
scripts/plan.sh ignore|unignore --task <slug>
scripts/plan.sh archive --task <slug> [--confirm]
scripts/plan.sh unarchive --task <slug>
scripts/plan.sh check [file]       # CATS gate only, saves nothing
scripts/plan.sh template
```

**Every change starts with `open`.** Other sessions, and your own helpers, save
to the same plan.

1. `open` writes a copy of the plan as it is now and prints its path.
2. Edit that file in place: put your change in, keep the rest. Never replace it
   with text you already have; that removes what others added.
3. `save --file <path>`. It prints the lines of the plan it removed, and the file that
   keeps the text from before: if one wasn't yours to remove, open again and put it
   back. The copy is used up; the next
   change is `open` again.

A helper that changes the plan runs its own `open`; two never share a copy.

Keep the copy's first line, it says which version you started from. When the
plan was saved meanwhile, `save` refuses, shows what the other one wrote and
changes nothing: open again and put your change into the new copy. Don't save
text you read or wrote earlier in the session, and don't save what `show`
prints; it adds the live state of cards.

**Tracking the work is the plan's job.** `show` is the answer to "where are
we" — the `here` line, a progress line, then the body with each card's live
state printed under its own heading. Reading the plan is the whole operation; there is nothing to
cross-reference and nothing to infer.

**Keyed by task, scoped to the session.** Without `--task`, `show`, `list` and
`refresh` see only plans this session's own saves are recorded in — never
another session's. **Reach another session's plan only when the user names it
or asks for it**: `list --all` is the cross-session index, `--task <slug>`
opens one, and a `save` then takes it on. Resuming weeks later is exactly that:
the user names the task. Do not read `$PR_PLAN_DIR` directly; going around the
script goes around the scope.

**`ignore` hides a plan from this session for good** — gone from the defaults,
refused by `--task` and by `save`. `list --all` is the one place it still
shows, marked `ignored`. Run it when the user says to ignore a plan; only
`unignore`, on their word, brings it back.

**`show --part S4` prints one slice and what is nested in it**, after the usual
header. Use it once you know where you are; read the whole plan when you open it.

**`archive` hides a plan from every session**, `list --all` included. Without
`--confirm` it only prints what it would archive and exits 3: show the user
that, and pass `--confirm` only on their explicit yes in this turn — never on a
prior approval, never on your own initiative. Archived plans surface only
through `--archived` (`list --archived`, `show --task <slug> --archived`), and
only when the user asks for them.

## The body is CATS, and the Approach is child CATS

Same structure as the card and the PR, so the three chain. Start from
`plan.sh template` (`reference/plan-template.md`); the sections themselves are
specified by the `cats` skill.

What is specific to a plan: **`## Approach` is a list of child CATS, one per
card**, and the heading is the declaration.

```
### ABC-123 — keep the generic default out of source-specific parsers
Case: the generic fallback masks the parser's own message.
Target: a parser failure names its own source in the service logs.
Story: <once known — delete the line until then>
```

Work that has no card — tooling, a spike, a chore — takes the literal
`### (no card) — <slice>` instead, and renders as `local  no card — this plan
is the only record`. Saying there is no card is not guesswork; silently
dropping the slice out of the Approach would be.

**A slice too big for one Case nests**: its own slices are `####` headings of the
same form, each with its Case and Target. Nothing nests deeper; a slice that
needs more is a project of its own or a document.

`save` enforces this: a body without `## Case`, `## Approach` and `## Target`
is refused, and so is a `###` or `####` heading that is neither a card id
(`[A-Z]+-[0-9]+`) nor the literal `(no card)`. A refused save leaves the stored
plan untouched. The `cards:` frontmatter is derived from the headings on every
save — never hand-maintained, so it cannot disagree with the body.

**Write only what is underivable, which means never a PR number.** A child
block holds the one line of Case and Target that the card and the PR do not
already carry. The branch, the PR, its checks and whether it landed are read
live at `show` time and printed under the heading:

```
### ABC-101 — default message for unmapped errors
    merged  api #1122  3d ago
            https://github.com/example-org/api/pull/1122
### ABC-102 — the importer names its source
    draft   api #1149  hold:deploy,deploy/approval  MERGEABLE  17h
            https://github.com/example-org/api/pull/1149
### ABC-103 — the exporter on the new worker
    branch  api  abc-103-exporter-on-the-new-worker  (no PR yet)
### ABC-104 — the webhook names its source
    todo    no branch, no PR
```

So the save points are the ones where **thinking** changed — a card added, an
approach settled, a slice rejected and why, something put off. Carding, branching and opening a PR
need no save at all; they are picked up on the next `show`. The one thing to
add by hand is a new `###` block when a card joins the task, and `--repos` when
it reaches a repo the plan did not list. Repo names are directory names under
`$PR_WORKSPACE_ROOT`.

## YOU-ARE-HERE marks the position

Exactly one heading, `##` to `####`, ends in ` - YOU-ARE-HERE` — where the work is
now, so the position can be lifted from the plan at any time without reading
it through:

```
### ABC-102 — the importer names its source - YOU-ARE-HERE
```

`save` refuses a body with none or with more than one. `show` prints the tagged
heading on its `here` line and marks it `◀ YOU ARE HERE` in the body.

**Move it when the plan advances** — the work moves to the next slice, or back
to a section heading when the Approach itself is being reworked — and save in
the same turn. The tag is the one position the plan records by hand; the PR
state under it is still derived. A merged PR does not move it: a card is done
when its tracker state says so. When the tagged card's PRs have all merged,
`show` warns that the tag may be behind.

A card the ledger says this plan's sessions opened a PR for, with no `###`
block, is reported at the end of `show` as untracked — that is the guesswork
the plan exists to remove.

## Deferred: write it down instead of remembering it

What is put off lives in `## Deferred`, not in anyone's memory. An agent's
memory ends with the session or its next summary, and a thing nobody wrote down
comes back only when it hurts.

```
## Deferred
- When the guards are tried in daily use: move the everyday Goose to 1.64; 1.31 has no hooks.
- When the user answers: may ~/.paperclip be deleted? Asked 2026-12-22. Not without a yes.
```

- **Write it in the turn you put it off**, not at the end.
- **Start with `When <what makes it relevant>:`**, an event you will notice: a
  slice starting, a run ending, an answer, a file being touched. "Later" isn't
  one. `save` refuses an item without it.
- **Say enough to start cold**: what, why not now, where it was seen (`file:line`,
  a command, a path). Whoever picks it up has none of your context.
- **Deferring is not deciding.** An item gives no permission. What needed the
  user's yes still needs it.
- **It goes in the plan whose work brings it back**, which may be another of this
  session's plans. None fits: start one, or ask.

`show` prints how many are waiting. **Read them when you open a plan, when
YOU-ARE-HERE moves and before you call the task done.** What has become relevant
is done now or becomes a `###` slice; either way its line goes. Drop one that no
longer matters, and tell the user. A plan with items waiting isn't archived
until each is done, moved or dropped.

## Staleness is a gate, not a label

A plan not saved for `$PR_PLAN_STALE_DAYS` days is STALE, and `show` says so
above the body. **Do not act on a stale plan as if it were current.** Run
`plan.sh refresh` — it fetches each repo the plan names and prints how far the
default branch moved since the plan was written, with the commits — then
re-read the code it touches and re-evaluate the Approach against what landed.
Then scan the cards: read each declared card's state in the issue tracker and
move ` - YOU-ARE-HERE` to the heading the work is actually at — the first slice
not done. Only rewriting the plan with `save` clears STALE; there is no touch command,
because the point is the re-evaluation and not the timestamp.

The threshold is deliberately short: in an active repo, a week or two is
routinely dozens of commits — easily the window in which someone else ships
the thing the plan was going to build.

## The plan holds state; the repo holds reference

Two layers, and a document belongs to exactly one of them.

| | Plan — `$PR_PLAN_DIR/<task>.md` | Reference — `<repo>/docs/<name>.md` |
|---|---|---|
| Scope | one task, one cycle | one mechanism, indefinitely |
| Holds | cards, PRs, sequencing, dispositions, dated findings, what is blocked on whom | how the thing works, the contract for joining it, how to verify it |
| Shape | CATS, child CATS per card | whatever the subject needs |
| Lifetime | archived when the task closes | lives as long as the code |
| Tracked | no — local, never uploaded | **yes — committed, reviewed in the PR that changes the behaviour** |
| Goes stale | by design, and `show` says so | only if the code moved and nobody updated it |

**The test: would this sentence still be true in six months if the work
succeeded?** "Retries are capped by the client, not the caller" — yes,
reference. "4 of 6 clients are migrated" — no, plan. "A
conclusion of 'nothing failed' must cite the 30-day log, not the 24h cache" —
yes, reference; it is a method trap, not a finding.

A `docs/*-plan.md` in a repo is the smell this rule exists to remove: it is a
plan wearing a doc's clothes, so it is untracked (because it changes daily),
unreviewed (because it is untracked), and the single place both layers rot
together. When you touch one, split it — the mechanism into a tracked
`docs/<name>.md` with the `-plan` suffix dropped, the state into a plan — and
leave the old file with a deprecation header rather than deleting it, since an
untracked file has no history to restore from.

Cross-link both ways, and **restate nothing**. The reference doc names the
plans that own its state; each plan names the reference doc and says it
restates none of it. Two plans must never both declare the same card — a second
hand-maintained copy of a card table is exactly what drifts, and it is what
`show` deriving PR state exists to avoid.

## Configuration

The names start with `PR_` because the `pr` skill reads the same ones.

| Variable | Default | What |
|---|---|---|
| `PR_PLAN_DIR` | `~/.agents/plans` | Where plans live |
| `PR_PLAN_STALE_DAYS` | `7` | Days after which an unsaved plan is STALE |
| `PR_WORKSPACE_ROOT` | the folder holding the current repo's main checkout | Where the repos a plan names are found |
| `PR_SESSION_ID` | `$AGENT_SESSION_ID`, else unset | The agent session id; `plan.sh` refuses to run without one |

Branches are read from Git. PRs come from the `pr` skill's `scripts/prs.sh`, a
sibling of this skill; without it `show` says so and prints the rest.
