#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
worktree-prune.sh — remove card worktrees whose branch has landed.

Walks `git worktree list` (so it finds worktrees wherever they were created,
including legacy in-repo and ad-hoc sibling locations) and removes the ones
that are done, leaving the ones that are not.

Usage:
  worktree-prune.sh [-C <repo-dir>] [--base <branch>] [--dry-run] [--force] [--all-sessions]

Only touches worktrees whose branch this session pushed: the `pr` skill's
ledger ($PR_LEDGER) maps owner/repo + branch to the session id
($PR_SESSION_ID, else $AGENT_SESSION_ID). Other sessions' worktrees are
kept, landed or not. With no session id it refuses; --all-sessions lifts the
filter.

Removes a worktree only when its branch is finished: landed on the base —
either as an ancestor (merge commit) or as a MERGED PR on that head ref
(squash merge, where the branch tip is not an ancestor of anything) — or
abandoned, when the head ref's latest PR is CLOSED unmerged and the local tip
is still the PR's head commit (so nothing committed after the close is lost).
Everything else is reported and left alone.

The base defaults to the repo's own default branch, read from origin/HEAD
(repos differ: some are on master, some on main). --base overrides it, for a
repo whose origin/HEAD is unset or stale.

A landed worktree with uncommitted changes is kept unless --force. The
committed work is in the base either way, so the diff is whatever was left
unfinished — the caller decides whether that is scratch or not.

Detached worktrees are skipped: they are read-only mirrors, not work.
EOF
}

REPO="."; BASE=""; DRY_RUN=0; FORCE=0; ALL_SESSIONS=0
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --base) BASE="$2"; shift 2 ;;
        --dry-run) DRY_RUN=1; shift ;;
        --force) FORCE=1; shift ;;
        --all-sessions) ALL_SESSIONS=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "worktree-prune: unknown arg $1" >&2; exit 2 ;;
    esac
done

git -C "$REPO" rev-parse --git-dir >/dev/null 2>&1 || {
    echo "worktree-prune: $REPO is not a git repository" >&2; exit 1; }

MAIN=$(git -C "$REPO" worktree list --porcelain | sed -n '1s/^worktree //p')

LEDGER="${PR_LEDGER:-$HOME/.agents/pr-sessions.tsv}"
SESSION_ID="${PR_SESSION_ID:-${AGENT_SESSION_ID:-}}"
OWNED=""
if [[ "$ALL_SESSIONS" != "1" ]]; then
    [[ -n "$SESSION_ID" ]] || {
        echo "worktree-prune: no session id (PR_SESSION_ID / AGENT_SESSION_ID); pass --all-sessions to prune every session's worktrees" >&2; exit 2; }
    SLUG=$(git -C "$MAIN" remote get-url origin 2>/dev/null | sed -E 's#(git@[^:]+:|https://[^/]+/)##; s#\.git$##') || SLUG=""
    OWNED=$(awk -F'\t' -v id="$SESSION_ID" -v s="$SLUG" '$2 == id && $3 == s { print $4 }' "$LEDGER" 2>/dev/null || true)
fi

if [[ -z "$BASE" ]]; then
    BASE=$(git -C "$MAIN" symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || BASE=""
    BASE="${BASE#origin/}"
    BASE="${BASE:-main}"
fi

git -C "$MAIN" fetch --quiet origin "$BASE" || {
    echo "worktree-prune: git fetch origin $BASE failed — pass --base <branch>" >&2; exit 1; }
"$(dirname "$0")/sync-base.sh" "$BASE" -C "$MAIN"

paths=(); branches=()
wt=""; br=""
while IFS= read -r line; do
    case "$line" in
        worktree\ *) wt="${line#worktree }"; br="" ;;
        branch\ refs/heads/*) br="${line#branch refs/heads/}" ;;
        "") if [[ -n "$wt" && -n "$br" && "$wt" != "$MAIN" ]]; then
                paths+=("$wt"); branches+=("$br")
            fi
            wt=""; br="" ;;
    esac
done < <(git -C "$MAIN" worktree list --porcelain; echo)

if [[ "${#paths[@]}" -eq 0 ]]; then
    echo "no card worktrees"
    exit 0
fi

# WHY: a squash merge leaves no ancestry, so a merged PR on the head ref is the only
# evidence it landed; one gh call covers the set. https://docs.github.com/en/pull-requests
# gh lists newest first, so the first row per head ref is that branch's latest PR.
PR_STATES=""
NEED_GH=0
for i in "${!branches[@]}"; do
    git -C "$MAIN" merge-base --is-ancestor "${branches[$i]}" "origin/$BASE" 2>/dev/null || NEED_GH=1
done
if [[ "$NEED_GH" == "1" ]] && gh auth status >/dev/null 2>&1; then
    PR_STATES=$( (cd "$MAIN" && gh pr list --state all --limit 300 \
        --json headRefName,state,headRefOid,number \
        --jq '.[] | [.headRefName, .state, .headRefOid, .number] | @tsv') 2>/dev/null \
        | awk -F'\t' '!seen[$1]++' || true)
fi

removed=0; kept=0
for i in "${!paths[@]}"; do
    wt="${paths[$i]}"; br="${branches[$i]}"

    if [[ "$ALL_SESSIONS" != "1" ]] && ! grep -qxF "$br" <<<"$OWNED"; then
        echo "keep    $br — not this session's (--all-sessions to include)"
        ((kept++)) || true
        continue
    fi

    pr=$(awk -F'\t' -v b="$br" '$1 == b' <<<"$PR_STATES")
    pr_state=$(cut -f2 <<<"$pr"); pr_oid=$(cut -f3 <<<"$pr"); pr_num=$(cut -f4 <<<"$pr")
    if git -C "$MAIN" merge-base --is-ancestor "$br" "origin/$BASE" 2>/dev/null; then
        why="merged into origin/$BASE"
    elif [[ "$pr_state" == "MERGED" ]]; then
        why="PR #$pr_num merged (squashed)"
    elif [[ "$pr_state" == "CLOSED" ]]; then
        if [[ "$(git -C "$MAIN" rev-parse "$br")" != "$pr_oid" ]]; then
            echo "keep    $br — PR #$pr_num closed, but the local tip differs from the PR head"
            ((kept++)) || true
            continue
        fi
        why="PR #$pr_num closed unmerged"
    else
        echo "keep    $br — not landed on origin/$BASE"
        ((kept++)) || true
        continue
    fi

    rm_flag=""
    if [[ -n "$(git -C "$wt" status --porcelain --untracked-files=no 2>/dev/null)" ]]; then
        if [[ "$FORCE" != "1" ]]; then
            echo "keep    $br — $why, but has uncommitted changes (--force to remove)"
            ((kept++)) || true
            continue
        fi
        rm_flag="--force"; why="$why, uncommitted changes discarded"
    fi

    if [[ "$DRY_RUN" == "1" ]]; then
        echo "would remove $br — $why"
        ((removed++)) || true
        continue
    fi

    git -C "$MAIN" worktree remove $rm_flag "$wt" || { echo "keep    $br — worktree remove failed"; ((kept++)) || true; continue; }
    # WHY: -D, not -d — `git branch -d` tests "merged into HEAD" (whatever the main checkout
    # sits on), not the base checked above; and it has no --quiet. https://git-scm.com/docs/git-branch
    if git -C "$MAIN" branch -D "$br" >/dev/null 2>&1; then
        note=""
    else
        note=" (branch kept — delete refused)"
    fi
    rmdir "$(dirname "$wt")" 2>/dev/null || true
    echo "removed $br — $why$note"
    ((removed++)) || true
done

[[ "$DRY_RUN" == "1" ]] || git -C "$MAIN" worktree prune
echo "${removed} removed, ${kept} kept"
