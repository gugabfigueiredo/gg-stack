#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

ledger=$(mktemp "${TMPDIR:-/tmp}/slack-test.XXXXXX")
people=$(mktemp "${TMPDIR:-/tmp}/slack-people.XXXXXX")
trap 'rm -f "$ledger" "$ledger".* "$people"' EXIT
fail=0
day=$((86400))
midday_offset=$((10#$(date -u +%H) - 12))
export TZ="MID$midday_offset" COMMS_QUIET=19-9
export SLACK_ME=U000ME SLACK_BOT_IDS=U000BOT

thread() { # <my-ts> <their-ts> -> a two-person thread payload
	cat <<PAYLOAD
Channel: #team-room (C000ROOM)

=== Message from Me Myself <me@example.com> (U000ME) at x === 
Message TS: $1.000100
Opened the thread with the finding.

=== Message from Bob Builder <bob@example.com> (U000BOB) at x === 
Message TS: $2.000200
Looking now.
*Sent using* <@U000BOT|Agent>

=== Message from Deploy Bot (U000BOT) at x === 
Message TS: $2.000250
Deployed.

=== Message from Alice Example <alice@example.com> (U000ALICE) at x === 
Message TS: $2.000300
I can write the copy for that one.
PAYLOAD
}

dm() { # <their-ts> -> a DM where only they have written
	cat <<PAYLOAD
Channel: DM (D000ALICE)

=== Message from Alice Example <alice@example.com> (U000ALICE) at x === 
Message TS: $1.000400
Thanks, will look tomorrow.
PAYLOAD
}

thread_parent_without_replies() {
	cat <<PAYLOAD
=== THREAD PARENT MESSAGE ===
From: Carol Example <carol@example.com> (U000CAROL)
Time: x
Message TS: $1.277789
Hi Team - who gets these emails?

No thread messsages
PAYLOAD
}

check() { # <case> <expected-regex> <actual>
	if printf '%s\n' "$3" | grep -Eq "$2"; then
		printf 'ok    %s -> %s\n' "$1" "${3:-<nothing>}"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$1" "${3:-<nothing>}" "$2"
		fail=1
	fi
}

now=$(date +%s)
run() { ./slack-opener.sh --thread - --ledger "$ledger" --people "$people" "$@"; }

: >"$ledger"
check "group thread, I last wrote yesterday" \
	'^Good (morning|afternoon|evening) all —$' "$(thread $((now - day)) $((now - 600)) | run)"
check "same thread again" \
	'^$' "$(thread $((now - day)) $((now - 600)) | run)"
check "DM to a participant after greeting the room" \
	'^$' "$(dm $((now - 600)) | run)"

: >"$ledger"
check "DM, I last wrote yesterday" \
	'^Good (morning|afternoon|evening), Alice —$' "$(dm $((now - 600)) | run --last $((now - day)))"

: >"$ledger"
check "live exchange, I wrote 20 minutes ago" \
	'^$' "$(thread $((now - 1200)) $((now - 600)) | run)"

: >"$ledger"
check "thread where only I have written" \
	'^$' "$(thread $((now - day)) $((now - day)) 2>/dev/null | sed -n '1,5p' | run)"

: >"$ledger"
check "reply to a thread parent with no replies yet" \
	'^Good (morning|afternoon|evening), Carol —$' \
	"$(thread_parent_without_replies $((now - 600)) | run --channel C000ROOM)"

: >"$ledger"
check "JSON envelope from the MCP" \
	'^Good (morning|afternoon|evening) all —$' \
	"$(thread $((now - day)) $((now - 600)) | jq -Rs '{messages: .}' | run)"

check "a thread without SLACK_ME is refused" \
	'SLACK_ME is required' \
	"$(dm $((now - 600)) | SLACK_ME= ./slack-opener.sh --thread - --ledger "$ledger" 2>&1 || true)"

: >"$ledger"
check "a bot posting in a DM does not make it a group" \
	'^Good (morning|afternoon|evening), Alice —$' \
	"$({ dm $((now - 600)); printf '\n=== Message from Deploy Bot (U000BOT) at x === \nMessage TS: %s.000500\nDeployed.\n' $((now - 300)); } | run --no-record)"

state=$(mktemp -d "${TMPDIR:-/tmp}/slack-state.XXXXXX")
: >"$ledger"
thread $((now - day)) $((now - 600)) | jq -Rs '{session_id: "S1", tool_response: [{type: "text", text: ({messages: .} | tojson)}]}' |
	AGENT_STATE_DIR="$state" ./slack-opener.sh --capture
check "the hook's capture, read back with --thread last" \
	'^Good (morning|afternoon|evening) all —$' \
	"$(AGENT_STATE_DIR="$state" AGENT_SESSION_ID=S1 ./slack-opener.sh --thread last --ledger "$ledger" --people "$people")"
check "another session's capture is not used" \
	'no Slack thread captured in this session' \
	"$(AGENT_STATE_DIR="$state" AGENT_SESSION_ID=S2 ./slack-opener.sh --thread last --ledger "$ledger" 2>&1 || true)"
rm -rf "$state"

exit "$fail"
