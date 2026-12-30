#!/usr/bin/env bash
# steps.sh <cutoff-epoch> — Goose adapter: tool calls in order for find-sequences.py.
exec python3 "$(dirname "$0")/calls.py" --json "$1"
