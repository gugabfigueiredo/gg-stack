#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: comms-check.sh [--long] [--review-reply [-C <worktree>]] < draft.md

Checks a message draft before it is written to any platform:
  - every card or PR key is a markdown link: [ABC-123 short title](url),
    [repo#42 short title](url); keys inside code spans and fences are ignored
  - no "no rush"
Warnings, which never change the exit:
  - an email address: contact data goes in only when someone asked for those rows
  - more than $COMMS_MAX_WORDS words (default 120) of prose, unless --long
    says the reader is meant to answer inside the message
  - "need your ..." / "need you to": say you wanted their input
With --review-reply (a reply on a PR review thread):
  - no greeting line
  - with -C, the worktree has no uncommitted changes and nothing unpushed,
    so the reply never describes a fix the reviewer can't see yet

Card keys match $COMMS_CARD_RE (default [A-Z][A-Z0-9]*-[0-9]+, minus
UTF/SHA/ISO/RFC/GPT style tokens). Exit 0 = clean, 1 = every problem printed.
USAGE
	exit 2
}

review=""; repo=""; long=""
while [ -n "${1:-}" ]; do
	case "$1" in
	--review-reply) review=1; shift ;;
	--long) long=1; shift ;;
	-C) repo="${2:-}"; shift 2 ;;
	-h|--help) usage ;;
	*) echo "comms-check: unknown arg $1" >&2; usage ;;
	esac
done

card_re="${COMMS_CARD_RE:-[A-Z][A-Z0-9]*-[0-9]+}"
not_cards='^(UTF|SHA|ISO|RFC|GPT|CVE|TLS|HTTP|ES|X)-'
text=$(cat)
fail=0

prose=$(printf '%s\n' "$text" | awk '/^[[:space:]]*```/{f=!f; next} !f' \
	| sed -E 's/`[^`]*`//g; s/\[[^]]*\]\([^)]*\)//g')

bare=$( { printf '%s\n' "$prose" | grep -oE "(^|[^A-Za-z0-9/])$card_re" | sed -E 's/^[^A-Z]//' | grep -vE "$not_cards" || true
          printf '%s\n' "$prose" | grep -oE '[A-Za-z0-9_.-]+#[0-9]+' || true; } | sort -u)
if [ -n "$bare" ]; then
	echo "FAIL: bare card/PR key, write it as [KEY short title](url):"
	printf '  %s\n' $bare
	fail=1
fi

if printf '%s\n' "$text" | grep -qiE '\bno rush\b'; then
	echo 'FAIL: "no rush" — mention timing only when there is real urgency'
	fail=1
fi

if [ -n "$review" ]; then
	first=$(printf '%s\n' "$text" | grep -m1 -vE '^[[:space:]]*$' || true)
	if printf '%s\n' "$first" | grep -qiE '^[[:space:]]*(hi|hey|hello|good (morning|afternoon|evening))\b'; then
		echo "FAIL: greeting on a review-thread reply — answer the point directly"
		fail=1
	fi
	if [ -n "$repo" ]; then
		if [ -n "$(git -C "$repo" status --porcelain --untracked-files=no)" ]; then
			echo "FAIL: uncommitted changes in $repo — reply once the fix is pushed"
			fail=1
		elif ! ahead=$(git -C "$repo" rev-list --count '@{u}..HEAD' 2>/dev/null); then
			echo "FAIL: $repo has no upstream — push the fix before replying"
			fail=1
		elif [ "$ahead" != "0" ]; then
			echo "FAIL: $ahead unpushed commit(s) in $repo — reply once the fix is pushed"
			fail=1
		fi
	fi
fi

emails=$(printf '%s\n' "$text" | grep -oE '[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' | sort -u | grep -c . || true)
[ "$emails" = 0 ] || echo "WARN: $emails email address(es) — include contact data only when someone asked for those rows"

if [ -z "$long" ]; then
	max="${COMMS_MAX_WORDS:-120}"
	words=$(printf '%s\n' "$text" | awk '/^[[:space:]]*```/{f=!f; next} !f' \
		| sed -E 's/\[([^]]*)\]\([^)]*\)/\1/g' | wc -w | tr -d ' ')
	[ "$words" -le "$max" ] || echo "WARN: $words words (cap $max) — keep it short and point at the reference; --long if they answer in the message"
fi

if printf '%s\n' "$text" | grep -qiE '\bneed(ed|s)? (your|you to)\b'; then
	echo 'WARN: "need your/you to" — say you wanted their input'
fi

[ "$fail" = 0 ] && echo "MESSAGE OK"
exit "$fail"
