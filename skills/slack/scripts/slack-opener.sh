#!/usr/bin/env bash
set -euo pipefail

comms_opener="$(cd "$(dirname "$0")" && pwd -P)/../../comms/scripts/comms-opener.sh"
thread=""
me="${SLACK_ME:-}"
bots="${SLACK_BOT_IDS:-}"
names=""
ids=""
channel=""
last=""
ref=""
pass=()
captures="${AGENT_STATE_DIR:-$HOME/.agents/state}/slack-threads"

capture() {
	hook=$(cat)
	sid=$(printf '%s' "$hook" | jq -r '.session_id // "manual"')
	body=$(printf '%s' "$hook" | jq -r '.tool_response | if type == "array" then map(.text // "") | join("") else tostring end')
	saved=$(printf '%s' "$body" | grep -oE 'saved to /[^[:space:]]+\.(txt|json)' | head -1 | cut -c10-) || true
	[ -n "$saved" ] && [ -f "$saved" ] && body=$(cat "$saved")
	mkdir -p "$captures"
	printf '%s' "$body" >"$captures/$sid.txt"
	find "$captures" -name '*.txt' -mtime +7 -delete
}

last_thread() {
	if [ -n "${AGENT_SESSION_ID:-}" ]; then
		f="$captures/$AGENT_SESSION_ID.txt"
	else
		f=$(ls -t "$captures"/*.txt 2>/dev/null | head -1)
	fi
	[ -n "$f" ] && [ -f "$f" ] || { echo "no Slack thread captured${AGENT_SESSION_ID:+ in this session}; read one first, or pass --thread <file>" >&2; exit 1; }
	printf '%s\n' "$f"
}

usage() {
	cat >&2 <<'USAGE'
usage: slack-opener.sh --thread <file> [options]
       slack-opener.sh --name <Name>[,<Name>...] --id <email|U...>[,...] [options]
       slack-opener.sh --capture    (PostToolUse hook: reads the hook payload on stdin)

  --thread   file holding the payload of slack_read_thread/slack_read_channel
             ("-" for stdin, "last" for the thread the hook captured
             most recently in this session). The participants, their emails, the channel and
             your own last message are read out of it. Anything passed
             explicitly wins over what the thread says.
  --me       your own Slack user id, excluded from the participants
             (default: $SLACK_ME; required with --thread).
  --bots     comma-separated Slack ids of bots whose posts are not people
             (default: $SLACK_BOT_IDS).

Everything else (--name, --id, --channel, --last, --ref, --tz, --gap, --quiet,
--no-record, --ledger, --people) goes to comms-opener.sh with
--platform slack; see its --help. The ledger is the one every platform shares.
USAGE
	exit 2
}

[ "${1:-}" = "--capture" ] && { capture; exit 0; }

while [ -n "${1:-}" ]; do
	case "$1" in
	--thread) thread="${2:-}"; shift 2 ;;
	--me) me="${2:-}"; shift 2 ;;
	--bots) bots="${2:-}"; shift 2 ;;
	--name) names="${2:-}"; shift 2 ;;
	--id) ids="${2:-}"; shift 2 ;;
	--channel) channel="${2:-}"; shift 2 ;;
	--last) last="${2:-}"; shift 2 ;;
	--ref) ref="${2:-}"; shift 2 ;;
	--no-record) pass+=("$1"); shift ;;
	--tz | --gap | --quiet | --ledger | --people) pass+=("$1" "${2:-}"); shift 2 ;;
	-h | --help) usage ;;
	*) echo "unknown argument: $1" >&2; usage ;;
	esac
done

if [ -n "$thread" ]; then
	[ -n "$me" ] || { echo "--me or SLACK_ME is required with --thread" >&2; exit 2; }
	[ "$thread" = "last" ] && thread=$(last_thread)
	payload=$(if [ "$thread" = "-" ]; then cat; else cat "$thread"; fi)
	case "$payload" in
	'{'*) payload=$(printf '%s' "$payload" | jq -r '.messages // empty') ;;
	esac

	senders=$(printf '%s\n' "$payload" | awk '
		/^=== Message from |^From: / {
			id = ""; email = ""
			if (match($0, /\(U[A-Z0-9]+\)/)) id = substr($0, RSTART + 1, RLENGTH - 2)
			if (match($0, /<[^>]+@[^>]+>/)) email = substr($0, RSTART + 1, RLENGTH - 2)
			who = $0
			sub(/^(=== Message from |From: )/, "", who)
			sub(/ [<(].*/, "", who)
			next
		}
		/^Message TS: / && id != "" { print id "\t" who "\t" $3 "\t" (email != "" ? email : id) }
	')
	others() { printf '%s\n' "$senders" | awk -F'\t' -v me="$me" -v bots="$bots" -v col="$1" '
		BEGIN { nb = split(bots, b, ","); for (i = 1; i <= nb; i++) bot[b[i]] = 1 }
		$1 != me && !($1 in bot) && !seen[$1]++ {
			v = $col; if (col == 2) { split(v, n, " "); v = n[1] }
			printf "%s%s", (c++ ? "," : ""), v
		}'; }

	[ -n "$names" ] || names=$(others 2)
	[ -n "$ids" ] || ids=$(others 4)
	header=$(printf '%s\n' "$payload" | sed -n '1p')
	[ -n "$channel" ] || channel=$(printf '%s\n' "$header" |
		awk 'match($0, /\([A-Z][A-Z0-9]+\)/) { print substr($0, RSTART + 1, RLENGTH - 2) }')
	[ -n "$ref" ] || ref=$(printf '%s\n' "$header" | awk '/^Channel: / { print $2 }')
	[ -n "$last" ] || last=$(printf '%s\n' "$senders" |
		awk -F'\t' -v me="$me" '$1 == me && $3 > t { t = $3 } END { print (t ? t : "none") }')

	if [ -z "$names" ]; then
		echo "no one but you has written in that thread — nobody to greet" >&2
		exit 0
	fi
fi

[ -n "$names" ] || { echo "--name or --thread is required" >&2; usage; }
[ -n "$ref" ] || ref="$channel"

exec "$comms_opener" --platform slack --name "$names" ${ids:+--id "$ids"} \
	${channel:+--channel "$channel"} ${last:+--last "$last"} ${ref:+--ref "$ref"} ${pass[@]+"${pass[@]}"}
