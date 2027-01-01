#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
printf '#!/bin/sh\n[ "$1 $2" = "pr view" ] && { echo "${PR_STATE:-OPEN}"; exit 0; }\necho "$@" >>"%s/calls"\n' "$tmp" >"$tmp/bin/gh"
chmod +x "$tmp/bin/gh"; export PATH="$tmp/bin:$PATH"
gi() { git -C "$tmp/r" -c user.name=t -c user.email=t@example.com -c commit.gpgSign=false -c core.hooksPath=/dev/null "$@"; }
git init -q --bare "$tmp/o"; git init -q -b main "$tmp/r"
gi commit -q --allow-empty -m first; gi remote add origin "$tmp/o"; gi push -q origin main; gi remote set-head origin main
gi checkout -qb abc-12-deadline
mkdir "$tmp/r/lib"; echo b >"$tmp/r/lib/deadline.go"; echo s >"$tmp/r/go.sum"; gi add .; gi commit -qm b

good='**TL;DR** · internal-engineering — a run ends when its work does
- **Was → now:** it hangs → it ends
- **Shipped:** a deadline
- **Readable:** ~2027-01-10

## Case
A run hangs.

Origin: internal-engineering — a note

## Approach
- lib/deadline.go sets a deadline

## Target
Every reader sees the page within a second.'
pass=0; failn=0
body() {
    local says="$1" name="$2" text="$3" title="${4:-[ABC-12] end a run}" out rc
    out=$(bash "$here/pr-verify-body.sh" -C "$tmp/r" --title "$title" <<<"$text" 2>&1); rc=$?
    if [ "$rc" = 0 ] && grep -qF -- "$says" <<<"$out" && { [ "$says" != "BODY OK" ] || ! grep -q NOTE <<<"$out"; }; then pass=$((pass+1)); echo "PASS  $name"
    else failn=$((failn+1)); echo "FAIL  $name (exit $rc): $out"; fi
}
body "BODY OK" "a target in the project's own words gets no note" "$good"
body "never accounts for" "a file that isn't described" "$(sed 's/^- lib.*/- we changed something/; s/deadline/limit/' <<<"$good")"
body "paths that do not exist" "a path that isn't there" "${good/A run hangs./A run in web/none.go hangs.}"
body "template placeholders" "a placeholder" "${good/A run hangs./TBD}"
body "does not carry [ABC-12]" "a title without the card" "$good" "end a run"
body "NOTE: " "a section of CATS is missing" "$(sed 's/^## Target/## Later/' <<<"$good")"

says() { if [ "$1" = 0 ]; then pass=$((pass+1)); echo "PASS  $2"; else failn=$((failn+1)); echo "FAIL  $2"; fi; }
out=$(bash "$here/pr-verify-body.sh" -C "$tmp/r" --create --title "end a run" <<<"just words" 2>&1)
grep -q '^pr create .*--draft' "$tmp/calls" && grep -q NOTE <<<"$out"; says $? "notes don't stop a PR from being opened"
: >"$tmp/calls"; PR_STATE=MERGED bash "$here/pr-verify-body.sh" -C "$tmp/r" --apply 7 <<<"$good" >/dev/null 2>&1; rc=$?
[ "$rc" = 1 ] && [ ! -s "$tmp/calls" ]; says $? "a merged PR stays as it is"
: >"$tmp/calls"; bash "$here/pr-verify-body.sh" -C "$tmp/r" --create --title x </dev/null >/dev/null 2>&1; rc=$?
[ "$rc" = 1 ] && [ ! -s "$tmp/calls" ]; says $? "an empty body opens nothing"
: >"$tmp/calls"; bash "$here/pr-verify-body.sh" -C "$tmp/r" --base main --apply 7 <<<"just words" >/dev/null 2>&1
grep -q '^pr edit 7' "$tmp/calls"; says $? "notes don't stop an open PR's body from being replaced"
mkdir "$tmp/r/.github"; echo "## What" >"$tmp/r/.github/pull_request_template.md"; gi add .; gi commit -qm t
body "BODY OK" "a repo with its own template isn't held to CATS" "## What
lib/deadline.go ends a run; the pull_request_template is new."
out=$(bash "$here/pr-verify-body.sh" -C "$tmp/r/lib" <<<"lib/deadline.go and the pull_request_template" 2>&1)
grep -q "BODY OK" <<<"$out"; says $? "the same from a folder below the root"
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
