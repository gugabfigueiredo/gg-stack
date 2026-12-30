#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: cats-check.sh [--body-file <path>]     (default: the body on stdin)

Checks a card, PR or plan body against the CATS shape in reference/cats.md:

  TL;DR     the first line is the headline: bold TL;DR, a dot, an origin, a dash,
            and a claim of at most 10 words; the next three lines are
            "- **Was → now:** <before> → <after>", "- **Shipped:** <what>" and
            "- **Readable:** <~date | gated | read date>", in that order
  sections  Case, Approach and Target headings, in that order (Story optional)
  Origin    an "Origin:" line in the Case, whose kind matches the headline's
  Target    optional: a "Lands: ~<date> · Readable: ~<date>" line, for a reading
            that waits after deploy, whose Readable matches the TL;DR's
  template  no placeholder from the template left in

Origins: external, internal-product, internal-engineering, mandate.

Exit 0 = the body holds the shape. Exit 1 = it does not; every miss is printed.
Exit 2 = usage. It checks shape only: whether the claim is true is the reader's.
USAGE
	exit 2
}

body_file=""
while [ "$#" -gt 0 ]; do
	case "$1" in
	--body-file) body_file="${2:-}"; shift 2 ;;
	-h | --help) usage ;;
	*) usage ;;
	esac
done
if [ -n "$body_file" ]; then
	body=$(cat "$body_file")
else
	body=$(cat)
fi
[ -n "${body//[[:space:]]/}" ] || { echo "cats-check: empty body" >&2; exit 1; }

H=$(printf '\x23')
origins='external|internal-product|internal-engineering|mandate'
date_re='[0-9]{4}-[0-9]{2}-[0-9]{2}'
misses=()
miss() { misses+=("$1"); }

lines=()
while IFS= read -r l; do lines+=("$l"); done < <(printf '%s\n' "$body" | sed 's/\r$//' | awk 'NF')

headline="${lines[0]:-}"
tldr_origin=""
head_re="^\*\*TL;DR\*\* · ($origins) — (.+)$"
if [[ "$headline" =~ $head_re ]]; then
	tldr_origin="${BASH_REMATCH[1]}"
	claim="${BASH_REMATCH[2]}"
	words=$(wc -w <<<"$claim" | tr -d ' ')
	[ "$words" -le 10 ] || miss "TL;DR claim is $words words, the limit is 10: $claim"
elif [[ "$headline" == '**TL;DR**'* ]]; then
	miss "TL;DR headline needs '· <origin> — <claim>' with origin one of ${origins//|/, }: $headline"
else
	miss "first line is not the TL;DR headline (**TL;DR** · <origin> — <claim>): $headline"
fi

slot() {
	local i="$1" label="$2" line="${lines[$1]:-}"
	if [[ "$line" != "- **$label:** "* ]]; then
		miss "TL;DR line $((i + 1)) should be '- **$label:** …': ${line:-(missing)}"
		return 1
	fi
	printf '%s' "${line#"- **$label:** "}"
}
if was=$(slot 1 "Was → now") && [[ "$was" != *" → "* ]]; then
	miss "TL;DR Was → now needs '<before> → <after>': $was"
fi
slot 2 "Shipped" >/dev/null || true
tldr_readable=""
if readable=$(slot 3 "Readable"); then
	if [[ "$readable" =~ ^~($date_re) ]] || [[ "$readable" =~ ^read\ ($date_re) ]]; then
		tldr_readable="${BASH_REMATCH[1]}"
	elif [[ "$readable" != gated* ]]; then
		miss "TL;DR Readable should be ~<date>, 'gated', or 'read <date> — <reading>': $readable"
	fi
fi

section() {
	printf '%s\n' "$body" | awk -v h="$H" -v name="$1" '
		BEGIN { re = "^" h "+[[:space:]]*" name "([[:space:]]|$)" }
		tolower($0) ~ re { f = 1; next }
		f && $0 ~ ("^" h "+[[:space:]]") { exit }
		f'
}
heading_line() {
	printf '%s\n' "$body" | awk -v h="$H" -v name="$1" '
		tolower($0) ~ ("^" h "+[[:space:]]*" name "([[:space:]]|$)") { print NR; exit }'
}
prev=0 prev_name=""
for name in Case Approach Target; do
	n=$(heading_line "$(tr '[:upper:]' '[:lower:]' <<<"$name")")
	if [ -z "$n" ]; then
		miss "no $name heading"
		continue
	fi
	[ "$n" -gt "$prev" ] || miss "$name comes before $prev_name; the order is Case, Approach, Target, Story"
	prev="$n" prev_name="$name"
done

case_text=$(section case)
origin_line=$(grep -m1 -E '^Origin:' <<<"$case_text" || true)
origin_re="^Origin: ($origins)( |$)"
if [ -z "$origin_line" ]; then
	[ -z "$(heading_line case)" ] || miss "Case has no 'Origin: <kind> — <pointer>' line"
elif [[ "$origin_line" =~ $origin_re ]]; then
	if [ -n "$tldr_origin" ] && [ "${BASH_REMATCH[1]}" != "$tldr_origin" ]; then
		miss "Origin is ${BASH_REMATCH[1]} but the TL;DR says $tldr_origin"
	fi
else
	miss "Origin kind should be one of ${origins//|/, }: $origin_line"
fi

target_text=$(section target)
lands_line=$(grep -m1 -E '^Lands:' <<<"$target_text" || true)
lands_re="^Lands: (~$date_re|gated|landed $date_re)[^·]*· Readable: (.+)$"
if [[ "$lands_line" =~ $lands_re ]]; then
	target_readable="${BASH_REMATCH[2]}"
	if [ -n "$tldr_readable" ] && [[ "$target_readable" != *"$tldr_readable"* ]]; then
		miss "Readable differs: TL;DR $tldr_readable, Target $target_readable"
	fi
elif [ -n "$lands_line" ]; then
	miss "Target dates should read 'Lands: ~<date> · Readable: ~<date>': $lands_line"
fi

placeholders=$(grep -nE '<the claim|<before>|<after>|<what[ ,>]|<date>|<external \||<thread, card or notice>|<the symptom|<the mechanism|<the observation' <<<"$body" || true)
[ -z "$placeholders" ] || while IFS= read -r p; do miss "template placeholder left in, line $p"; done <<<"$placeholders"

if [ "${#misses[@]}" -eq 0 ]; then
	echo "CATS OK"
	exit 0
fi
printf 'CATS: %s\n' "${misses[@]}"
exit 1
