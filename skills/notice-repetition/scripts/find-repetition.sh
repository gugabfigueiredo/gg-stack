#!/usr/bin/env bash
# find-repetition.sh — cross-session repetition scanner.
#
# Asks every agent adapter (../agents/<name>/extract.sh) for the tool calls
# made within the window, normalizes them into pattern keys, groups by key,
# counts occurrences and distinct sessions, and emits JSON.
#
# Usage:
#   find-repetition.sh                            # NOTICE_REPETITION_INTERVAL window (7d), min-count 3
#   find-repetition.sh --window=24h --min-count=2
#   find-repetition.sh --refresh                  # ignore cache
#   find-repetition.sh --json                     # JSON to stdout (default)
#
# Output JSON shape:
#   [{pattern, tool, count, sessions, first_seen, last_seen, samples: [...]}]
#
# Cache: $AGENT_STATE_DIR/notice-repetition/cache.json with 5-minute TTL.
set -euo pipefail

WINDOW="${NOTICE_REPETITION_INTERVAL:-7d}"
MIN_COUNT=3
REFRESH=0
STATE_DIR="${AGENT_STATE_DIR:-$HOME/.agents/state}/notice-repetition"
mkdir -p "$STATE_DIR"
CACHE="$STATE_DIR/cache.json"
AGENTS_DIR="$(cd "$(dirname "$0")/../agents" && pwd)"
CACHE_TTL=300

for arg in "$@"; do
  case "$arg" in
    --window=*)    WINDOW="${arg#--window=}" ;;
    --min-count=*) MIN_COUNT="${arg#--min-count=}" ;;
    --refresh)     REFRESH=1 ;;
    --json|--full) : ;;
    -h|--help)
      grep '^# ' "$0" | sed 's/^# \{0,1\}//' | head -20
      exit 0
      ;;
  esac
done

# Compute window seconds
case "$WINDOW" in
  *h) hours="${WINDOW%h}"; window_secs=$(( hours * 3600 )) ;;
  *d) days="${WINDOW%d}";  window_secs=$(( days * 86400 )) ;;
  *m) mins="${WINDOW%m}";  window_secs=$(( mins * 60 )) ;;
  *)  echo "find-repetition: bad --window '$WINDOW' (use 72h, 24h, 7d)" >&2; exit 2 ;;
esac

now=$(date -u +%s)
cutoff=$(( now - window_secs ))

# Serve from cache if fresh and same args
if [ $REFRESH -eq 0 ] && [ -f "$CACHE" ]; then
  mtime=$(stat -c %Y "$CACHE" 2>/dev/null || stat -f %m "$CACHE" 2>/dev/null || echo 0)
  age=$(( now - mtime ))
  if [ "$age" -lt "$CACHE_TTL" ]; then
    cached_window=$(jq -r '._meta.window // ""' "$CACHE" 2>/dev/null || echo "")
    cached_min=$(jq -r '._meta.min_count // 0' "$CACHE" 2>/dev/null || echo 0)
    if [ "$cached_window" = "$WINDOW" ] && [ "$cached_min" = "$MIN_COUNT" ]; then
      jq '.clusters' "$CACHE"
      exit 0
    fi
  fi
fi

# Extract and normalize one row at a time.
#
# Normalization rules:
#   Bash: tokenize the `command` string, strip quoted literals, numeric
#         literals, file paths (containing `/`), hex/UUID-shaped IDs. Keep
#         binary + subcommand keywords + flag NAMES (--foo, -x), drop flag
#         values. Result: `bq query --use_legacy_sql` style.
#
#   MCP tools (anything starting with mcp__): pattern = `<tool_name> [keys]`
#         where keys = sorted input keys.
#
#   WebFetch / WebSearch: pattern = `webfetch <domain> <path-shape>` where
#         numeric segments → :n, UUID-shaped → :id.
#
#   All other tools (Read, Edit, Grep, Bash, etc.): pattern = `<tool>`.
#         (Too generic to cluster usefully on input shape — these are
#         filtered out below the min-count threshold by being too varied.)
#
# We do normalization in awk fed from jq.

awk_normalize='
function normalize_bash(cmd,    out, tokens, i, t) {
  # Strip single-quoted literals
  gsub(/'\''[^'\'']*'\''/, " ", cmd)
  # Strip double-quoted literals
  gsub(/"[^"]*"/, " ", cmd)
  # Strip $(...) and ${...}
  while (match(cmd, /\$\([^)]*\)/) || match(cmd, /\$\{[^}]*\}/)) {
    cmd = substr(cmd, 1, RSTART-1) " " substr(cmd, RSTART+RLENGTH)
  }
  # Tokenize on whitespace
  n = split(cmd, tokens, /[ \t\n]+/)
  out = ""
  for (i = 1; i <= n; i++) {
    t = tokens[i]
    if (t == "") continue
    # Drop file paths
    if (index(t, "/") > 0) continue
    # Drop numeric literals
    if (t ~ /^-?[0-9]+(\.[0-9]+)?$/) continue
    # Drop hex / uuid-shaped IDs (length >= 8, only [0-9a-f-])
    if (t ~ /^[0-9a-fA-F-]{8,}$/ && t ~ /[0-9]/) continue
    # Drop redirections and pipes (operators)
    if (t == "|" || t == "&&" || t == "||" || t == ";" || t == ">" || t == "<" || t == ">>" ) continue
    # Strip flag values: --foo=bar → --foo
    if (t ~ /^--[A-Za-z][A-Za-z0-9_-]*=/) {
      sub(/=.*/, "", t)
    }
    # Drop bare numeric flag values
    if (t ~ /^[+-][0-9]+$/) continue
    out = (out == "" ? t : out " " t)
  }
  # Cap to 10 tokens — beyond that, we are clustering noise.
  n = split(out, tokens, " ")
  if (n > 10) {
    out = ""
    for (i = 1; i <= 10; i++) out = (out == "" ? tokens[i] : out " " tokens[i])
  }
  return out
}

function normalize_webfetch(url,    proto, rest, host, path, parts, i, out) {
  sub(/^https?:\/\//, "", url)
  # Split host and path
  if (match(url, /\//)) {
    host = substr(url, 1, RSTART-1)
    path = substr(url, RSTART)
  } else {
    host = url
    path = ""
  }
  # Strip query string
  sub(/\?.*$/, "", path)
  # Normalize path segments
  n = split(path, parts, "/")
  out = "/"
  for (i = 1; i <= n; i++) {
    p = parts[i]
    if (p == "") continue
    if (p ~ /^[0-9]+$/) p = ":n"
    else if (p ~ /^[0-9a-fA-F-]{8,}$/) p = ":id"
    out = out p "/"
  }
  return host out
}

BEGIN { FS = "\t" }
{
  tool = $1
  session = $2
  ts = $3
  input = $4

  if (tool == "Bash") {
    # parse command out of input json — input is jq-escaped JSON
    # We rely on jq to have pre-emitted .input.command separately when Bash.
    pattern = "bash " normalize_bash(input)
  } else if (tool == "WebFetch" || tool == "WebSearch") {
    pattern = tolower(tool) " " normalize_webfetch(input)
  } else if (tool ~ /^mcp__/) {
    # input here is space-separated sorted keys (pre-emitted by jq)
    pattern = tool " [" input "]"
  } else {
    # Generic tools: tool name only. Filtered later.
    pattern = tool
  }

  # Sample (truncated)
  sample = $5
  if (length(sample) > 200) sample = substr(sample, 1, 197) "..."
  print pattern "\t" tool "\t" session "\t" ts "\t" sample
}
'

# Each adapter emits tab-separated rows:
#   tool \t session \t epoch \t input-for-normalization \t sample
# with its tools mapped onto the canonical names the normalizer knows:
#   Bash (input = the command), WebFetch (the url), WebSearch (the query),
#   mcp__* (sorted input keys joined by space); any other tool, empty input.
rows=$(
  for extract in "$AGENTS_DIR"/*/extract.sh; do
    [ -x "$extract" ] || continue
    "$extract" "$cutoff" 2>/dev/null || true
  done
)

if [ -z "$rows" ]; then
  printf '[]\n' | tee >(jq -n --arg w "$WINDOW" --argjson mc "$MIN_COUNT" --argjson now "$now" \
    '{_meta:{window:$w, min_count:$mc, generated_at:$now}, clusters:[]}' \
    > "${CACHE}.tmp" && mv "${CACHE}.tmp" "$CACHE") >/dev/null
  printf '[]\n'
  exit 0
fi

# Normalize
normalized=$(printf '%s\n' "$rows" | awk "$awk_normalize")

# Group with jq: input lines are TSV: pattern \t tool \t session \t ts \t sample
clusters=$(printf '%s\n' "$normalized" | jq -R -s --argjson mc "$MIN_COUNT" '
  split("\n") | map(select(length > 0))
  | map(split("\t")) | map({
      pattern: .[0],
      tool: .[1],
      session: .[2],
      ts: (.[3] | tonumber? // 0),
      sample: .[4]
    })
  | group_by(.pattern)
  | map({
      pattern: .[0].pattern,
      tool: .[0].tool,
      count: length,
      sessions: ([.[].session] | unique | length),
      first_seen: ([.[].ts] | min),
      last_seen:  ([.[].ts] | max),
      samples:    ([.[].sample] | unique | .[0:3])
    })
  | map(select(.count >= $mc))
  | sort_by(-.count)
')

# Write cache and emit
jq -n --argjson c "$clusters" --arg w "$WINDOW" --argjson mc "$MIN_COUNT" --argjson now "$now" \
  '{_meta:{window:$w, min_count:$mc, generated_at:$now}, clusters:$c}' \
  > "${CACHE}.tmp" && mv "${CACHE}.tmp" "$CACHE"

printf '%s\n' "$clusters"
