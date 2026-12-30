#!/usr/bin/env bash
# extract.sh <cutoff-epoch> — Goose adapter: tool calls for find-repetition.sh.
exec python3 "$(dirname "$0")/calls.py" --tsv "$1"
