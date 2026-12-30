#!/usr/bin/env bash
set -euo pipefail

names=""
ids=""
channel=""
last=""
platform=""
ref=""
tz="${TZ:-}"
gap_hours=3
quiet="${COMMS_QUIET:-19-9}"
record=1
ledger="${COMMS_LEDGER:-$HOME/.comms-ledger.tsv}"
people="${COMMS_PEOPLE:-$HOME/.comms-people.tsv}"

usage() {
	cat >&2 <<'USAGE'
usage: comms-opener.sh --name <Name>[,<Name>...] --id <id>[,<id>...] --platform <p> [options]

  --name      recipient's first name. Several, comma-separated, means a group:
              the opener addresses the collective and names nobody.
  --id        who they are, same order as --name. Their work email is the key
              every platform shares; any other id (Slack U..., Linear uuid,
              GitHub login) is resolved to it through the people file.
  --platform  where this message goes: slack, linear, github, email...
  --ref       what it's about there: ABC-123, repo#123, a channel name.
  --channel   room id. Keys the ledger for group greetings. Required with more
              than one --name.
  --last      YOUR last message in THIS conversation: a Slack ts or epoch
              seconds. "none" (the default) means you have never written there.
  --tz        timezone to read the clock in. Use the recipient's when known.
  --gap       hours of silence that make a same-day message a re-approach
              (default: 3).
  --quiet     START-END hours, in --tz, when nothing is sent (default:
              $COMMS_QUIET or 19-9). Inside it the opener is written for END:00
              and stderr says "send at: <epoch> (<YYYY-MM-DD HH:MM TZ>)".
  --no-record decide without writing to the ledger (dry run).
  --ledger    default: $COMMS_LEDGER or ~/.comms-ledger.tsv
  --people    default: $COMMS_PEOPLE or ~/.comms-people.tsv
              one person per line: email<TAB>alias<TAB>alias...

Prints the opener on stdout; empty means no greeting at all. Every call records
the contact, so a Linear reply and a Slack DM half an hour later are one
conversation. When today's last contact with the recipient was somewhere else,
stderr says "last contact: <name> on <platform> <ref> at <HH:MM>" so the message
can pick up from there instead of starting over.
USAGE
	exit 2
}

while [ -n "${1:-}" ]; do
	case "$1" in
	--name) names="${2:-}"; shift 2 ;;
	--id) ids="${2:-}"; shift 2 ;;
	--platform) platform="${2:-}"; shift 2 ;;
	--ref) ref="${2:-}"; shift 2 ;;
	--channel) channel="${2:-}"; shift 2 ;;
	--last) last="${2:-}"; shift 2 ;;
	--tz) tz="${2:-}"; shift 2 ;;
	--gap) gap_hours="${2:-}"; shift 2 ;;
	--quiet) quiet="${2:-}"; shift 2 ;;
	--no-record) record=0; shift ;;
	--ledger) ledger="${2:-}"; shift 2 ;;
	--people) people="${2:-}"; shift 2 ;;
	-h | --help) usage ;;
	*) echo "unknown argument: $1" >&2; usage ;;
	esac
done

[ -n "$names" ] || { echo "--name is required" >&2; usage; }
[ -n "$platform" ] || { echo "--platform is required" >&2; usage; }

IFS=',' read -r -a name_list <<<"$names"
if [ -n "$ids" ]; then
	IFS=',' read -r -a id_list <<<"$ids"
else
	id_list=("${name_list[@]}")
fi
[ "${#id_list[@]}" -eq "${#name_list[@]}" ] ||
	{ echo "--id must have as many entries as --name" >&2; exit 2; }

group=0
[ "${#name_list[@]}" -gt 1 ] && group=1
if [ "$group" -eq 1 ] && [ -z "$channel" ]; then
	echo "--channel is required when greeting a group" >&2
	exit 2
fi

case "$quiet" in
[0-9]*-[0-9]*) quiet_from=${quiet%-*} quiet_to=${quiet#*-} ;;
*) echo "--quiet must be START-END hours, e.g. 19-9" >&2; exit 2 ;;
esac

[ -n "$tz" ] && export TZ="$tz"
now=$(date +%s)
hour=$(date +%-H)

bsd_or_gnu_date() { date -r "$1" "$2" 2>/dev/null || date -d "@$1" "$2"; }
epoch_of() { date -j -f '%Y-%m-%d %H:%M:%S' "$1:00" +%s 2>/dev/null || date -d "$1" +%s; }

in_quiet=0
if [ "$quiet_from" -gt "$quiet_to" ]; then
	{ [ "$hour" -ge "$quiet_from" ] || [ "$hour" -lt "$quiet_to" ]; } && in_quiet=1
else
	[ "$hour" -ge "$quiet_from" ] && [ "$hour" -lt "$quiet_to" ] && in_quiet=1
fi
if [ "$in_quiet" -eq 1 ]; then
	send_day=$(date +%F)
	[ "$hour" -ge "$quiet_to" ] && send_day=$(bsd_or_gnu_date $((now + 86400)) +%F)
	now=$(epoch_of "$send_day $(printf '%02d' "$quiet_to"):00")
	hour=$quiet_to
	echo "send at: $now ($(bsd_or_gnu_date "$now" '+%F %H:%M %Z'))" >&2
fi
day_of() { bsd_or_gnu_date "$1" +%F; }
clock_of() { bsd_or_gnu_date "$1" +%H:%M; }

parse_ts() {
	case "$1" in
	"" | none | None | NONE) echo 0 ;;
	*[!0-9.]*) echo "timestamps must be a slack ts, epoch seconds, or 'none'" >&2; exit 2 ;;
	*) echo "${1%%.*}" ;;
	esac
}

person_key() {
	local id="$1"
	case "$id" in *@*) id=$(printf '%s' "$id" | tr '[:upper:]' '[:lower:]') ;; esac
	if [ -f "$people" ]; then
		awk -F'\t' -v id="$id" '
			{ for (i = 1; i <= NF; i++) if ($i == id) { print $1; found = 1; exit } }
			END { if (!found) print id }' "$people"
	else
		echo "$id"
	fi
}

keys=()
for id in "${id_list[@]}"; do keys+=("person:$(person_key "$id")"); done
[ "$group" -eq 1 ] && keys+=("chan:$channel")

newest_contact() {
	[ -f "$ledger" ] || { printf '0\t-\t-'; return; }
	awk -F'\t' -v keys="$(printf '%s|' "${keys[@]}")" '
		BEGIN { n = split(keys, a, "|"); for (i = 1; i <= n; i++) if (a[i] != "") want[a[i]] = 1 }
		($1 in want) && $2 + 0 > t { t = $2 + 0; p = $3; r = $4 }
		END { printf "%d\t%s\t%s", t, (p == "" ? "-" : p), (r == "" ? "-" : r) }' "$ledger"
}
IFS=$'\t' read -r contacted via about <<<"$(newest_contact)"
[ "$about" = "-" ] && about=""

effective=$(parse_ts "$last")
[ "$contacted" -gt "$effective" ] && effective="$contacted"

if [ "$group" -eq 0 ] && [ "$contacted" -gt 0 ] && [ "$(day_of "$contacted")" = "$(day_of "$now")" ] &&
	{ [ "$via" != "$platform" ] || [ "$about" != "$ref" ]; }; then
	echo "last contact: ${name_list[0]} on $via${about:+ $about} at $(clock_of "$contacted")" >&2
fi

opener=""
if [ "$effective" -eq 0 ] || [ "$(day_of "$effective")" != "$(day_of "$now")" ]; then
	if [ "$hour" -ge 5 ] && [ "$hour" -lt 12 ]; then part="Good morning"
	elif [ "$hour" -ge 12 ] && [ "$hour" -lt 18 ]; then part="Good afternoon"
	else part="Good evening"
	fi
	if [ "$group" -eq 1 ]; then opener="$part all —"; else opener="$part, ${name_list[0]} —"; fi
elif [ $(((now - effective) / 3600)) -ge "$gap_hours" ]; then
	if [ "$group" -eq 1 ]; then opener="Hey everyone!"; else opener="Hey ${name_list[0]}!"; fi
fi

[ -z "$opener" ] || echo "$opener"

[ "$record" -eq 1 ] || exit 0
mkdir -p "$(dirname "$ledger")"
tmp=$(mktemp "${ledger}.XXXXXX")
if [ -f "$ledger" ]; then
	awk -F'\t' -v drop="$(printf '%s|' "${keys[@]}")" '
		BEGIN { n = split(drop, a, "|"); for (i = 1; i <= n; i++) if (a[i] != "") skip[a[i]] = 1 }
		!($1 in skip)' "$ledger" >"$tmp"
fi
for k in "${keys[@]}"; do printf '%s\t%s\t%s\t%s\n' "$k" "$now" "$platform" "$ref" >>"$tmp"; done
mv "$tmp" "$ledger"
