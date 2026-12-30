#!/usr/bin/env bash
# Claude Code SessionStart hook: prints the scan summary when one is due.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
output=$("$here/../../scripts/notice-repetition.sh" --due 2>/dev/null || true)
[ -n "$output" ] || exit 0

cat <<OUT
$output

_(via notice-repetition. Run \`/notice-repetition --full\` to see proposals.)_
OUT
