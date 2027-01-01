---
name: pr
description: Preflight checks, then a draft GitHub PR whose description is compared with the diff. Runs scripts/pr-preflight.sh for the gates, tests and push, and scripts/pr-verify-body.sh to point out where the body and the branch differ. The body follows the repo's own template, or else CATS (the `cats` skill). Runs scripts/prs.sh to list the open PRs belonging to the worktrees checked out here, with their check, review and conflict state. The task's plan is the `plan` skill. Use when the user says "open a PR", "create a draft PR", asks to update an existing PR description, or asks what PRs are open / in flight / waiting on review.
---

# pr

Scripts do the mechanics and the checking; the agent does the judgment. The
body is verified against the diff before the PR opens, and again after every
later push. Scripts live in this skill's `scripts/` directory; every one takes
`--help`.

## Configuration

Read from the environment; a wrapping skill may set them.

| Variable | Default | What |
|---|---|---|
| `PR_TEST_CMD` | `go test ./...` in the root Go module and every one the branch touches; none: it says `NOT TESTED` | The test gate `pr-preflight.sh` runs before pushing |
| `PR_WORKSPACE_ROOT` | unset — `prs.sh` scans only the current repo | Directory whose immediate subdirectories are the repos to scan and resolve |
| `PR_CI_CONTEXT_PREFIX` | empty | Prefix stripped from check names in the `checks` column (e.g. `ci/provider: `) |
| `PR_CI_APPROVAL_CONTEXTS` | empty | Comma-separated check names that are manual approval gates; when they are all that is unconcluded, `checks` reads `hold:` instead of `wait:` |
| `PR_LEDGER` | `~/.agents/pr-sessions.tsv` | Session ledger `pr-preflight.sh` appends to and `prs.sh` reads |
| `PR_SESSION_ID` | `$AGENT_SESSION_ID`, else unset | The agent session id; no id means no ledger row |

## 0. What is already open

Before opening anything, and whenever the user asks what is in flight, read the
list rather than reconstructing it:

```bash
scripts/prs.sh [--session <id|current>] [--all] [--repo <dir>] \
    [--state open|merged|closed|all] [--author <login>] [--json]
```

One call, all repos in parallel. TSV: repo, pr, session, state, checks, review,
mergeable, age, branch, title, url, worktree. `--json` emits the same rows as
objects.

Three scopes, in order of how often you want them:

| | what it lists |
|---|---|
| `--session current` | the PRs **this** session opened |
| *(default)* | the PRs whose head branch has a live worktree here — the set the `branch` skill created |
| `--all` | every open PR you authored in the scanned repos |

`--session <id>` targets another session; the `session` column in any listing
is where you read the ids off, so no separate lookup is needed.

### The session ledger

`pr-preflight.sh` appends `time · session · owner/repo · branch` to
`$PR_LEDGER` on the first push of a branch, taking the session from
`$PR_SESSION_ID`. The join is the branch, not the PR number — the PR does not
exist yet when the push happens, and the branch is what it will carry as its
head ref.

**First write wins.** A later session pushing a review fix does not take the PR
from the session that opened it, so `--session` answers "who opened this",
which is the question. Nothing in the ledger is ever rewritten or deleted;
pruning a worktree leaves the row, which is what lets a merged PR still be
attributed.

A branch pushed before the ledger existed, or pushed outside this skill, has no
row and shows `-`. Those PRs are reachable only through the default or `--all`
scope — there is no backfill, since the session that opened them was never
recorded. A subagent that runs the preflight itself records under its own
session id, not the parent's.

Reading the `checks` column: `ok`, `none`, `fail:<name>`, `wait:<name>` — which
names what has not concluded — and `hold:<name>`, which means every unconcluded
check is a manual approval gate listed in `$PR_CI_APPROVAL_CONTEXTS`: nothing
is outstanding but the human approval. `wait:…,test` means a real job is still
running.

`CONFLICTING` in `mergeable` is the one that needs action — rebase the branch;
the `pr-review-validate` skill gathers the conflicting hunks.

The PR needs no recording in the plan — it joins on the branch and shows up
under its card at the next `show` of the `plan` skill. Save only if the plan now reaches a
repo it does not list (`--repos <repo>`), or if what you learned opening it
changes a child block's Case or Target.

## 1. Preflight, test, push

```bash
scripts/pr-preflight.sh [-C <repo-dir>] [--no-test] [--dry-run] [--base <branch>]
```

Gates in order — feature branch, clean tree, ahead of the base, `gh`
authenticated, the tests green (`$PR_TEST_CMD`, or the root Go module and
every one the branch touches) — then pushes with an explicit upstream. New files count: add them or
ignore them. `NOT TESTED` in the last line means it found no tests to run; say
so in the PR, or set `$PR_TEST_CMD`.

- **Any gate fails → it prints one reason and exits non-zero. Stop.** Fix the
  stated cause; do not re-run the underlying git commands to investigate.
- Test failures are filtered to the failing lines. Never open a PR with red
  tests.
- On success it prints `READY`, the commit list, the changed-file stat, and the
  recent commit style — that is your material for the title and body.
- It may list files no commit of yours touched, from `scripts/merge-scope-check.sh`.
  After merging the base in, that is the branch silently reverting the base's
  work: adjacent edits auto-merge onto your stale side and the base's own tests
  pass either way. Don't patch file by file; reset to the base, reapply your
  changes, and stage or revert by explicit path, never `git checkout -- .`.
- It may print `commit marker warnings` from `scripts/commit-check.sh`. Markers
  are optional; a present one must be right. A scope that names none of the
  tagged modules the commit touches, or a `!` without a
  `BREAKING CHANGE: <what consumers must change>` footer, misleads the
  semver-howto bump. Reword the commit before the PR; nothing is pushed for
  review yet.

Use `--no-test` only when the user has explicitly said tests are covered.

**Chained PRs.** `--base` defaults to the repo's default branch. If the
`branch` skill cut this branch with `--base <parent>`, pass the same `<parent>`
here and to `pr-verify-body.sh`, which opens the PR against it — otherwise
every gate and the body check measure against the default branch and count the
parent PR's commits and files as this branch's work. The preflight reminds you
when the base isn't the default.

## 2. Write the body from the diff, not from memory

The body describes **what is on the branch**, which is not the same as what
happened in this session. Work gets reverted, review edits change what a commit
does, and other people push to the branch. Write from the preflight output —
the commit list and the full changed-file stat — and treat the conversation as
a reminder of intent, never as the source of fact. If the stat shows a file you
cannot explain, read it before writing the bullet that covers it.

Every changed file must be accounted for. Either a bullet describes it, or the
body says why it rides along ("regenerated swagger", "go.mod bump from the
dependency above").

After any rebase, split or force-push that changes what the branch holds,
rewrite every section it invalidated, in the same breath: commit counts, claims
the change reversed, scope that moved to another PR. A PR that depends on
another one says so in one line near the top.

### The body fits the project

What a good description holds depends on the project: what it does, who uses it,
and where a change shows. Write it in that project's own words. A repo with its
own pull request template is followed. Otherwise the body follows CATS:

**Case → Approach → Target → Story**, opened by a four-line TL;DR. Same
structure as the card and the periodic review, so the history chains instead of
being reconstructed later.

**The structure is specified in one place — the `cats` skill. Read its spec
before writing a body:** the TL;DR template, what each section must hold, the
`Origin:` enum, the two date estimates, the rule against a toolchain Target,
and what a Target says when the answer is unreachability rather than a number.
The template in §3 below is that spec rendered as a form to fill, not a second
copy to write from.

What is this skill's, not the spec's:

- **Everything here is scoped to this diff, not to the card.** The Case is the
  card's symptom narrowed to the slice the card's Approach named for it, naming
  the card — and, when chained, what the previous PR's Story left. The Approach
  and the Target cover only what is on the branch, and the `Readable:` date is
  this PR's own. A PR that ships detection says detection.
- **The PR does not have to answer the whole card.** One of three failure
  modes, or the detection without the repair, is a complete PR with an honest
  Story — the remainder is named there, not apologised for and not a reason to
  keep the branch open longer. Judge the PR by whether its own CATS holds,
  never by whether it closes the card.
- **Every changed file is accounted for**, per §2 above — a bullet describes it
  or the body says why it rides along.
- **The Target says what will be read and where it applies**, in the terms of
  this project: the count of failed imports for every reader, the time a build
  takes on any laptop. "The tests pass" is a gate, not a Target. Show what it
  looks like before and after where there is something to show.

## 3. Create, and read the notes

One call: the body goes in on stdin, the script compares it with the diff,
prints a `NOTE` for each difference and opens the draft PR.

````bash
scripts/pr-verify-body.sh --create --title "<title>" [--base <parent>] <<'EOF'
**TL;DR** · <external | internal-product | internal-engineering | mandate> — <the claim, <=10 words, in customer terms>
- **Was → now:** <before> → <after>
- **Shipped:** <what this diff ships, one clause>
- **Readable:** ~<date>

## Case
<the symptom and what it costs while it stands — observed where, how often, to whom, with the origin cited>

Origin: <external | internal-product | internal-engineering | mandate> — <thread, card or notice>

## Approach
- <the mechanism, and what the diff does about it, and why there>
- <next changed file / group>

## Target
<the observation that settles it once this lands: instrument, threshold, scope — drawn from the Case, not from CI>

Lands: ~<date> · Readable: ~<date>     (only when the reading waits after deploy)

**Before** — <what the Case's symptom renders as today>

```
<the artefact as it actually appears: report lines, log line, message, response>
```

**After** — <what it renders as once this lands>

```
<the same artefact, after>
```

- [ ] <verification step 1>

## Story
<only if real — link any card raised from it; delete the section otherwise>

<the attribution line your agent environment asks for, if any>
EOF
````

It notes what a script can see: a path the body cites that exists nowhere in the
tree, a changed file the body never mentions, a leftover template placeholder, a
CATS section that is missing, and a title without the card key found in the
branch name (`abc-123-…` → `[ABC-123]`).

**Read every note and decide.** A file left out is described, or the body says
why it rides along; a path that isn't there is corrected. Then `--apply` the new
body. A note that doesn't fit this project is left as it is; mention it to the
user. Nothing stops the PR over its description.

Title follows the recent commit style shown by the preflight, prefixed with the
card key in brackets when the branch carries one (`[ABC-123] <title>`). Under
70 chars — detail belongs in the body.

The script prints the PR URL; return it to the user. Without `--create` the same
call only prints the notes.

## 4. Keep it matching after every further push

A body is only accurate for the commits it was written against. Any time you
push more work to an open PR — review fixes included — re-verify against the
live PR and update it if the description no longer covers the branch:

```bash
scripts/pr-verify-body.sh --pr <number>        # base read off the PR
scripts/pr-verify-body.sh --apply <number> <<'EOF'   # only if a note is right: the rewritten body
…
EOF
```

This is the step that actually keeps description and work in sync; opening the
PR correctly once is not enough.

## Copilot review

Only when the user asks. Copilot reviews draft PRs — do not undraft first.

```bash
scripts/copilot-review.sh <pr-number> [-R owner/repo] [--timeout <seconds>]
```

One call: resolves the node IDs, fires the `requestReviews` mutation, polls up
to 3 minutes, and prints the comments as `path:line` blocks. (The script exists
because the obvious approaches silently fail — `gh pr edit --add-reviewer
copilot` reports a false "ok" and does nothing, the REST `requested_reviewers`
endpoint 422s, and `userIds` rejects Bot node IDs. It uses `botIds`.)

**Then do the part the script deliberately does not** — validate the comments.
The `pr-review-validate` skill is that half: it gathers the comments, the
conflicting hunks and the tests for every package a comment cites in one call,
and carries the decision procedure for judging each claim. Never apply a
comment blindly; Copilot emits false positives — e.g. it misreads a
deterministic workflow clock within a single workflow task.

Report per comment: `valid` (with the fix) or `rejected` (with a one-line reason).

## After the PR merges

As soon as the merge is confirmed, drop the worktree so
`worktrees/` doesn't accumulate finished work — the `branch`
skill's `scripts/worktree-prune.sh [-C <repo-dir>]`. Don't wait for the card to
close: a card held open for post-merge validation needs no worktree, and any
follow-up work branches fresh from the default branch anyway.

It only removes worktrees whose branch has actually landed on the default
branch, so running it is safe even with other cards in flight. `cd` out of the
worktree first — you cannot remove the directory you are standing in.

## Don't

- Don't open a non-draft PR unless asked. Draft signals "not ready for review".
- Don't auto-request human reviewers. Copilot is the only exception, and only on request.
- Don't merge, in any form: no `gh pr merge` (`--auto` included), no merge
  through `gh api`. Merging is a human's, or the repo's own auto-merge: give the
  user the link and say what is still open. Don't
  `gh pr close` without explicit instruction.
- Don't push a branch other PRs are stacked on without `scripts/pr-push-guard.sh`
  first (preflight runs it). A push whose tip contains an open PR's head closes
  that PR as merged, for good; retarget the PR's base before pushing.
- Don't edit a merged PR's body or comment on it. `--apply` refuses one; what
  you learn after the merge goes on the card.
- Don't add co-author attribution to other engineers unless asked.
- Don't open or edit a PR's body without `pr-verify-body.sh`, and don't silence a
  note by deleting the bullet that triggered it — the file is still changed, so
  the description still has to cover it.
