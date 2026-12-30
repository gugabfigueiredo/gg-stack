#!/usr/bin/env bash
set -euo pipefail

state="${INBOX_STATE:-${XDG_STATE_HOME:-$HOME/.local/state}/inbox}"
me="${INBOX_SLACK_ME:-}"
team="${INBOX_LINEAR_TEAM:-}"
channels="${INBOX_SLACK_CHANNELS:-}"
cadence_labels="${INBOX_CADENCE_LABELS:-}"
cadence_levels="${INBOX_CADENCE_LEVELS:-}"

usage() {
	cat >&2 <<'USAGE'
usage: inbox.sh start [--since YYYY-MM-DD|<epoch>]
       inbox.sh sweep [--me <slack user id>] [--tsv]
       inbox.sh asked <card id>...
       inbox.sh capture    (PostToolUse hook: reads the hook payload on stdin)

start opens a sweep and prints the connector calls to make: three, plus
one Slack search per channel in INBOX_SLACK_CHANNELS.
sweep merges what the hook captured into one entry per card or thread:
one markdown bullet each, the item linked to its card or thread, then who,
when and the latest update. --tsv prints columns instead.
With INBOX_CADENCE_LABELS set, start adds one Linear call per label, and
sweep flags open cards with that label gone quiet past the cadence of their
level label (INBOX_CADENCE_LEVELS, e.g. P1=1,P2=2: "due"), or carrying no
level label at all ("miss"). asked records that you asked for a card's level,
so its miss row stops showing.
USAGE
	exit 2
}

start() {
	since=""
	while [ -n "${1:-}" ]; do
		case "$1" in
		--since) since="${2:-}"; shift 2 ;;
		*) usage ;;
		esac
	done
	now=$(date +%s)
	[ -n "$since" ] || since=$(cat "$state/last-run" 2>/dev/null || echo $((now - 86400)))
	case "$since" in
	*-*) since=$(jq -rn --arg d "$since" '$d | strptime("%Y-%m-%d") | mktime') ;;
	esac
	case "$since" in
	'' | *[!0-9]*) echo "inbox: --since must be YYYY-MM-DD or an epoch" >&2; exit 2 ;;
	esac

	rm -rf "$state/capture"
	mkdir -p "$state/capture"
	printf '%s %s\n' "$since" "$now" >"$state/sweep"

	iso=$(jq -rn --argjson s "$since" '$s | todate')
	cat <<CALLS
sweep window: since $iso ($since)
make these calls in one turn, then run: inbox.sh sweep
  Linear get_notifications                unreadOnly=true limit=100
  Linear list_issues                      assignee=me${team:+ team=$team} updatedAt=$iso limit=100 fields=[id,title,url,updatedAt,status]
  Slack  slack_search_public_and_private  query="<@${me:-YOUR_SLACK_ID}>" after=$since sort=timestamp include_context=false limit=20
CALLS
	IFS=, read -ra labels <<<"$cadence_labels"
	for l in ${labels[@]+"${labels[@]}"}; do
		printf '  Linear list_issues                      label="%s"%s orderBy=updatedAt limit=250 fields=[id,title,url,updatedAt,status,statusType,labels,createdBy]\n' "$l" "${team:+ team=$team}"
	done
	for ch in ${channels//,/ }; do
		printf '  Slack  slack_search_public_and_private  query="in:#%s" after=%s sort=timestamp include_context=false limit=20\n' "${ch#\#}" "$since"
	done
	echo "follow hasNextPage / cursor on any of them; every page is captured."
}

sweep_open_within_the_hour() {
	[ -n "$(find "$state/sweep" -mmin -60 2>/dev/null)" ]
}

capture() {
	sweep_open_within_the_hour || exit 0
	payload=$(cat)
	saved=$(printf '%s' "$payload" | jq -r '.tool_response | strings | capture("saved to (?<p>/[^\\s]+\\.(txt|json))").p // empty' 2>/dev/null) || true
	[ -f "$saved" ] && payload=$(printf '%s' "$payload" | jq --rawfile r "$saved" '.tool_response = $r')
	name=$(printf '%s' "$payload" | jq -r '"\(.session_id)/\(.tool_name)-\(.tool_use_id)"' 2>/dev/null) || exit 0
	mkdir -p "$state/capture/${name%/*}"
	printf '%s' "$payload" >"$state/capture/$name.json"
}

kinds_missing_in() {
	kinds=$(jq -r "$unwrap"' .tool_response | unwrap | objects | keys[]' "$1"/*.json | sort -u)
	for k in notifications issues results; do
		printf '%s\n' "$kinds" | grep -qx "$k" || printf ' %s' "$k"
	done
}

unwrap='
def unwrap: if type == "array" then map(.text // "") | join("") | unwrap
  elif type == "string" then (try fromjson catch {}) | (if type == "array" or type == "string" then unwrap else . end)
  else . end;'

merge=$unwrap'
def epoch: sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601;
def snip: gsub("<@[A-Z0-9]+\\|(?<n>[^>]+)>"; "@\(.n)") | gsub("<[^|>]+\\|(?<t>[^>]+)>"; .t)
  | gsub("\\s+"; " ") | ltrimstr(" ") | .[0:280];
def reply: .tool_response | unwrap;
def card: capture("/issue/(?<k>[A-Z]+-[0-9]+)").k;
def rank: {yes: 0, due: 1, miss: 2, ask: 3}[.wait] // 4;

map(reply) as $r
| ($r | map(.notifications // empty) | add // []) as $n
| ($r | map(.issues // empty) | add // []) as $all
| ($all | map(select(has("labels") | not))) as $i
| ($all | map(select(has("labels") and (.labels | any(. as $l | $cadence | any(. == $l))))
              | select(.statusType != "completed" and .statusType != "canceled"))
  | unique_by(.id)) as $c
| ($r | map(.results // empty | strings) | join("\n---\n")) as $s
| [
    ($n[]
     | ((.url | card) // (.title | capture("^\\[(?<k>[A-Z]+-[0-9]+)\\]").k) // .id) as $k
     | { key: $k, src: "linear", item: "\($k) \(.title)", who: ((.subtitle | capture("^(Assigned|Marked) .* by (?<n>[^ ]+)$").n) // (.subtitle | split(" ")[0])),
         last: (.createdAt | epoch),
         wait: (if .type | test("Mention|Assign|NewComment|Reply") then "yes" else "fyi" end),
         note: (.subtitle | sub("^[^:]*: ?"; "") | snip), url: .url }),
    ($i[] | select((.updatedAt | epoch) >= $since)
     | { key: .id, src: "linear", item: "\(.id) \(.title)", who: "", last: (.updatedAt | epoch),
         wait: "fyi", note: "updated, now \(.status)", url: .url, status: .status }),
    ($c[]
     | ([.labels[] as $l | $levels[$l] // empty | {level: $l, days: .}] | min_by(.days)) as $lv
     | ((($now - (.updatedAt | epoch)) / 86400) | floor) as $quiet
     | { key: .id, src: "linear", item: "\(.id) \(.title)", who: (.createdBy // ""), last: (.updatedAt | epoch),
         url: .url, status: .status }
     | if $lv == null then
         select(.key as $k | $asked | any(. == $k) | not)
         | . + { wait: "miss", note: "no level label (\($levels | keys | join("/"))): ask \(if .who != "" then .who else "the filer" end) for it" }
       elif $quiet >= $lv.days then
         . + { wait: "due", note: "\($lv.level) · quiet \($quiet)d, cadence \($lv.days)d" }
       else empty end),
    ($s | split("\n---\n")[] | select(test("Message_ts:"))
     | capture("Channel: (?<ch>[^\n]+?) \\(ID: (?<id>[A-Z0-9]+)\\)") as $c
     | capture("From: (?<name>[^<(\n]+?) (?:<[^>\n]*> )?\\(ID: (?<id>[A-Z0-9]+)\\)(?<rest>[^\n]*)") as $f
     | select($f.id != $me)
     | capture("Message_ts: (?<ts>[0-9.]+)").ts as $ts
     | (capture("Text: ?\n(?<t>[\\s\\S]*)").t // "") as $text
     | ((if $f.rest | test("BOT") then $text | card else empty end)
        // "\($c.id):\(capture("thread_ts=(?<t>[0-9.]+)").t // $ts)") as $k
     | { key: $k, src: "slack", item: $c.ch, last: ($ts | tonumber | floor),
         who: (if $f.rest | test("BOT") then ($text | capture("<@[A-Z0-9]+\\|(?<n>[^>]+)>").n) // $f.name else $f.name end),
         wait: (if ($c.ch | test("DM")) or ($me != "" and ($text | test("<@\($me)"))) then "yes"
               elif ($c.ch | ltrimstr("#")) as $n | $watched | any(. == $n) then "ask" else "fyi" end),
         note: ($text | snip), url: (capture("Permalink: \\[link\\]\\((?<u>[^)]+)\\)").u // "") }
     | select(.last >= $since))
  ]
| group_by(.key)
| map(sort_by([(-rank), (.src == "linear"), .last]) as $g
    | $g[-1] + {
        src: ($g | map(.src) | unique | join("+")),
        last: ($g | map(.last) | max),
        status: (($g | map(.status // empty) | first) // ""),
        item: (($g | map(select(.status)) | .[0].item) // ($g | map(select(.src == "linear")) | .[0].item) // $g[-1].item) })
| sort_by([rank, -.last])
| map(.when = (.last | localtime | strftime("%m-%d %H:%M")))
| if $tsv then
    (["SOURCE", "ITEM", "WHO", "LAST", "WAITING", "STATUS", "NOTE", "URL"] | @tsv),
    (.[] | [.src, .item, .who, .when, .wait, .status, .note, .url] | @tsv)
  else
    .[] | (.item | gsub("(?<b>[\\[\\]])"; "\\\(.b)")) as $label
    | "- **\(.wait)** \(if .url != "" then "[\($label)](\(.url))" else $label end)"
      + "\(if .status != "" then " (\(.status))" else "" end)"
      + " — \(if .who != "" then "\(.who) · " else "" end)\(.when) · \(.src): \(.note)"
  end
'

sweep() {
	tsv=false
	while [ -n "${1:-}" ]; do
		case "$1" in
		--me) me="${2:-}"; shift 2 ;;
		--tsv) tsv=true; shift ;;
		*) usage ;;
		esac
	done
	read -r since started 2>/dev/null <"$state/sweep" || { echo "inbox: no open sweep; run: inbox.sh start" >&2; exit 1; }
	sessions=$(ls -t "$state/capture" 2>/dev/null)
	[ -n "$sessions" ] || { echo "inbox: nothing captured; install the PostToolUse hook or pipe replies to capture (see SKILL.md)" >&2; exit 1; }
	dir="" missing=""
	for s in $sessions; do
		m=$(kinds_missing_in "$state/capture/$s")
		[ -n "$missing" ] || missing="$m"
		[ -n "$m" ] || { dir="$state/capture/$s"; break; }
	done
	[ -n "$dir" ] || { echo "inbox: no capture for:$missing (notifications=Linear inbox, issues=Linear list_issues, results=Slack search)" >&2; exit 1; }

	list() { jq -cn --arg c "$1" '$c | split(",") | map(ltrimstr("#") | select(. != ""))'; }
	levels=$(jq -cn --arg c "$cadence_levels" '$c | split(",") | map(select(contains("=")) | split("=") | {(.[0]): (.[1] | tonumber)}) | add // {}')
	asked='[]'; [ -f "$state/asked" ] && asked=$(jq -Rsc 'split("\n") | map(select(. != ""))' "$state/asked")
	jq -rs --arg me "$me" --argjson watched "$(list "$channels")" --argjson since "$since" --argjson tsv "$tsv" \
		--argjson cadence "$(list "$cadence_labels")" --argjson levels "$levels" --argjson asked "$asked" --argjson now "$started" \
		"$merge" "$dir"/*.json
	echo "$started" >"$state/last-run"
	rm -f "$state/sweep"
}

asked() {
	[ "$#" -gt 0 ] || usage
	mkdir -p "$state"
	printf '%s\n' "$@" >>"$state/asked"
}

case "${1:-}" in
start | sweep | capture | asked) cmd="$1"; shift; "$cmd" "$@" ;;
*) usage ;;
esac
