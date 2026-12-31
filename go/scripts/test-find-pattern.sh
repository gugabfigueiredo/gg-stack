#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/test-find-pattern.sh

Follows every tag to every pattern, the way an agent would. Prints each miss.
EOF
  exit 2
}

[[ -z "${1-}" ]] || usage

cd "$(dirname "$0")/.."
find="$PWD/scripts/find-pattern.sh"
MOST=9
LARGEST=12000
INSTALLED=/home/somebody/.local/share/gg-stack/current/go

misses=0
check() {
  local what="$1" want="$2" got="$3"
  if ! grep -qE -- "$want" <<<"$got"; then
    echo "find-pattern: $what" >&2
    misses=$((misses + 1))
  fi
}
names() { sed -n 's/^  \([a-z]\)/\1/p' <<<"$1"; }

here="$(mktemp -d)"
trap 'rm -rf "$here"' EXIT
mkdir "$here/plain" "$here/temporal"
printf 'module plain\n\ngo 1.24\n' >"$here/plain/go.mod"
printf 'module flows\n\ngo 1.24\n\nrequire go.temporal.io/sdk v1.0.0\n' >"$here/temporal/go.mod"

reached=""
for tag in $(names "$("$find")" | awk '$1 != "temporal" { print $1 }') temporal; do
  found="$(cd "$here/temporal" && "$find" "$tag")"
  count="$(names "$found" | wc -l)"
  check "$tag lists $count problems, more than $MOST" '^yes$' "$([[ "$count" -le "$MOST" && "$count" -gt 0 ]] && echo yes)"
  reached+="$(names "$found")"$'\n'
done
for file in guide/*.md; do
  name="$(basename "$file" .md)"
  check "no tag leads to $name" "^$name\$" "$reached"
  shown="$("$find" --show "$name")" || check "--show $name fails" '^yes$' no
  check "$name is shown without its code" '^package ' "$shown"
  code="$(grep -m 1 -E '^/.*\.go$' <<<"$shown")"
  [[ ! -f "${code%.go}_test.go" ]] || check "$name is shown without its test" '^Test yours the same way' "$shown"
  size="$(wc -m <<<"${shown//"$PWD"/"$INSTALLED"}")"
  check "$name takes $size characters, more than $LARGEST" '^yes$' "$([[ "$size" -le "$LARGEST" ]] && echo yes)"
done

check "a composite doesn't lead to its parts" 'Related pattern: .* --show range-in-windows$' "$("$find" --show export-in-windows)"
check "a pattern in use is shown without its example" '^In use, as a test:' "$("$find" --show submit-once)"

plain="$(cd "$here/plain" && "$find" takes-long crash)"
check "a program without Temporal is shown its patterns" '^$' "$(grep -E 'Temporal:' <<<"$plain" || true)"
check "the best match isn't first" '^save-progress-after-the-work$' "$(names "$plain" | head -n 1)"
check "the tag temporal doesn't bring its patterns" 'Temporal:' "$(cd "$here/plain" && "$find" temporal)"
check "an unknown tag is accepted" 'no tag "slow"; the tags are: .*limit' "$("$find" slow 2>&1 || true)"
check "an unknown pattern is accepted" 'no pattern "cache"' "$("$find" --show cache 2>&1 || true)"
check "nothing says how to raise an uncovered problem" "^gg-stack doesn.t cover: " "$("$find" --none)"
check "a list doesn't say what to do when none fits" "find-pattern.sh --none$" "$plain"
check "a path is accepted as a name" 'no pattern' "$("$find" --show ../STYLE 2>&1 || true)"

check "fuzzy search misses submit-once for idempotency duplicate 504" '^submit-once ' "$(names "$(cd "$here/plain" && "$find" --search idempotency duplicate 504)" | head -n 1)"
check "identity tag fails to prefer submit-once over injected-retry" '^submit-once ' "$(names "$(cd "$here/plain" && "$find" --search retry side-effect:irreversible)" | head -n 1)"
check "identity tag fails to prefer injected-retry over submit-once" '^injected-retry ' "$(names "$(cd "$here/plain" && "$find" --search retry side-effect:safe-to-repeat)" | head -n 1)"
check "fuzzy search misses throttled-or-spent for 429 quota" '^throttled-or-spent ' "$(names "$(cd "$here/plain" && "$find" --search 429 retry-after quota)" | head -n 1)"

[[ "$misses" -eq 0 ]] || exit 1
echo "find-pattern: ok"
