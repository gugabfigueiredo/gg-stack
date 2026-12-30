#!/usr/bin/env bash
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
check_script="$here/cats-check.sh"

H=$(printf '\x23')
md() { sed "s/^@@/$H$H/"; }

good=$(md <<'BODY'
**TL;DR** · external — A failed sync names the field the provider rejected.
- **Was → now:** every failure reads "try again later" → mapped errors show their message
- **Shipped:** an error map in the status writer
- **Readable:** ~2026-12-03

@@ Case
Every failed sync reads the same generic line.

Origin: external — https://example.test/thread/1

@@ Approach
Map the error codes of the provider to messages.

@@ Target
`count by (message)` on the status table, fleetwide.

Lands: ~2026-12-01 · Readable: ~2026-12-03

@@ Story
Unmapped codes still fall back.
BODY
)

pass=0 failed=0
expect() {
	local name="$1" want_code="$2" want="$3" body="$4" out code
	out=$(printf '%s\n' "$body" | "$check_script" 2>&1); code=$?
	if [ "$code" = "$want_code" ] && [ "$out" = "$want" ]; then
		echo "✓ $name"; pass=$((pass + 1))
	else
		echo "✗ $name"; echo "    want [$want_code] $want"; echo "    got  [$code] $out"; failed=1
	fi
}
edit() { printf '%s\n' "$good" | sed "$1"; }

expect "a body in full CATS shape passes" 0 "CATS OK" "$good"

expect "a gated Readable and a read Readable both pass" 0 "CATS OK" \
	"$(edit 's/^- \*\*Readable:\*\* .*/- **Readable:** gated, no date/; s/^Lands: .*/Lands: ~2026-12-01 · Readable: gated/')"
expect "a Readable already read passes when the Target carries the same date" 0 "CATS OK" \
	"$(edit 's/^- \*\*Readable:\*\* .*/- **Readable:** read 2026-12-03 — 0 over 7 days/')"

expect "a bold headline without the TL;DR prefix fails" 1 \
	"CATS: first line is not the TL;DR headline (**TL;DR** · <origin> — <claim>): **A failed sync names the field.**" \
	"$(edit '1s/.*/**A failed sync names the field.**/')"

expect "a headline with an unknown origin fails" 1 \
	"CATS: TL;DR headline needs '· <origin> — <claim>' with origin one of external, internal-product, internal-engineering, mandate: **TL;DR** · customer — A failed sync names the field." \
	"$(edit '1s/.*/**TL;DR** · customer — A failed sync names the field./')"

expect "a claim over ten words fails" 1 \
	"CATS: TL;DR claim is 12 words, the limit is 10: When the provider rejects a field, the sync now says which one." \
	"$(edit '1s/— .*/— When the provider rejects a field, the sync now says which one./')"

expect "a missing Shipped line fails and names the line it found" 1 \
	"CATS: TL;DR line 3 should be '- **Shipped:** …': - **Readable:** ~2026-12-03" \
	"$(edit '/^- \*\*Shipped/d')"

expect "a Was → now without a before and an after fails" 1 \
	"CATS: TL;DR Was → now needs '<before> → <after>': errors are clearer" \
	"$(edit 's/^- \*\*Was → now:\*\* .*/- **Was → now:** errors are clearer/')"

expect "a Readable that is neither a date nor gated fails" 1 \
	"CATS: TL;DR Readable should be ~<date>, 'gated', or 'read <date> — <reading>': the next sync" \
	"$(edit 's/^- \*\*Readable:\*\* .*/- **Readable:** the next sync/')"

expect "an Origin that disagrees with the headline fails" 1 \
	"CATS: Origin is mandate but the TL;DR says external" \
	"$(edit 's/^Origin: external/Origin: mandate/')"

expect "a Case without an Origin line fails" 1 \
	"CATS: Case has no 'Origin: <kind> — <pointer>' line" \
	"$(edit '/^Origin:/d')"

expect "a missing Approach fails" 1 "CATS: no Approach heading" \
	"$(edit "/^$H$H Approach/d")"

expect "a Target before the Approach fails" 1 \
	"CATS: Target comes before Approach; the order is Case, Approach, Target, Story" \
	"$(edit "s/^$H$H Approach/$H$H Tmp/; s/^$H$H Target/$H$H Approach/; s/^$H$H Tmp/$H$H Target/")"

expect "a Target without a dates line passes: it reads on deploy" 0 "CATS OK" \
	"$(edit '/^Lands:/d')"

expect "a dates line in the wrong shape fails" 1 \
	"CATS: Target dates should read 'Lands: ~<date> · Readable: ~<date>': Lands: next week" \
	"$(edit 's/^Lands: .*/Lands: next week/')"

expect "a Target Readable that differs from the TL;DR fails" 1 \
	"CATS: Readable differs: TL;DR 2026-12-03, Target ~2026-12-10" \
	"$(edit 's/^Lands: .*/Lands: ~2026-12-01 · Readable: ~2026-12-10/')"

expect "a template placeholder left in fails" 1 \
	"CATS: template placeholder left in, line 3:- **Shipped:** <what, one clause>" \
	"$(edit 's/^- \*\*Shipped:\*\* .*/- **Shipped:** <what, one clause>/')"

expect "an empty body fails" 1 "cats-check: empty body" "   "

out=$("$check_script" --nope 2>&1); code=$?
if [ "$code" = 2 ] && [[ "$out" == usage:* ]]; then echo "✓ an unknown flag is a usage error"; pass=$((pass + 1)); else
	echo "✗ an unknown flag is a usage error"; echo "    got [$code] $(head -1 <<<"$out")"; failed=1; fi

echo "$pass passed"
exit "$failed"
