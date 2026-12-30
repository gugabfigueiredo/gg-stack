#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
sync-base.sh — fast-forward the local <base> branch to origin/<base>.

Run after a fetch of origin/<base>. Moves refs/heads/<base> forward only when it
is an ancestor of origin/<base>; never rewrites local commits. If <base> is
checked out in a worktree, the fast-forward runs there with `merge --ff-only`, so
git refuses rather than overwrite local changes.

Usage:
  sync-base.sh <base> [-C <repo-dir>]

Prints one line: the result, or why the local branch was left alone. Exits 0 in
every left-alone case; branching off origin/<base> does not depend on it.
EOF
}

BASE=""
REPO="."
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "sync-base: unknown flag $1" >&2; exit 2 ;;
        *)  BASE="$1"; shift ;;
    esac
done
[[ -n "$BASE" ]] || { echo "sync-base: need a base branch name" >&2; exit 2; }

g() { git -C "$REPO" "$@"; }

g show-ref --verify --quiet "refs/heads/$BASE" || exit 0
LOCAL=$(g rev-parse "refs/heads/$BASE")
REMOTE=$(g rev-parse "refs/remotes/origin/$BASE")
[[ "$LOCAL" != "$REMOTE" ]] || { echo "local $BASE up to date @ ${REMOTE:0:7}"; exit 0; }

if ! g merge-base --is-ancestor "$LOCAL" "$REMOTE"; then
    AHEAD=$(g rev-list --count "$REMOTE..$LOCAL")
    echo "local $BASE left alone: $AHEAD commit(s) not on origin/$BASE — inspect with git log origin/$BASE..$BASE"
    exit 0
fi

BEHIND=$(g rev-list --count "$LOCAL..$REMOTE")
WT=$(g worktree list --porcelain | awk -v ref="branch refs/heads/$BASE" '
    /^worktree / { wt = substr($0, 10) }
    $0 == ref    { print wt; exit }')

if [[ -z "$WT" ]]; then
    g update-ref "refs/heads/$BASE" "$REMOTE" "$LOCAL"
elif ! out=$(git -C "$WT" merge --ff-only --quiet "origin/$BASE" 2>&1); then
    echo "local $BASE left alone ($BEHIND behind): fast-forward in $WT refused — ${out%%$'\n'*}"
    exit 0
fi
echo "local $BASE fast-forwarded $BEHIND commit(s) to ${REMOTE:0:7}"
