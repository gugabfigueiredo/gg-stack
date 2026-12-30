#!/usr/bin/env bash
# PostToolUse on the Slack draft tool: a "created" reply without a draft_id saved nothing.
set -uo pipefail
case "${1:-}" in -h|--help) echo "draft-check.sh: reads a PostToolUse event on stdin; tells the agent when a Slack draft reply has no draft_id"; exit 0 ;; esac
jq -e '.tool_response | tostring | test("draft_id|\\bDr[0-9A-Z]{8,}\\b")' >/dev/null 2>&1 && exit 0
jq -n '{hookSpecificOutput: {hookEventName: "PostToolUse", additionalContext:
  "The Slack draft reply carries no draft_id, so nothing was saved (an existing draft in that conversation usually blocks it). Do not say the draft landed: ask the user to clear their draft and retry, or give them the text to paste."}}'
