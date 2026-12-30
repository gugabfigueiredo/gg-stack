#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
check="$here/commit-check.sh"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
gi() { git -C "$tmp/r" -c user.name=t -c user.email=t@t "$@"; }
git init -q -b main "$tmp/r"; gi commit -q --allow-empty -m base; gi branch base
gi tag alpha/v0.1.0; gi tag beta/v0.1.0
commit() { local f="$1"; shift; mkdir -p "$tmp/r/$(dirname "$f")"; echo "$RANDOM" >> "$tmp/r/$f"; gi add -A; gi commit -q "$@"; }
pass=0; failn=0
expect() {
    local name="$1" want="$2" out
    out=$(bash "$check" -C "$tmp/r" --base base)
    if grep -qE "$want" <<<"$out"; then pass=$((pass+1)); echo "PASS  $name"
    else failn=$((failn+1)); echo "FAIL  $name"; echo "$out" | sed 's/^/      /'; fi
    gi reset -q --hard base
}
commit alpha/a.go -m "plain subject, no marker"
commit alpha/client/a.go -m "[ABC-1] fix(alpha): floor the window"
commit go.mod -m "chore(deps): bump at the root"
commit alpha/a.go -m "feat(alpha)!: take instants" -m "BREAKING CHANGE: pass time.Time, not epoch ms"
expect "unmarked, matching and footed commits are quiet" '^$'
commit beta/a.go -m "fix(alpha): floor the window"
expect "scope naming an untouched module warns" '^WARN [0-9a-f]+ scope \(alpha\) names none of the modules touched: beta'
gi tag -d alpha/v0.1.0 beta/v0.1.0 >/dev/null
commit beta/a.go -m "fix(alpha): floor the window"
expect "untagged repo never judges scope" '^$'
gi tag alpha/v0.1.0 base; gi tag beta/v0.1.0 base
commit alpha/a.go -m "(ABC-7) feat(alpha)!: take instants"
expect "bang without a footer warns" '^WARN [0-9a-f]+ "!" without a BREAKING CHANGE footer'
commit alpha/a.go -m "feat!: drop v1"
expect "unscoped bang without a footer warns" 'without a BREAKING CHANGE footer'
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
