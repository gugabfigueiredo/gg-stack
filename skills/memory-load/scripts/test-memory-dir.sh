#!/usr/bin/env bash
# Checks memory-dir.sh: a linked worktree shares its main checkout's memory.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/memory-dir.sh"
tmp="$(cd "$(mktemp -d)" && pwd -P)"
trap 'rm -rf "$tmp"' EXIT
export MEMORY_PROJECTS_DIR="$tmp/projects"
unset MEMORY_DIR MEMORY_PROJECT
fail=0
check() {
	if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: got $2, want $3"; fail=1; fi
}

git init -q "$tmp/repo" && git -C "$tmp/repo" commit -q --allow-empty -m init
git -C "$tmp/repo" worktree add -q "$tmp/wt" -b feat
mkdir -p "$tmp/repo/sub"
want="$MEMORY_PROJECTS_DIR/$(printf '%s' "$tmp/repo" | sed 's/[^A-Za-z0-9]/-/g')/memory"
mkdir -p "$want"

check "the main checkout uses its own path" "$(cd "$tmp/repo" && bash "$script")" "$want"
check "a linked worktree uses the main checkout's" "$(cd "$tmp/wt" && bash "$script")" "$want"
sub="$MEMORY_PROJECTS_DIR/$(printf '%s' "$tmp/repo/sub" | sed 's/[^A-Za-z0-9]/-/g')/memory"
check "a subfolder of the main checkout keeps its own path" "$(cd "$tmp/repo/sub" && bash "$script" 2>/dev/null || true)" "$sub"
check "MEMORY_PROJECT wins" "$(cd "$tmp/wt" && MEMORY_PROJECT="$tmp/repo/sub" bash "$script" 2>/dev/null || true)" "$sub"
exit $fail
