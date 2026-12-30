#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

ledger=$(mktemp "${TMPDIR:-/tmp}/comms-test.XXXXXX")
people=$(mktemp "${TMPDIR:-/tmp}/comms-people.XXXXXX")
trap 'rm -f "$ledger" "$ledger".* "$people"' EXIT
fail=0
printf 'alice@example.com\tU000ALICE\t00000000-0000-0000-0000-00000000a11c\talice-gh\n' >"$people"

check() {
	if printf '%s\n' "$3" | grep -Eq "$2"; then
		printf 'ok    %s -> %s\n' "$1" "${3:-<nothing>}"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$1" "${3:-<nothing>}" "$2"
		fail=1
	fi
}

run() { COMMS_QUIET=0-0 ./comms-opener.sh --ledger "$ledger" --people "$people" "$@" 2>&1; }

: >"$ledger"
check "first Linear reply of the day greets" \
	'^Good (morning|afternoon|evening), Alice —$' \
	"$(run --platform linear --ref ABC-123 --name Alice --id 00000000-0000-0000-0000-00000000a11c)"
check "a Slack DM after the Linear reply picks up from it" \
	'^last contact: Alice on linear ABC-123 at [0-9]{2}:[0-9]{2}$' \
	"$(run --platform slack --ref DM --name Alice --id Alice@Example.com)"
check "a GitHub reply resolves her login to the same person" \
	'^last contact: Alice on slack DM at' \
	"$(run --platform github --ref repo#42 --name Alice --id alice-gh)"
check "the same thread again says nothing" \
	'^$' \
	"$(run --platform github --ref repo#42 --name Alice --id alice-gh)"
check "someone unmapped is a different person" \
	'^Good (morning|afternoon|evening), Bob —$' \
	"$(run --platform github --ref repo#42 --name Bob --id bob-gh)"
check "a dry run leaves no trace" \
	'^Good (morning|afternoon|evening), Carol —$' \
	"$(run --platform linear --name Carol --id carol@example.com --no-record;
		run --platform linear --name Carol --id carol@example.com --no-record)"

h=$(TZ=UTC date +%-H)
next=$(((h + 1) % 24))
check "inside the quiet range it greets for the send hour" \
	"^send at: [0-9]+ \\([0-9-]+ $(printf '%02d' "$next"):00 UTC\\)\$" \
	"$(run --platform slack --name Dave --id dave@example.com --tz UTC --quiet "$h-$next" --no-record | grep "^send at")"
check "an empty quiet range sends now" \
	'^Good (morning|afternoon|evening), Dave —$' \
	"$(run --platform slack --name Dave --id dave@example.com --tz UTC --quiet "$next-$next" --no-record)"
check "a late-night message is a morning one" \
	'Good morning, Erin —' \
	"$(run --platform slack --name Erin --id erin@example.com --tz UTC --quiet "$h-9" --no-record)"

exit "$fail"
