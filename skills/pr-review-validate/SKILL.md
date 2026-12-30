---
name: pr-review-validate
description: Validate the review feedback already landed on an open GitHub PR and report per-comment verdicts and an action plan, then wait for approval before applying anything. Runs scripts/pr-review-gather.sh for the PR state, the conflicting hunks, the comments and the tests for every package a comment cites; the judgment is yours. Use when a PR has review comments to work through, when the user says "go through the Copilot comments", or when an open PR shows conflicts.
---

# pr-review-validate

Requesting a review is a separate job (the `pr` skill). This one takes a review
that already landed and works out which of it is true. The script gathers;
**you decide, and you report before you apply.**

## 1. Gather

```bash
<this skill's dir>/scripts/pr-review-gather.sh <pr-number> \
    [-C <repo-or-worktree>] [-R <owner/repo>] [--no-test]
```

One call prints: PR state (mergeability polled until GitHub stops saying
`UNKNOWN`), the conflicting hunks against the base with **both sides** — read
out of the merge-tree, so the working tree is never touched and a dirty
worktree is fine — every inline comment as a `path:line` block grouped by the
reviewer's severity, the test verdict for every package a comment cites, and a
one-row-per-comment report.

If it warns that local HEAD ≠ PR head, stop and check out the PR branch. The
whole report describes the local checkout, so against the wrong commit every
verdict in it is about other code.

**Run the tests.** Only use `--no-test` when the user says so. The test column
is the cheapest evidence in the report and it is the step that earns the call:
a Copilot finding about a frozen test fixture went from "plausible" to
"reproduced red" in one run, because the fixture had quietly expired overnight.

A PASS is not a rejection — most real findings have no test covering them yet.
A RED is not yet an accepted finding either; confirm the red belongs to the
claim and not to something else on the branch.

## 2. Judge each claim — two checks that pull opposite ways

Run **both** on every comment. They disagree often, and that disagreement is
the point.

- **Against the nearest reference implementation** — the module or adapter the
  codebase treats as its house pattern for this kind of code. "The reference
  does exactly this" is a real downgrade: it means the pattern is house style,
  not a defect.
- **Against `origin/main`'s prior behaviour** — `git log -p origin/main -- <file>`,
  and grep for who consumed the thing the diff changed. This check *upgrades*
  findings the reference check clears. One comment survived only because main's
  ingester was the consumer of an enrichment the branch stopped producing — the
  reference had nothing to say about it, and the reviewer hadn't given that
  reason either.

**A finding can be right for a reason the reviewer didn't give.** Judge the
behaviour it describes, not the argument it makes for it.

**Follow the claim into the dependency when local code doesn't settle it.**
`cd` to the dependency's own checkout or to the module in `go env GOMODCACHE`
and read it. A claim about 401 retry behaviour turned on the API client
library's own RoundTripper, invisible from the consuming repo; reading
`x/oauth2` alone produced a confident wrong answer.

**Validate the premise separately from the prescribed fix.** Reviewers write
from a model of the code that is usually partial, so the suggested change
frequently doesn't transfer even when the problem is real. Split every comment
into *is the behaviour wrong* and *is this the right repair*, and answer them
in that order.

## 3. Report, plan, stop

One block per comment, before touching a file:

| verdict | what it carries |
|---|---|
| **valid** | the defect in one line, and the fix you intend |
| **partially valid** | what transfers, and what in the reviewer's version doesn't |
| **rejected** | one line of why — the reference, main's history, or the dependency you read |

Then an action plan: per valid or partially-valid comment, the files it
touches, the change, and what follows it (tests, a PR body re-verify, the thread
reply and resolve). Draft each reply anytime, but post it only after its fix
is pushed: `comms-check.sh --review-reply -C <worktree>` (the `comms` skill)
fails while the worktree has uncommitted or unpushed changes, and on a greeting.
Each reply goes on its own thread, which is then resolved; never answer review
comments in the PR body. Pushing fixes means the PR body may no longer match the
branch — re-verify it (the `pr` skill covers verifying a body against the diff).

Then stop. The run ends in that one message, with no edits. Apply nothing until
the user approves the plan in their next message, even when the fixes look
trivial or the request said "fix the comments".

## Don't

- Don't edit anything in the gather step, and don't apply a fix before the plan is approved.
- Don't resolve a conflict from the hunks alone — the report shows you both
  sides so the resolution can be *judged*; make it in the worktree.
- Don't treat a reviewer's severity as your own. It orders the report, nothing more.
- Don't accept a claim because it is specific. Copilot is fluent about code it
  has misread — it has argued `workflow.Now` is non-deterministic inside a
  single workflow task.
- Don't request a new review from here. That's the `pr` skill.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `PR_REVIEW_TEST_CMD` | the `go-test` skill's `scripts/go-test.sh` when the repo has a `go.mod`, else none | Command run as `<cmd> -C <repo> <pkg>` for each package a comment cites; exit 0 = PASS, non-zero = RED. Set it to an empty string to skip tests. |

Requires `gh` (authenticated), `git` ≥ 2.38 (`merge-tree --write-tree`) and `jq`.
