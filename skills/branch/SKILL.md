---
name: branch
description: Create a git branch in its own worktree, named by the work or by the card it belongs to. Runs scripts/branch.sh to branch from origin/<default branch>, or from the local one in a repo without a remote. Also prunes worktrees whose branch has landed. Use when starting work on a change, a card or a follow-up PR, when writing or rewriting a card body, or when clearing finished worktrees.
---

# branch

Pick a name, run one script.

## Configuration

| Variable | Default | Controls |
|---|---|---|
| `BRANCH_LINEAR_TEAM` | *(unset)* | Set it to a Linear team key (e.g. `ABC`) to give every new branch a card in that team. |

## 1. Get the branch name

- **By default, name it `<type>/<slug>`** after the work, with the repo's commit
  types: `feat/csv-export`, `fix/login-timeout`.
- **The user names a card** → fetch it with the Linear integration's get-issue
  tool and use its `gitBranchName`.
- **`BRANCH_LINEAR_TEAM` is set, or the user asks for a card** → create it with
  the Linear integration's save-issue tool in that team, then use the
  `gitBranchName` it returns. Write the body in CATS, below. When the user asks
  and the variable is unset, ask which team.
- **Follow-up on a card's branch** → reuse the card prefix and describe the new
  scope: `abc-123-follow-up-fix-timeouts`.

### Card body: CATS

Read the `cats` skill before writing a body; never write CATS from memory.
What is this skill's: you write the **card's** CATS, one Case at the card's
scope (the PR's belongs to `pr`). When a card continues or subdivides
something and you cannot tell which, **ask the user for the parent**. Keep it
short; cross-repo asides go in chat. Pipe the body through the `cats` skill's
`scripts/cats-check.sh` before saving the card, and fix every miss it prints.

### Put the work in the plan

New work in a planned task is a new `###` block under the plan's `## Approach`,
`### ABC-123 — <slice>` with a card and `### (no card) — <slice>` without, with
one Case and one Target line; move ` - YOU-ARE-HERE` onto it if the work goes
there next. With the `plan` skill's script: `scripts/plan.sh open --task <slug>`,
edit the file it prints, `scripts/plan.sh save --task <slug> --repos <repo> --file
<that file>`; the shape and rules are that skill's. Never write the branch or PR
into it.
On an existing plan, `show` it first, and if it is STALE, `refresh` before
cutting the branch.

## 2. Run the script

```bash
<this skill's dir>/scripts/branch.sh <branch-name> [-C <repo-dir>] [--base <branch>]
```

It fetches `origin/<base>` (the repo's default branch unless `--base` is given),
fast-forwards the local `<base>` to it (`scripts/sync-base.sh`; diverged or
blocked local branches are left alone with a one-line reason), and creates
the branch with `--no-track` in a **new worktree** at
`worktrees/<repo>-<branch-name>/`, next to the org folder that holds the repo.
On success it prints one line plus the `cd` to run; on refusal it prints one
reason and exits non-zero. In a repo without an `origin` remote it branches from
the local `<base>`. Do not re-run the individual git commands — if it
refuses, fix the stated cause.

**Then `cd` into the printed path.** All work for the branch happens there; the
main checkout is untouched and stays on whatever it was on.

Refusals you may see:
- *branch already exists* → check it out, or pick a different name.
- *`<path>` already exists* → a previous worktree for this branch was never
  pruned; remove it or pick another name.

Pass `--base <branch>` only to chain a PR onto one that hasn't landed; the
base must be pushed when there is a remote, and the PR opened against it.

## 3. Prune as soon as the PR merges

Run it once the merge is confirmed, even if the card stays open for post-merge
validation: the code has landed, and a follow-up branches fresh from the default
branch.

```bash
<this skill's dir>/scripts/worktree-prune.sh [-C <repo-dir>] [--base <branch>] [--dry-run] [--force] [--all-sessions]
```

Only this session's worktrees: a branch counts as this session's when the
`pr` skill's ledger records this session pushing it. Every other worktree is
kept, landed or not, because another session may still be using it. Pass
`--all-sessions` only when the user asks to clear every session's worktrees.

Walks every worktree of the repo — including ones created under older
conventions — and removes those whose branch has landed on the repo's default
branch (read from `origin/HEAD`; `--base` overrides), by ancestry or by a merged
PR on that head ref. It also removes those whose latest PR was closed unmerged,
but only while the local tip is still that PR's head commit. One line per
worktree, then a count.

- Anything else (PR still open, no PR, or commits after a close) is kept. A
  finished worktree with uncommitted changes is also kept, and says so;
  `--force` discards that diff and removes it.
- Run `--dry-run` first when pruning more than the one card you just finished.
- Detached worktrees are skipped — those are read-only mirrors, not work.

## Don't

- Don't `git push --force` without an explicit ask: push a new commit. If the
  history has to change, tell the user which commits would go.
- Don't `git rebase -i` — interactive flags aren't supported by agent shells.
- Don't amend commits for review fixes — always a new commit.
