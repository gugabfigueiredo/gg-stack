#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/test-check-guide.sh

Breaks a copy of the guide in one way at a time and expects check-guide.sh to refuse it
for that reason. Covers What goes wrong, and one form it has to accept. Prints each miss.
EOF
  exit 2
}

[[ -z "${1-}" ]] || usage

cd "$(dirname "$0")/.."
copy="$(mktemp -d)"
trap 'rm -rf "$copy"' EXIT
cp -R . "$copy/go"
cd "$copy/go"

misses=0
miss() {
  echo "test-check-guide: $1" >&2
  misses=$((misses + 1))
}

refuses() {
  local what="$1" want="$2" file="guide/$3" change="$4" got
  cp "$file" "$copy/before"
  sed -i.bak "$change" "$file" && rm "$file.bak"
  if cmp -s "$file" "$copy/before"; then
    miss "$what: nothing was changed, so nothing was tested"
  elif got="$(scripts/check-guide.sh 2>&1)"; then
    miss "$what: accepted"
  elif ! grep -qF -- "$want" <<<"$got"; then
    miss "$what: refused for another reason: $got"
  fi
  cp "$copy/before" "$file"
}

scripts/check-guide.sh >/dev/null || miss "the guide as it is: refused"

refuses "a failure left out" 'resume-from-the-heartbeat.md specializes save-progress-after-the-work.md and doesn'"'"'t say what it does about "recorded past a hole"' \
  resume-from-the-heartbeat.md '/^| recorded past a hole/d'
refuses "a failure under another name" 'say what it does about "unknown taken for no"' \
  throttled-or-spent.md 's/^| unknown taken for no/| unknown read as no/'
refuses "the whole table left out" 'say what it does about "outage taken for a refusal"' \
  throttled-or-spent.md '/^## What goes wrong/,/^## Ask first/{/^## Ask first/!d;}'
refuses "a new failure in the general pattern" 'throttled-or-spent.md specializes failures-by-kind.md and doesn'"'"'t say what it does about "wait ignored"' \
  failures-by-kind.md 's/^| unknown taken for no.*/&\
| wait ignored | rule | `nobody classifies` |/'
refuses "a test that doesn't exist" 'submit-once.md: no test "answer found"' \
  submit-once.md 's/`TestStarter_Start_AnswerLost`/`answer found`/'
refuses "no test" 'another form: | id collision' submit-once.md '/^| id collision/s/`.*`/-/'
refuses "can't happen without a reason" "another form: | id collision" submit-once.md "s/^| id collision.*/| id collision | Can't happen | - |/"
refuses "a helper as a test" 'no test "serve"' failures-by-kind.md 's/`nobody classifies`/`serve`/'
refuses "a name two tests have" '2 tests are called "any other status"' throttled-or-spent.md 's/`API in trouble`/`any other status`/'
refuses "a heading with a space behind it" 'write the heading as' save-progress-after-the-work.md 's/^## What goes wrong$/& /'
refuses "a heading in other letters" 'write the heading as' submit-once.md 's/^## What goes wrong$/## What Goes Wrong/'
refuses "a row with a space in front" 'another form:  | recorded past' save-progress-after-the-work.md 's/^| recorded past/ &/'
refuses "a relation in another place" 'right after the status' resume-from-the-heartbeat.md 's/^\(\*Valid\.\*\) \(Specializes.*\)/\1\
\2/'
refuses "a relation to a part of a page" 'right after the status' throttled-or-spent.md 's/(failures-by-kind.md) for/(failures-by-kind.md#x) for/'
refuses "a relation in other words" 'right after the status' resume-from-the-heartbeat.md 's/ Specializes / It specializes /'

sed -i.bak "s/^| recorded past a hole.*/| recorded past a hole | Can't happen: there is one step | - |/" guide/resume-from-the-heartbeat.md
got="$(scripts/check-guide.sh 2>&1)" || miss "a failure that can't happen, with the reason: refused: $got"
refuses "a failure named twice" 'names "id collision" twice' submit-once.md 's/^| id collision.*/&\
&/'
refuses "a table without failures" 'submit-once.md: What goes wrong names no failure' \
  submit-once.md '/^## What goes wrong/,/^## Ask first/{/^| [a-z]/d;}'

[[ "$misses" -eq 0 ]] || exit 1
echo "test-check-guide: ok"
