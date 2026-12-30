#!/usr/bin/env bash
# notice-repetition.sh — orchestrator.
#
# Pipes find-repetition | merge-clusters | classify | discover-host | check-overlap | draft.
# Each cluster flows through the pipeline independently.
#
# Modes:
#   --due                   --summary, but only once per NOTICE_REPETITION_INTERVAL
#                           (default 7d) over that window; silent otherwise and
#                           when nothing repeats. For agent session hooks.
#   --summary               Top-3 clusters as bullets, < 200 words.
#   --full                  Full proposal markdown (default).
#   --sequences             What agents do in a row, what failed and what came next.
#   --json                  Emit final pipeline JSON, no proposal rendering.
#   --apply --ids=1,3,...   Apply selected proposals.
#   --window=7d             Pass through to scanner (default: the interval).
#   --min-count=3           Pass through to scanner.
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "$0")" && pwd)"

MODE="full"
INTERVAL="${NOTICE_REPETITION_INTERVAL:-7d}"
WINDOW="$INTERVAL"
QUIET_EMPTY=0
MIN_COUNT=3
APPLY_IDS=""

for arg in "$@"; do
  case "$arg" in
    --due)     MODE="due" ;;
    --summary) MODE="summary" ;;
    --full)    MODE="full" ;;
    --json)    MODE="json" ;;
    --sequences) MODE="sequences" ;;
    --apply)   MODE="apply" ;;
    --ids=*)   APPLY_IDS="${arg#--ids=}" ;;
    --window=*)    WINDOW="${arg#--window=}" ;;
    --min-count=*) MIN_COUNT="${arg#--min-count=}" ;;
    -h|--help)
      grep '^# ' "$0" | sed 's/^# \{0,1\}//' | head -20
      exit 0
      ;;
  esac
done

if [ "$MODE" = due ]; then
  case "$INTERVAL" in
    *d) interval_secs=$(( ${INTERVAL%d} * 86400 )) ;;
    *h) interval_secs=$(( ${INTERVAL%h} * 3600 )) ;;
    *)  echo "notice-repetition: bad NOTICE_REPETITION_INTERVAL '$INTERVAL' (use 7d, 72h)" >&2; exit 2 ;;
  esac
  state_dir="${AGENT_STATE_DIR:-$HOME/.agents/state}/notice-repetition"
  mkdir -p "$state_dir"
  stamp="$state_dir/last-run"
  last=$(cat "$stamp" 2>/dev/null || echo 0)
  now=$(date -u +%s)
  [ $(( now - last )) -ge "$interval_secs" ] || exit 0
  # Stamped before the scan so sessions starting together don't all run it.
  echo "$now" > "$stamp"
  MODE="summary"
  WINDOW="$INTERVAL"
  QUIET_EMPTY=1
fi

if [ "$MODE" = sequences ]; then
  exec "$SKILL_DIR/find-sequences.py" --window="$WINDOW" --min-count="$MIN_COUNT"
fi

# Stage 1: scan
clusters=$("$SKILL_DIR/find-repetition.sh" --window="$WINDOW" --min-count="$MIN_COUNT")

if [ "$(printf '%s' "$clusters" | jq 'length')" = "0" ]; then
  case "$MODE" in
    summary|full) [ "$QUIET_EMPTY" = 1 ] || echo "_No recurring patterns above threshold ($MIN_COUNT+ in last $WINDOW)._" ;;
    json) echo "[]" ;;
  esac
  exit 0
fi

# Stage 2: merge
merged=$(printf '%s' "$clusters" | "$SKILL_DIR/merge-clusters.sh")
[ "$MODE" = summary ] && merged=$(printf '%s' "$merged" | jq '.[0:3]')

# Stages 3-5: per-cluster classify → discover → check-overlap
processed=$(printf '%s' "$merged" | jq -c '.[]' | while IFS= read -r c; do
  printf '%s' "$c" \
    | "$SKILL_DIR/classify-cluster.sh" \
    | "$SKILL_DIR/discover-target-host.sh" \
    | "$SKILL_DIR/check-overlap.sh"
done | jq -s '.')

# Mode dispatch
case "$MODE" in
  json)
    printf '%s\n' "$processed"
    ;;
  summary)
    echo "**Recurring patterns ($WINDOW, $MIN_COUNT+):**"
    printf '%s' "$processed" | jq -r '
      .[0:3][] |
      "- `\(.pattern)` — \(.count)x in \(.sessions) sessions" +
      (if .target_repo then " → \(.target_repo)" else " → host TBD" end) +
      (if .overlap.has_overlap then " (extend \(.overlap.overlap_target))" else "" end)
    '
    ;;
  full)
    i=0
    printf '%s' "$processed" | jq -c '.[]' | while IFS= read -r c; do
      i=$((i+1))
      echo ""
      echo "### #$i"
      printf '%s' "$c" | "$SKILL_DIR/draft-proposal.sh"
    done
    ;;
  apply)
    [ -z "$APPLY_IDS" ] && { echo "notice-repetition: --apply requires --ids=..." >&2; exit 2; }
    i=0
    printf '%s' "$processed" | jq -c '.[]' | while IFS= read -r c; do
      i=$((i+1))
      case ",$APPLY_IDS," in *",$i,"*)
        echo "applying #$i ..."
        printf '%s' "$c" | "$SKILL_DIR/apply-proposal.sh"
        ;;
      esac
    done
    ;;
esac
