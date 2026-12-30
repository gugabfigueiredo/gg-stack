#!/usr/bin/env bash
set -euo pipefail
SCRIPT="$(cd "$(dirname "$0")" && pwd)/sync-base.sh"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/sync-base-test.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
fail=0
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com

check() {
	if printf '%s\n' "$3" | grep -Eq "$2"; then
		printf 'ok    %s -> %s\n' "$1" "${3:-<nothing>}"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$1" "${3:-<nothing>}" "$2"
		fail=1
	fi
}

clone_with_main_two_behind_origin() {
	rm -rf "${tmp:?}"/*
	git init -q -b main "$tmp/origin"
	git -C "$tmp/origin" commit -q --allow-empty -m one
	git clone -q "$tmp/origin" "$tmp/clone"
	git -C "$tmp/origin" commit -q --allow-empty -m two
	echo a >"$tmp/origin/f" && git -C "$tmp/origin" add f && git -C "$tmp/origin" commit -q -m three
	git -C "$tmp/clone" fetch -q origin main
}
run() { "$SCRIPT" main -C "$tmp/clone" 2>&1; }
local_main() { git -C "$tmp/clone" rev-parse main; }
origin_main() { git -C "$tmp/clone" rev-parse origin/main; }

clone_with_main_two_behind_origin
git -C "$tmp/clone" switch -q -c feature
check "behind and not checked out fast-forwards the ref" \
	'^local main fast-forwarded 2 commit\(s\) to [0-9a-f]{7}$' "$(run)"
check "  ref now equals origin/main" "^$(origin_main)$" "$(local_main)"
check "a second run reports up to date" '^local main up to date @' "$(run)"

clone_with_main_two_behind_origin
check "behind and checked out clean fast-forwards the worktree" \
	'^local main fast-forwarded 2 commit\(s\)' "$(run)"
check "  working tree has the new file" '^a$' "$(cat "$tmp/clone/f")"

clone_with_main_two_behind_origin
echo mine >"$tmp/clone/f"
check "checked out with a conflicting untracked file is refused, not clobbered" \
	'^local main left alone \(2 behind\): fast-forward in .* refused' "$(run)"
check "  the local file survives" '^mine$' "$(cat "$tmp/clone/f")"
check "  exit status stays 0" '^0$' "$(run >/dev/null; echo $?)"

clone_with_main_two_behind_origin
git -C "$tmp/clone" switch -q -c feature
git -C "$tmp/clone" commit -q --allow-empty -m local-only
git -C "$tmp/clone" branch -q -f main HEAD
check "diverged local main is left alone" \
	'^local main left alone: 1 commit\(s\) not on origin/main' "$(run)"
check "  ref unchanged" "^$(git -C "$tmp/clone" rev-parse feature)$" "$(local_main)"

clone_with_main_two_behind_origin
git -C "$tmp/clone" switch -q -c feature
git -C "$tmp/clone" branch -q -D main
check "no local main prints nothing" '^$' "$(run)"

exit "$fail"
