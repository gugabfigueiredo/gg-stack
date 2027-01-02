#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF2'
usage: scripts/test-check-imports.sh

Adds one wrong import at a time to a copy of the modules and expects check-imports.sh to refuse
it for that reason. Prints each miss.
EOF2
  exit 2
}

[[ -z "${1-}" ]] || usage

cd "$(dirname "$0")/.."
copy="$(mktemp -d)"
trap 'rm -rf "$copy"' EXIT
cp -R . "$copy/go"
cd "$copy/go"
root="github.com/gugabfigueiredo/gg-stack/go"

misses=0
miss() {
  echo "test-check-imports: $1" >&2
  misses=$((misses + 1))
}

refuses() {
  local want="$1" dir="$2" import="$3" got new=""
  [[ -d "$dir" ]] || { new=1; mkdir -p "$dir"; }
  printf 'package %s\n%s\n' "$(basename "$dir")" "${import:+import _ \"$root/$import\"}" >"$dir/zz_added.go"
  if got="$(scripts/check-imports.sh 2>&1)"; then
    miss "$dir with \"$import\": accepted"
  elif ! grep -qF -- "$want" <<<"$got"; then
    miss "$dir with \"$import\": refused for another reason: $got"
  fi
  rm "$dir/zz_added.go"
  [[ -z "$new" ]] || rmdir "$dir"
}

scripts/check-imports.sh >/dev/null || miss "the modules as they are: refused"
refuses "pattern patterns/bulk imports patterns/pages" patterns/bulk patterns/pages
refuses "concept api/internal/bookmark imports api/pkg/bookmarkapi" api/internal/bookmark api/pkg/bookmarkapi
refuses "contract api/pkg/bookmarkapi imports api/internal/bookmark" api/pkg/bookmarkapi api/internal/bookmark
refuses "adapter api/internal/httpapi imports api/internal/sqlstore" api/internal/httpapi api/internal/sqlstore
refuses "frontend cli/internal/cli imports api/pkg/bookmarkapi" cli/internal/cli api/pkg/bookmarkapi
refuses "service worker/internal/titles imports worker/internal/delivery" worker/internal/titles worker/internal/delivery
refuses "patterns/fresh has no role" patterns/fresh ""

[[ "$misses" -eq 0 ]] || exit 1
echo "test-check-imports: ok"
