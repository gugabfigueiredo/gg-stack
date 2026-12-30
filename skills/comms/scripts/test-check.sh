#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
check() { bash "$here/comms-check.sh" "$@"; }
pass=0; failn=0
expect() {
	local want="$1" name="$2"; shift 2
	local out rc; out=$(check "$@" 2>&1 <<<"$INPUT"); rc=$?
	if [ "$rc" = "$want" ]; then pass=$((pass+1)); echo "PASS  $name"
	else failn=$((failn+1)); echo "FAIL  $name (exit $rc, want $want)"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}
expect_warn() {
	local want="$1" name="$2"; shift 2
	local out rc; out=$(check "$@" 2>&1 <<<"$INPUT"); rc=$?
	if [ "$rc" = 0 ] && grep -qE "$want" <<<"$out"; then pass=$((pass+1)); echo "PASS  $name"
	else failn=$((failn+1)); echo "FAIL  $name (exit $rc)"; printf '%s\n' "$out" | sed 's/^/      /'; fi
}

INPUT='Shipped in [ABC-123 floor the event window](https://linear.app/x/issue/ABC-123) and [repo#42 window](https://github.com/x/repo/pull/42).'
expect 0 "linked keys pass"
INPUT='Fixed by ABC-123.'
expect 1 "bare card key fails"
INPUT='See repo#42 for the change.'
expect 1 "bare PR ref fails"
INPUT='Branch `abc-123-floor` and `ABC-123` in code are fine; so is UTF-8 and SHA-256.'
expect 0 "keys in code spans and non-card tokens pass"
INPUT=$'```\nABC-123\n```\nall good'
expect 0 "keys in fences pass"
INPUT='Could you take a look? No rush.'
expect 1 "no rush fails"
INPUT=$'Hi Ana,\nGood catch, fixed in the latest push.'
expect 1 "greeting on review reply fails" --review-reply
INPUT='Good catch, fixed in the latest push.'
expect 0 "direct review reply passes" --review-reply
INPUT=$'Hi Ana,\nquick question.'
expect 0 "greeting allowed outside review replies"
INPUT='The two rows are a@example.com and b@example.org.'
expect_warn '^WARN: 2 email address' "email addresses warn by count, never echoed"
INPUT=$(printf 'word %.0s' {1..130})
expect_warn '^WARN: 130 words \(cap 120\)' "over the word cap warns"
expect 0 "--long skips the word cap" --long
INPUT=$(printf 'word %.0s' {1..130})
out=$(check --long <<<"$INPUT"); grep -q words <<<"$out" && { failn=$((failn+1)); echo "FAIL  --long still warned"; } || { pass=$((pass+1)); echo "PASS  --long prints no word warning"; }
INPUT=$'```\n'"$(printf 'x %.0s' {1..200})"$'\n```\nshort note'
expect_warn '^MESSAGE OK$' "fenced text does not count toward the cap"
INPUT='We need your input on the window.'
expect_warn '^WARN: "need your/you to"' "need your input warns"
INPUT='The sync needs a fresh token.'
out=$(check <<<"$INPUT"); grep -q WARN <<<"$out" && { failn=$((failn+1)); echo "FAIL  plain need warned"; } || { pass=$((pass+1)); echo "PASS  ordinary need is quiet"; }

tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git init -q --bare "$tmp/origin.git"; git clone -q "$tmp/origin.git" "$tmp/wt" 2>/dev/null
git -C "$tmp/wt" -c user.name=t -c user.email=t@t commit -q --allow-empty -m init; git -C "$tmp/wt" push -q -u origin HEAD 2>/dev/null
INPUT='Fixed in the latest push.'
expect 0 "pushed worktree passes" --review-reply -C "$tmp/wt"
git -C "$tmp/wt" -c user.name=t -c user.email=t@t commit -q --allow-empty -m fix
expect 1 "unpushed commit fails" --review-reply -C "$tmp/wt"

echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
