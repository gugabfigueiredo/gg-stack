#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/check-never.sh [dir]

Fails when Go code under dir (default: every module here), tests aside, calls
panic, declares init(), or keeps a logger or a clock in a package-level var.
EOF
  exit 2
}

[[ -z "${2-}" && "${1-}" != -* ]] || usage

cd "${1:-$(dirname "$0")/..}"

never='^[^/"`]*\bpanic\(|^func init\(\)|^(var )?\w+ *(\*slog\.Logger|= *(slog|log)\.\w+|= *time\.Now\b)|^var \w+ +(\*slog\.Logger|= *(slog|log)\.\w+|= *time\.Now\b)'
if grep -rnP "$never" --include='*.go' --exclude='*_test.go' --exclude-dir=vendor . >&2; then
  echo "check-never: see Never in STYLE.md" >&2
  exit 1
fi
echo "check-never: ok"
