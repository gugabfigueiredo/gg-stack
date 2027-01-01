#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/test.sh

Vets and tests every module, then runs the other checks here and smoke.
Stops at the first failure.
EOF
  exit 2
}

[[ -z "${1-}" ]] || usage

cd "$(dirname "$0")/.."

while read -r mod; do
  dir="$(dirname "$mod")"
  go vet -C "$dir" ./...
  go test -C "$dir" ./...
done < <(find . -name go.mod | sort)

scripts/check-imports.sh
scripts/test-check-imports.sh
scripts/check-guide.sh
scripts/test-check-guide.sh
scripts/test-find-pattern.sh
go run -C gocheck . -C "$PWD" .
echo "gocheck: ok"
scripts/check-names.sh
scripts/test-check-names.sh
scripts/smoke.sh
