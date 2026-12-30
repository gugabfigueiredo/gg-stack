#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
sc="$here/style-check.sh"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
m="$tmp/m"; mkdir -p "$m/pkg/api" "$m/internal/store"
gi() { git -C "$m" -c user.name=t -c user.email=t@t "$@"; }
printf 'module example.com/m\n\ngo 1.22\n' > "$m/go.mod"
printf 'package store\n\nconst Name = "s"\n' > "$m/internal/store/store.go"
printf 'package api\n\nconst V = 1\n' > "$m/pkg/api/api.go"
git init -q -b main "$m"; gi add .; gi commit -qm base
gi update-ref refs/remotes/origin/main HEAD; gi symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main

pass=0; failn=0
expect() {
    local name="$1" want="$2" out
    out=$(bash "$sc" -C "$m" 2>&1)
    if grep -qE -- "$want" <<<"$out"; then pass=$((pass+1)); echo "PASS  $name"
    else failn=$((failn+1)); echo "FAIL  $name (no line matching: $want)"; sed 's/^/      /' <<<"$out"; fi
}
expect_quiet() {
    local out; out=$(bash "$sc" -C "$m" 2>&1)
    if [ -z "$out" ] || ! grep -q '^WARN [^s]' <<<"$out"; then pass=$((pass+1)); echo "PASS  $1"
    else failn=$((failn+1)); echo "FAIL  $1"; sed 's/^/      /' <<<"$out"; fi
}

expect_quiet "no added lines, no warnings"

printf 'package api\n\nimport "example.com/m/internal/store"\n\nconst V = 1\n\nvar N = store.Name\n' > "$m/pkg/api/api.go"
expect "pkg importing internal warns" '^WARN pkg/api/api.go:3 pkg/ imports internal/'
gi checkout -q -- pkg/api/api.go

cat > "$m/pkg/api/api_test.go" <<'T'
package api

import (
	"testing"
)

func TestV(t *testing.T) {
	cases := []struct{ name, arg string }{
		// returns one
		{
			name: "returns one",
			arg:  "a",
		},
	}
	_ = cases
}
T
expect "comment above a case warns (untracked file)" '^WARN pkg/api/api_test.go:9 comment above a case'
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
