#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
branch.sh — create a feature branch in its own worktree, from origin/<base>.

Takes the branch name and does every deterministic step in one call: fetch,
worktree add, --no-track branch off origin/<base>. A repo without an origin
remote branches off its local <base>. Prints the path to cd into.

Usage:
  branch.sh <branch-name> [-C <repo-dir>] [--base <branch>]

--base defaults to the repo's default branch (origin/HEAD, else main). Pass it
to chain a PR onto one that hasn't landed yet; with an origin remote, the base
must be pushed already.

The worktree goes to worktrees/<repo>-<branch-name>, next to the org folder that
holds the repo, so an IDE open on the org does not index it.

Exits non-zero with a single-line reason on any refusal, so the caller gets a
verdict rather than a wall of git output.
EOF
}

BRANCH=""
REPO="."
BASE_BRANCH=""
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --base) BASE_BRANCH="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "branch: unknown flag $1" >&2; exit 2 ;;
        *)  BRANCH="$1"; shift ;;
    esac
done

if [[ -z "$BRANCH" ]]; then
    echo "branch: need a branch name (e.g. feat/short-slug)" >&2
    exit 2
fi

git -C "$REPO" rev-parse --git-dir >/dev/null 2>&1 || {
    echo "branch: $REPO is not a git repository" >&2; exit 1; }

# WHY: anchor on the main checkout (git lists it first), never on $REPO — run from inside
# a card worktree, a path derived from $REPO would nest worktrees in worktrees.
MAIN=$(git -C "$REPO" worktree list --porcelain | sed -n '1s/^worktree //p')
WT="$(dirname "$(dirname "$MAIN")")/worktrees/$(basename "$MAIN")-$BRANCH"

if [[ -z "$BASE_BRANCH" ]]; then
    BASE_BRANCH=$(git -C "$MAIN" symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || BASE_BRANCH=""
    BASE_BRANCH="${BASE_BRANCH#origin/}"
    BASE_BRANCH="${BASE_BRANCH:-main}"
fi

if git -C "$MAIN" show-ref --verify --quiet "refs/heads/$BRANCH"; then
    echo "branch: branch '$BRANCH' already exists — check it out or pick another name" >&2
    exit 1
fi

if [[ -e "$WT" ]]; then
    echo "branch: $WT already exists — remove it or pick another name" >&2
    exit 1
fi

if git -C "$MAIN" remote get-url origin >/dev/null 2>&1; then
    START="origin/$BASE_BRANCH"
    git -C "$MAIN" fetch --quiet origin "$BASE_BRANCH" || {
        echo "branch: git fetch origin $BASE_BRANCH failed — is it pushed?" >&2; exit 1; }
    "$(dirname "$0")/sync-base.sh" "$BASE_BRANCH" -C "$MAIN"
else
    START="$BASE_BRANCH"
    git -C "$MAIN" show-ref --verify --quiet "refs/heads/$BASE_BRANCH" || {
        echo "branch: no origin remote and no local branch '$BASE_BRANCH' — pass --base" >&2; exit 1; }
fi

# WHY: --no-track is load-bearing; off a remote-tracking ref, branch.autoSetupMerge sets
# upstream to the base and a later bare `git push` targets it. https://git-scm.com/docs/git-config
mkdir -p "$(dirname "$WT")"
git -C "$MAIN" worktree add --quiet --no-track -b "$BRANCH" "$WT" "$START" || {
    echo "branch: worktree add failed" >&2; exit 1; }

BASE_SHA=$(git -C "$MAIN" rev-parse --short "$START")
echo "on $BRANCH (from $START @ $BASE_SHA, upstream unset)"
echo "cd $WT"
