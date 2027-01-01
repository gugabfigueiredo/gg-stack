#!/usr/bin/env bash
# WHY: plan mode is an optional extra trigger for recording a plan (plan-trigger.py is the agent-neutral one); this holds it to the CATS rules plan.sh save enforces.
set -euo pipefail

usage() {
	cat >&2 <<'EOF'
usage: plan-gate.sh [--approved] < hook-payload.json

Claude Code ExitPlanMode adapter for the plan skill's plan.sh.
  (default)   PreToolUse: deny the plan (exit 2) unless it passes `plan.sh check`.
  --approved  PostToolUse: tell the agent to record the approved plan with `plan.sh save`.
Fails open when plan.sh, jq or the plan text is missing.
EOF
	exit 2
}

mode=gate
case "${1:-}" in
	"") ;;
	--approved) mode=approved ;;
	*) usage ;;
esac

plansh="${PLAN_GATE_PLANSH:-$HOME/.agents/skills/plan/scripts/plan.sh}"
[ -x "$plansh" ] && command -v jq >/dev/null || exit 0

payload=$(cat)
body=$(jq -r '.tool_input.plan // empty' <<<"$payload" 2>/dev/null || true)
file=$(ls -t "$HOME/.claude/plans/"*.md 2>/dev/null | head -n1 || true)
if [ -z "$body" ] && [ -n "$file" ]; then
	body=$(cat "$file")
fi
[ -n "$body" ] || exit 0

if [ "$mode" = gate ]; then
	if ! errs=$(printf '%s\n' "$body" | "$plansh" check 2>&1); then
		printf 'plan-gate: a plan is CATS before it is approved.\n%s\nRewrite it from `%s template` and present it again.\n' "$errs" "$plansh" >&2
		exit 2
	fi
	exit 0
fi

msg="Plan approved. Plan mode's file is scratch and will be overwritten; record the plan now: $plansh save --task <slug>${file:+ --file $file} (for an existing task, $plansh open --task <slug>, fold this into the file it prints, and save that file)."
jq -n --arg m "$msg" '{hookSpecificOutput:{hookEventName:"PostToolUse",additionalContext:$m}}'
