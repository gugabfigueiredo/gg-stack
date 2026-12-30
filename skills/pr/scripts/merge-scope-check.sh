#!/usr/bin/env bash
set -uo pipefail

usage() {
    cat <<'USAGE'
merge-scope-check.sh: warn on files the branch changes that none of its own commits touched.

A merge of the base into a long-lived branch can auto-merge adjacent edits onto the
branch's stale side, so the branch silently reverts work that landed on the base.
Such a file shows in the branch's diff but in no non-merge commit of the branch.
Prints "WARN <file> ..." per file; the exit is always 0. Quiet when the branch has
no merge commits. File-level only: a revert inside a file you also edited is not seen.

Usage:
  merge-scope-check.sh [-C <repo-dir>] [--base <ref>]     default base: origin/HEAD, else origin/main

On a hit, don't patch file by file: reset to the base and reapply your own changes.
USAGE
}

REPO="."; BASE=""
while [ -n "${1+set}" ]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --base) BASE="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "merge-scope-check: unknown arg $1" >&2; exit 2 ;;
    esac
done
g() { git -C "$REPO" "$@"; }
BASE="${BASE:-$(g symbolic-ref -q --short refs/remotes/origin/HEAD || echo origin/main)}"
g rev-parse -q --verify "$BASE^{commit}" >/dev/null || exit 0
[[ -n "$(g rev-list --merges -n 1 "$BASE..HEAD")" ]] || exit 0

comm -23 <(g diff --name-only "$BASE...HEAD" | sort -u) \
         <(g log --no-merges --name-only --format= "$BASE..HEAD" | sort -u) \
    | sed "s#^#WARN #; s#\$# changes on this branch but no commit of yours touched it; a merge may have reverted $BASE's work#"
exit 0
