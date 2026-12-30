#!/usr/bin/env bash
# extract.sh <cutoff-epoch> — Claude Code adapter for find-repetition.sh.
#
# Emits one TSV row per tool call made at or after the cutoff:
#   tool \t session \t epoch \t input-for-normalization \t sample
# Claude's tool names already are the canonical ones (Bash, WebFetch,
# WebSearch, mcp__*), so they pass through unchanged.
set -euo pipefail

cutoff="$1"
projects="${AGENT_PROJECTS_DIR:-$HOME/.claude/projects}"
[ -d "$projects" ] || exit 0

now=$(date -u +%s)
mins=$(( (now - cutoff + 59) / 60 ))

find "$projects" -mindepth 2 -maxdepth 2 -name '*.jsonl' -mmin "-${mins}" -print0 2>/dev/null \
| xargs -0 -I{} jq -rc --argjson cutoff "$cutoff" --arg file '{}' '
    ["Write","Read","Edit","Grep","Glob","NotebookEdit","ExitPlanMode",
     "TaskCreate","TaskUpdate","TaskList","TaskGet","TaskOutput","TaskStop",
     "ToolSearch","Agent","SlashCommand","Skill","AskUserQuestion",
     "ScheduleWakeup","Workflow","Monitor","PushNotification",
     "ListMcpResourcesTool","ReadMcpResourceTool","EnterPlanMode",
     "EnterWorktree","ExitWorktree","ShareOnboardingGuide","DesignSync",
     "RemoteTrigger","CronCreate","CronDelete","CronList"] as $skip
    | select(.type=="assistant")
    | select(.message.content != null)
    | (.timestamp | sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601?) as $t
    | select(($t // 0) >= $cutoff)
    | ("claude:" + ($file | sub("^.*/projects/"; "") | sub("/[^/]+\\.jsonl$"; ""))) as $session
    | .message.content[]?
    | select(.type=="tool_use")
    | select((.name // "") as $n | ($skip | index($n)) | not)
    | . as $tu
    | (if   $tu.name == "Bash"      then ($tu.input.command // "")
       elif $tu.name == "WebFetch"  then ($tu.input.url // "")
       elif $tu.name == "WebSearch" then ($tu.input.query // "")
       elif ($tu.name | startswith("mcp__")) then ($tu.input | keys | sort | join(" "))
       else "" end) as $inp
    | (if   $tu.name == "Bash"      then ($tu.input.command // "")
       elif $tu.name == "WebFetch"  then ($tu.input.url // "")
       elif $tu.name == "WebSearch" then ($tu.input.query // "")
       else ($tu.input | tostring) end) as $sample
    | [$tu.name, $session, ($t | tostring), $inp, $sample]
    | @tsv
  ' {} 2>/dev/null || true
