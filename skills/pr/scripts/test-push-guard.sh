#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
guard="$here/pr-push-guard.sh"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
gi() { git -C "$tmp/r" -c user.name=t -c user.email=t@t "$@"; }
git init -q -b main "$tmp/r"; gi commit -q --allow-empty -m base
gi checkout -q -b parent; gi commit -q --allow-empty -m parent
gi checkout -q -b child; gi commit -q --allow-empty -m child; child=$(gi rev-parse HEAD)
gi checkout -q parent
printf '[{"number":7,"headRefName":"child","headRefOid":"%s"}]' "$child" > "$tmp/prs.json"
pass=0; failn=0
expect() {
    local want="$1" name="$2"; shift 2
    PR_PUSH_GUARD_PRS_JSON="$tmp/prs.json" bash "$guard" -C "$tmp/r" "$@" >/dev/null 2>&1; local rc=$?
    if [ "$rc" = "$want" ]; then pass=$((pass+1)); echo "PASS  $name"; else failn=$((failn+1)); echo "FAIL  $name (exit $rc, want $want)"; fi
}
expect 0 "parent tip without the child's head is safe"
gi commit -q --allow-empty -m "parent fix"
expect 0 "a new parent commit is safe"
gi reset -q --hard "$child"
expect 1 "parent reset onto the child's tip closes the child"
gi commit -q --allow-empty -m "on top of child"
expect 1 "parent rebased past the child's tip closes the child"
printf '[]' > "$tmp/prs.json"
expect 0 "no open PRs on the branch is safe"
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
