#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/find-pattern.sh                  the kinds of problem, as tags
       scripts/find-pattern.sh <tag>...         the problems with any of these tags, best match first
       scripts/find-pattern.sh --show <name>    one pattern, its code and its test
       scripts/find-pattern.sh --none           no pattern fits: what to do then

Reads the tables in README.md, and STYLE.md for --none. Problems about Temporal are listed when the
module in the current directory uses its SDK, or with the tag temporal.

Exit 1 = no such tag or pattern. Exit 2 = usage.
EOF
  exit 2
}

root="$(cd "$(dirname "$0")/.." && pwd)"
self="$root/scripts/find-pattern.sh"
LONGEST_TEST=6000

rows() {
  awk -F ' *[|] *' -v section="$1" -v H="$(printf '\043')" '
    $0 ~ "^" H H " " { on = ($0 == H H " " section); next }
    on && NF > 3 && ++n > 2 { print $2 "|" $3 "|" $4 }
  ' "$root/README.md"
}

uses_temporal() {
  local mod
  mod="$(go env GOMOD 2>/dev/null)" || return 1
  [[ -f "$mod" ]] && grep -q 'go\.temporal\.io/sdk' "$mod"
}

list_tags() {
  echo "What kind of problem is it? Choose every tag that fits:"
  echo
  rows Tags | awk -F '|' '{ printf "  %-15s%s\n", $1, $2 }'
  printf '\nThen: %s <tag>...\n' "$self"
}

list_problems() {
  local tag known temporal=0 found
  known=" $(rows Tags | cut -d '|' -f 1 | tr '\n' ' ')"
  for tag in "$@"; do
    if [[ "$known" != *" $tag "* ]]; then
      echo "find-pattern: no tag \"$tag\"; the tags are:$known" >&2
      exit 1
    fi
    [[ "$tag" != temporal ]] || temporal=1
  done
  ! uses_temporal || temporal=1
  found="$(rows Problems | awk -F '|' -v asked="$*" -v temporal="$temporal" '
    BEGIN { n = split(asked, want, " ") }
    {
      score = 0
      for (i = 1; i <= n; i++) if (index(" " $2 " ", " " want[i] " ")) score++
      if (!score || (!temporal && index(" " $2 " ", " temporal "))) next
      name = $3; sub(/^.*\(guide\//, "", name); sub(/\.md\).*$/, "", name)
      printf "%d\t%d\t%s\t%s\n", score, NR, name, $1
    }' | sort -t "$(printf '\t')" -k 1,1nr -k 2,2n | awk -F '\t' '{ printf "  %s\n      %s\n", $3, $4 }')"
  if [[ -z "$found" ]]; then
    printf 'No problem has these tags. Try others: %s\nIf none is yours: %s --none\n' "$self" "$self"
    return
  fi
  printf 'Is one of these your problem? They have at least one of your tags; the best match is first.\n\n%s\n\n' "$found"
  printf 'Yes: %s --show <name>\nNo:  try other tags. If none is yours: %s --none\n' "$self" "$self"
}

print_file() {
  printf '\n%s\n```go\n' "$root/$1"
  cat "$root/$1"
  printf '```\n'
}

show() {
  local file="$root/guide/$1.md" quoted path example test related
  if [[ ! "$1" =~ ^[a-z0-9-]+$ || ! -f "$file" ]]; then
    echo "find-pattern: no pattern \"$1\"; choose a tag to see the names: $self" >&2
    exit 1
  fi
  quoted="$(sed -n 's/^\[\([^]:]*\):[0-9]*\](.*#L[0-9]*)$/\1/p' "$file" | awk '!seen[$0]++')"
  path="$(grep -v '_test\.go$' <<<"$quoted" | head -n 1 || true)"
  path="${path:-$(head -n 1 <<<"$quoted")}"
  example="$(grep 'example_test\.go$' <<<"$quoted" | tail -n 1 || true)"
  cat "$file"
  printf '\nDoes "Fits" describe your case? If not, this is not your pattern.\nIf it does, build it with the same parts. Its code:\n'
  print_file "$path"
  if [[ -n "$example" ]]; then
    printf '\nIn use, as a test:\n'
    print_file "$example"
  fi
  test="${path%.go}_test.go"
  if [[ -f "$root/$test" && -z "$example" && "$(wc -c <"$root/$test")" -le "$LONGEST_TEST" ]]; then
    printf '\nTest yours the same way. Its test:\n'
    print_file "$test"
  elif [[ -f "$root/$test" ]]; then
    printf '\nTest yours the same way. Its test: %s\n' "$root/$test"
  fi
  while read -r path; do
    printf 'See also: %s/%s\n' "$root" "$path"
  done < <(grep -v '_test\.go$' <<<"$quoted" | tail -n +2)
  related="$(grep -oE '\]\([a-z0-9-]+\.md\)' "$file" | sed 's/^](//; s/\.md)$//' | awk '!seen[$0]++' || true)"
  while read -r path; do
    [[ -z "$path" ]] || printf 'Related pattern: %s --show %s\n' "$self" "$path"
  done <<<"$related"
}

none() {
  echo "Either your change is plain: it needs no choice of pattern, architecture or failure handling. Then go on with it."
  echo "Or it is uncovered. Then raise it, like this:"
  awk -v H="$(printf '\043')" '
    $0 ~ "^" H H " " { on = ($0 == H H " When gg-stack has no answer"); next }
    on && (fences < 2 || /^- Only when you run where nobody can answer/)
    on && /^```/ { fences++ }
  ' "$root/STYLE.md"
}

case "${1-}" in
"") list_tags ;;
--none) [[ -z "${2-}" ]] || usage; none ;;
--show) [[ -n "${2-}" && -z "${3-}" ]] || usage; show "$2" ;;
-*) usage ;;
*) list_problems "$@" ;;
esac
