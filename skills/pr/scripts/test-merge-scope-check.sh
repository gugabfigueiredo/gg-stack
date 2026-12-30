#!/usr/bin/env bash
set -uo pipefail
H="$(cd "$(dirname "$0")" && pwd)/merge-scope-check.sh"; fail=0
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
g() { git -C "$T" -c user.name=t -c user.email=t@t "$@" >/dev/null 2>&1; }
put() { printf '%s\n' "${@:2}" > "$T/$1"; }
expect() { local got; got=$("$H" -C "$T" --base main); if [[ "$got" == *"$1"* && ( -n "$1" || -z "$got" ) ]]; then echo "ok   $2"; else echo "FAIL $2: got [$got]"; fail=1; fi; }

g init -b main; put a.txt 1 2 3 4 5 6; put b.txt x; g add -A; g commit -m base
g checkout -b feat; put c.txt mine; g add -A; g commit -m "feat: mine"
expect "" "no merge commits - quiet"

g checkout main; put b.txt y; g commit -am "main moves b"
g checkout feat; g merge --no-edit main
expect "" "clean merge of the base - quiet"

g checkout main; put a.txt 1 2 3 4 5 NEW; g commit -am "main edits a"
g checkout feat; g merge --no-edit main; put a.txt 1 2 3 4 5 6; g commit -am "Merge fixup" ; g reset --soft HEAD~1; g commit --amend --no-edit -a
expect "WARN a.txt" "merge that keeps the stale side of a - warns"
exit $fail
