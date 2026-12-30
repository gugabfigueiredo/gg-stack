#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'USAGE'
pr-push-guard.sh — refuse a push that GitHub would read as merging an open PR.

GitHub closes a PR as MERGED, and deletes its branch, once the PR's head is
reachable from its base. Pushing a branch that other open PRs target (a stack)
does exactly that when the new tip contains their heads — e.g. after rebasing
onto a child PR's tip. A merged PR cannot be reopened.

Usage:
  pr-push-guard.sh [-C <repo-dir>] [--branch <name>] [--rev <commit>]

Checks every open PR whose base is --branch (default: the current branch)
against --rev (default: HEAD). Exit 0 = safe to push; 1 = a PR would close,
retarget its base first (gh pr edit <n> --base <other>); 2 = couldn't check.
USAGE
}

REPO="."; BRANCH=""; REV="HEAD"; PRS_JSON="${PR_PUSH_GUARD_PRS_JSON:-}"
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --branch) BRANCH="$2"; shift 2 ;;
        --rev) REV="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "pr-push-guard: unknown arg $1" >&2; exit 2 ;;
    esac
done

g() { git -C "$REPO" "$@"; }
BRANCH="${BRANCH:-$(g rev-parse --abbrev-ref HEAD)}"
TIP=$(g rev-parse --verify "$REV^{commit}") || { echo "pr-push-guard: unknown rev $REV" >&2; exit 2; }

if [[ -n "$PRS_JSON" ]]; then
    prs=$(cat "$PRS_JSON")
else
    nwo=$(g remote get-url origin | sed -E 's#(git@[^:]+:|https://[^/]+/)##; s#\.git$##')
    prs=$(gh pr list -R "$nwo" --base "$BRANCH" --state open --json number,headRefName,headRefOid) \
        || { echo "pr-push-guard: gh pr list failed — not pushing blind" >&2; exit 2; }
fi

fail=0
while IFS=$'\t' read -r num head oid; do
    [[ -n "$num" ]] || continue
    g cat-file -e "$oid^{commit}" 2>/dev/null || g fetch --quiet origin "$head" 2>/dev/null || true
    g cat-file -e "$oid^{commit}" 2>/dev/null || { echo "pr-push-guard: can't read #$num's head $oid" >&2; exit 2; }
    if g merge-base --is-ancestor "$oid" "$TIP"; then
        echo "pr-push-guard: pushing $BRANCH would close #$num ($head) as MERGED — its head is in the new tip. Retarget it first: gh pr edit $num --base <other>" >&2
        fail=1
    fi
done < <(jq -r '.[] | [.number, .headRefName, .headRefOid] | @tsv' <<<"$prs")
exit "$fail"
