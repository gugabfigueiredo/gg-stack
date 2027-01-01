#!/usr/bin/env bash
set -uo pipefail
# WHY: gh is a stand-in, so nothing here reaches GitHub; the remote is a folder.
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
printf '#!/bin/sh\n[ "$1 $2" = "auth status" ] && exit "${GH_AUTH:-0}"\n[ "$1 $2" = "pr list" ] && echo "[]"\nexit 0\n' >"$tmp/bin/gh"
chmod +x "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH" PR_LEDGER="$tmp/ledger" GOFLAGS= GOWORK=off
unset PR_TEST_CMD PR_SESSION_ID AGENT_SESSION_ID
gi() { git -C "$tmp/r" -c user.name=t -c user.email=t@example.com -c commit.gpgSign=false -c core.hooksPath=/dev/null "$@"; }
git init -q --bare "$tmp/o"; git init -q -b main "$tmp/r"
echo a >"$tmp/r/a.txt"; echo ignored.txt >"$tmp/r/.gitignore"
mkdir -p "$tmp/r/untouched"; printf 'module u\n\ngo 1.24\n' >"$tmp/r/untouched/go.mod"
printf 'package u\n\nimport "testing"\n\nfunc TestU(t *testing.T) { t.Fail() }\n' >"$tmp/r/untouched/u_test.go"
gi add .; gi commit -qm first; gi remote add origin "$tmp/o"; gi push -q origin main; gi remote set-head origin main

pass=0; failn=0
expect() {
    local want="$1" says="$2" name="$3" out rc; shift 3
    out=$(env "$@" bash "$here/pr-preflight.sh" -C "$tmp/r" --dry-run 2>&1); rc=$?
    if [ "$rc" = "$want" ] && grep -qF -- "$says" <<<"$out"; then pass=$((pass+1)); echo "PASS  $name"
    else failn=$((failn+1)); echo "FAIL  $name (exit $rc, want $want): $out"; fi
}

expect 1 "create a feature branch first" "on the default branch" X=1
gi checkout -qb feat
expect 1 "no commits ahead" "nothing to open" X=1
echo b >"$tmp/r/b.txt"; gi add .; gi commit -qm b
expect 0 "NOT TESTED" "no tests to run is said" X=1
expect 1 "gh is not authenticated" "gh without a login" GH_AUTH=1
echo x >>"$tmp/r/a.txt"; expect 1 "not everything is committed" "a change that isn't committed" X=1; gi checkout -q a.txt
echo x >"$tmp/r/new.txt"; expect 1 "new.txt" "a new file that was never added" X=1; rm "$tmp/r/new.txt"
echo x >"$tmp/r/ignored.txt"; expect 0 "READY" "an ignored file" X=1
expect 1 "tests failed (false)" "PR_TEST_CMD fails" PR_TEST_CMD=false
expect 0 "true passed" "PR_TEST_CMD passes" PR_TEST_CMD=true
mkdir -p "$tmp/r/sub/deep"; printf 'module s\n\ngo 1.24\n' >"$tmp/r/sub/go.mod"
t() { printf 'package s\n\nimport "testing"\n\nfunc TestS(t *testing.T) { %s }\n' "$1" >"$tmp/r/sub/deep/s_test.go"; gi add .; gi commit -qm "$1"; }
t 't.Log()'; expect 0 "in sub passed (1 packages)" "only the module that was touched is tested" X=1
t 't.Fail()'; expect 1 "TestS" "a failing test in a module below the root" X=1
t 't.Log()'
out=$(bash "$here/pr-preflight.sh" -C "$tmp/r/sub" --dry-run 2>&1); rc=$?
if [ "$rc" = 0 ] && grep -qF "in sub passed" <<<"$out"; then pass=$((pass+1)); echo "PASS  started from the module's folder"; else failn=$((failn+1)); echo "FAIL  started from the module's folder: $out"; fi
mkdir "$tmp/r/sub/deep/testdata"; echo old >"$tmp/r/sub/deep/testdata/g.txt"
t 'if b, _ := os.ReadFile("testdata/g.txt"); string(b) != "old\n" { t.Fail() }'; sed -i.bak 's/^import "testing"/import ("os"; "testing")/' "$tmp/r/sub/deep/s_test.go"; rm "$tmp/r/sub/deep/s_test.go.bak"
gi add .; gi commit -qm golden; gi push -q origin feat:base; echo new >"$tmp/r/sub/deep/testdata/g.txt"; gi add .; gi commit -qm "golden only"
out=$(bash "$here/pr-preflight.sh" -C "$tmp/r" --base base --dry-run 2>&1); rc=$?
if [ "$rc" = 1 ] && grep -q TestS <<<"$out"; then pass=$((pass+1)); echo "PASS  only a file under testdata changed"; else failn=$((failn+1)); echo "FAIL  only a file under testdata changed (exit $rc): $out"; fi
t 't.Log()'; printf 'go 1.24\n\nuse ./untouched\n' >"$tmp/r/go.work"; gi add .; gi commit -qm work
expect 0 "in sub passed" "a module that go.work leaves out" GOWORK=
printf 'go 1.24\n\nuse ./sub\nuse ./nothere\n' >"$tmp/r/go.work"; gi add .; gi commit -qm "broken work"
expect 1 "nothere" "a go.work that names a module that isn't there" GOWORK=
gi rm -q go.work; gi commit -qm "no work"
mkdir "$tmp/r/café"; printf 'module c\n\ngo 1.24\n' >"$tmp/r/café/go.mod"; gi rm -qr sub; gi add .; gi commit -qm cafe
expect 0 "NOT TESTED: no test files" "a module without tests is said" X=1
printf 'package c\n\nimport "testing"\n\nfunc TestC(t *testing.T) { t.Fail() }\n' >"$tmp/r/café/é_test.go"; gi add .; gi commit -qm c
expect 1 "TestC" "a failing test behind a letter git would quote" X=1
gi config status.showUntrackedFiles no; echo x >"$tmp/r/new.txt"
expect 1 "new.txt" "a new file that git is told not to show" X=1; rm "$tmp/r/new.txt"
gi rm -qr café; gi commit -qm "no cafe"; mkdir -p "$tmp/r/sub/deep"; printf 'module s\n\ngo 1.24\n' >"$tmp/r/sub/go.mod"
if [ -z "$(git -C "$tmp/o" branch --list feat)" ]; then pass=$((pass+1)); echo "PASS  a dry run pushes nothing"; else failn=$((failn+1)); echo "FAIL  a dry run pushed"; fi
t 't.Log()'; bash "$here/pr-preflight.sh" -C "$tmp/r" >/dev/null 2>&1
if [ "$(git -C "$tmp/o" rev-parse feat 2>/dev/null)" = "$(gi rev-parse feat)" ]; then pass=$((pass+1)); echo "PASS  a good branch is pushed"; else failn=$((failn+1)); echo "FAIL  a good branch wasn't pushed"; fi
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
