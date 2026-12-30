#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
AGENT_STATE_DIR="$(mktemp -d)"
trap 'rm -rf "$AGENT_STATE_DIR"' EXIT
export AGENT_STATE_DIR AGENT_PROJECTS_DIR="$AGENT_STATE_DIR/none"
cache="$AGENT_STATE_DIR/notice-repetition/cache.json"
mkdir -p "$(dirname "$cache")"
printf '{"_meta": {"window": "72h", "min_count": 5}, "clusters": ["kept"]}\n' >"$cache"

got=$("$here/find-repetition.sh" --window=72h --min-count=5 | jq -c .)
if [[ "$got" != '["kept"]' ]]; then
	echo "FAIL  a fresh cache is used -> $got"
	exit 1
fi
echo "ok    a fresh cache is used"
