#!/bin/bash
# Daily usage-bench pipeline, run by the LaunchAgent at 04:00.
# Code lives next to this script; data, the venv and logs live in
# $USAGE_BENCH_HOME (default $AGENT_STATE_DIR/usage-bench).
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DATA="${USAGE_BENCH_HOME:-${AGENT_STATE_DIR:-$HOME/.agents/state}/usage-bench}"
export USAGE_BENCH_HOME="$DATA"
mkdir -p "$DATA/reports"
cd "$DATA"

# Machine-local settings, e.g. USAGE_BENCH_PROJECT_DIR.
# shellcheck disable=SC1091
[[ -f "$DATA/env" ]] && source "$DATA/env"

exec >> "$DATA/reports/cron.log" 2>&1

ts() { date "+%Y-%m-%dT%H:%M:%S%z"; }
echo
echo "=== $(ts) daily run starting (pid $$) ==="

if [[ ! -x .venv/bin/python ]] || ! cmp -s "$SKILL_DIR/requirements.txt" .venv/requirements.txt; then
    echo "setting up venv from requirements.txt"
    python3 -m venv .venv
    .venv/bin/pip install -q -r "$SKILL_DIR/requirements.txt"
    cp "$SKILL_DIR/requirements.txt" .venv/requirements.txt
fi
[[ -f prices.yaml ]] || cp "$SKILL_DIR/prices.seed.yaml" prices.yaml

bench() { .venv/bin/python "$SKILL_DIR/bench.py" "$@"; }

bench prices || echo "WARN: price refresh failed; using existing prices.yaml"
bench ingest
bench refresh
bench prune
bench snapshot || echo "WARN: bench snapshot skipped (see above)"
bench report
bench verify || echo "WARN: bench verify reported failures (see above)"

echo "=== $(ts) daily run complete ==="
