#!/usr/bin/env bash
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
T=$(mktemp -d "${TMPDIR:-/tmp}/branch-test.XXXXXX")
T=$(cd "$T" && pwd -P)
trap 'rm -rf "$T"' EXIT
fail=0
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

check() {
	if printf '%s\n' "$3" | grep -Eq "$2"; then
		printf 'ok    %s\n' "$1"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$1" "${3:-<nothing>}" "$2"
		fail=1
	fi
}

mkdir -p "$T/bin" "$T/code/acme"
for name in branch sync-base worktree-prune; do
	src="$here/$name.sh"
	install -m 755 "$src" "$T/bin/$name.sh"
done
git init -q -b main "$T/origin"
git -C "$T/origin" commit -q --allow-empty -m one
for repo in app api; do git clone -q "$T/origin" "$T/code/acme/$repo"; done
wts="$T/code/worktrees"
run() { "$T/bin/branch.sh" "$@" 2>&1 || true; }

check "the worktree is named after the repo and branch, next to the org" "^cd $wts/app-abc-1-x$" "$(run abc-1-x -C "$T/code/acme/app")"
check "it is on the new branch" '^abc-1-x$' "$(git -C "$wts/app-abc-1-x" branch --show-current)"
check "nothing is created in the org folder" '^api app $' "$(ls "$T/code/acme" | tr '\n' ' ')"
check "from inside a worktree the new one is not nested" "^cd $wts/app-abc-2-y$" "$(run abc-2-y -C "$wts/app-abc-1-x")"
check "a branch name with a slash works" "^cd $wts/app-me/abc-3-z$" "$(run me/abc-3-z -C "$T/code/acme/app")"
check "a second repo on the same branch gets its own folder" "^cd $wts/api-abc-1-x$" "$(run abc-1-x -C "$T/code/acme/api")"
check "  and belongs to that repo" "^$T/code/acme/api/.git$" "$(git -C "$wts/api-abc-1-x" rev-parse --path-format=absolute --git-common-dir)"
check "the same branch twice in one repo is refused" "already exists" "$(run abc-1-x -C "$T/code/acme/app")"
mkdir -p "$wts/app-abc-4"
check "a folder already there is refused" "app-abc-4 already exists" "$(run abc-4 -C "$T/code/acme/app")"

git init -q -b main "$T/code/acme/solo"
git -C "$T/code/acme/solo" commit -q --allow-empty -m one
check "a repo without a remote branches from its local base" '^on feat/x \(from main @ ' "$(run feat/x -C "$T/code/acme/solo")"
check "  in its own worktree" '^feat/x$' "$(git -C "$wts/solo-feat/x" branch --show-current 2>&1)"
check "  and a base it does not have is refused" "no local branch 'nope'" "$(run feat/y -C "$T/code/acme/solo" --base nope)"

git -C "$T/code/acme/app" worktree add -q -b old "$T/code/acme/app-worktrees/old" origin/main
out=$("$T/bin/worktree-prune.sh" -C "$T/code/acme/app" --all-sessions 2>&1)
check "prune removes this repo's worktrees in the new and the old place" '^4 removed, 0 kept$' "$out"
check "  and leaves the other repo's alone" '^api-abc-1-x$' "$(ls "$wts")"

exit "$fail"
