#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/check-names.sh [message-file | --push]

Fails when a file of this repo, its path, what is staged, or a commit that no
remote has yet (message, author, paths, added lines) holds a private name: a company, a product, a
customer, a system it works with. With a file, checks only the commit message in
it. With --push, reads what git tells a pre-push hook and checks those branches
and tags: every commit the branch being pushed to doesn't have. Not found: text in
UTF-16, a letter like ü in Latin-1 or written as two signs, and a
name of two words whose halves different commits added.

The names are in a file outside the repo, one Perl regular expression a line,
matched without regard to case. Spaces around it don't count.
Write the gap in a name as a space: it is then also found over two lines. One with six letters or more is also found inside
a longer word; a shorter one only where no other letter touches it.

.githooks runs this before a commit, on its message and before a push. Turn that
on in a new clone: git config core.hooksPath .githooks

GG_STACK_PRIVATE_NAMES  the file with the names (default ~/.config/gg-stack/private-names)
EOF
  exit 2
}

push=""
[[ "${1-}" != --push ]] || { push=1; shift; }
[[ -z "${2-}" && "${1-}" != -* && ( -z "$push" || -z "${1-}" ) ]] || usage
# WHY: in the C locale grep doesn't match the two cases of a letter like ü. https://www.gnu.org/software/grep/manual/grep.html#Environment-Variables
export LC_ALL=C.UTF-8

message="${1-}"
if [[ -n "$message" ]]; then
  [[ -r "$message" ]] || { echo "check-names: can't read $message" >&2; exit 1; }
  message="$(realpath "$message")"
fi
names="${GG_STACK_PRIVATE_NAMES:-$HOME/.config/gg-stack/private-names}"
cd "$(dirname "$0")/../.."

if [[ ! -s "$names" ]]; then
  echo "check-names: $names is missing or empty; list the private names there" >&2
  exit 1
fi

pattern="" spaced=""
# WHY: a name of two words can be broken over two lines of a comment or a quote, with its mark in between.
export GAP='\s/#>*;|!\-\\'
while IFS= read -r name || [[ -n "$name" ]]; do
  name="$(sed -E 's/^[[:space:]]+|[[:space:]]+$//g' <<<"$name")"
  [[ -n "$name" ]] || continue
  if [[ "$name" =~ \\[1-9\<\>] ]]; then
    echo "check-names: $names uses \\<, \\> or \\1, which don't work here; write the name without them" >&2
    exit 1
  fi
  shortest="$(sed -E 's/\([^()]*\)\?|\[[^]]*\]|.\?|[^[:alpha:]|]//g' <<<"$name" | tr '|' '\n' | awk 'NR == 1 || length < n { n = length } END { print n }')"
  if [[ "$shortest" -ge 6 ]]; then name="(?:$name)"; else name="(?<![[:alpha:]])(?:$name)(?![[:alpha:]])"; fi
  pattern+="${pattern:+|}$name"
  apart="$(perl -pe 's{\[(?!\^)((?:[^\]]| |\[:space:\])*?(?: |\\s|\[:space:\])(?:\[:space:\]|[^\]])*)\]([+*?]?)|(?:\\[sh]|\\ | )+[+*?]?}{defined $1 ? "[$ENV{GAP}$1]" . (($2 || "+") =~ tr/?/*/r) : "[$ENV{GAP}]+"}ge unless /\[\^/' <<<"$name")"
  [[ "$apart" == "$name" ]] || spaced+="${spaced:+|}$apart"
done <"$names"

status=0
grep -qiP -e "$pattern${spaced:+|$spaced}" <<<"" || status=$?
if [[ "$status" -ne 1 ]]; then
  echo "check-names: a line of $names isn't a usable regular expression, or matches everything" >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
found=0

look() {
  local status=0
  "$@" >"$tmp/hits" 2>"$tmp/errors" || status=$?
  if [[ -s "$tmp/hits" ]]; then found=1; cat "$tmp/hits" >&2; fi
  if [[ -s "$tmp/errors" ]]; then
    cat "$tmp/errors" >&2
    echo "check-names: not everything could be read, so nothing is called clean" >&2
    exit 1
  fi
}
refuse() { echo "check-names: private names; see What stays out in go/STYLE.md" >&2; exit 1; }

search() {
  look grep -naiP -e "$pattern" "$1"
  [[ -z "$spaced" ]] || look grep -zoaiP -e "$spaced" "$1"
}

if [[ -n "$message" ]]; then
  search "$message"
  [[ "$found" -eq 0 ]] || refuse
  exit 0
fi

git ls-files --cached --others --exclude-standard -z >"$tmp/files"
: >"$tmp/links"
while IFS= read -r -d '' file; do
  if [[ -L "$file" ]]; then readlink -- "$file" >>"$tmp/links"
  elif [[ -f "$file" ]]; then printf '%s\0' "$file"; fi
done <"$tmp/files" >"$tmp/list"
look xargs -0 grep -niHP -e "$pattern" -- <"$tmp/list"
[[ -z "$spaced" ]] || look xargs -0 grep -zliP -e "$spaced" -- <"$tmp/list"
search "$tmp/links"
tr '\0' '\n' <"$tmp/files" >"$tmp/text"
search "$tmp/text"

history() {
  git -c log.showRoot=true -c core.quotePath=false log --no-color --no-textconv --no-ext-diff --no-renames "$@" >>"$tmp/log" && return
  echo "check-names: the history can't be read, so nothing is called clean" >&2
  exit 1
}
added() { sed -nE 's/^ *\+[ +]*//p' "$1" >"$tmp/text"; search "$tmp/text"; }
commits() {
  : >"$tmp/log"
  history --format='%h %an %ae %cn %ce %B' "$@"
  history -m --name-only --format= "$@"
  search "$tmp/log"
  : >"$tmp/log"
  history -p -m --text --format= "$@"
  added "$tmp/log"
}

git -c core.quotePath=false diff --cached --no-color --no-textconv --no-ext-diff --text >"$tmp/log"
added "$tmp/log"

if [[ -z "$push" ]]; then
  if git rev-parse -q --verify HEAD >/dev/null; then commits HEAD --not --remotes; fi
else
  while read -r ref sha to there; do
    [[ "$sha" == *[!0]* ]] || continue
    printf '%s\n' "$ref" "$to" >"$tmp/log"
    while [[ "$(git cat-file -t "$sha")" == tag ]]; do
      git cat-file -p "$sha" >>"$tmp/log"
      sha="$(git cat-file -p "$sha" | sed -n '1s/^object //p')"
    done
    search "$tmp/log"
    if [[ "$(git cat-file -t "$sha")" != commit ]]; then
      echo "check-names: $ref isn't on a commit, so it can't be checked; tag a commit instead" >&2
      exit 1
    fi
    known=()
    # WHY: what a remote-tracking branch holds may come from another place than the one pushed to. https://git-scm.com/docs/githooks#_pre_push
    if [[ "$there" == *[!0]* ]] && git cat-file -e "$there^{commit}" 2>/dev/null; then known=(--not "$there"); fi
    commits "$sha" ${known[@]+"${known[@]}"}
  done
fi
[[ "$found" -eq 0 ]] || refuse
echo "check-names: ok"
