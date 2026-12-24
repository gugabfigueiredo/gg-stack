#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/check-names.sh [message-file]

Fails when a file of this repo, its path, or a commit that isn't pushed yet (its
message, or a line it adds) holds a private name: a company, a product, a
customer, a system it works with. With a file, checks only the commit message in
it. The names are in a file outside the repo, one extended regular expression a
line, matched as whole words without regard to case.

.githooks runs this before a commit, on its message and before a push. Turn that
on in a new clone: git config core.hooksPath .githooks

GG_STACK_PRIVATE_NAMES  the file with the names (default ~/.config/gg-stack/private-names)
EOF
  exit 2
}

[[ -z "${2-}" && "${1-}" != -* ]] || usage

message="${1:+$(realpath "$1")}"
names="${GG_STACK_PRIVATE_NAMES:-$HOME/.config/gg-stack/private-names}"
cd "$(dirname "$0")/../.."

if [[ ! -s "$names" ]]; then
  echo "check-names: $names is missing or empty; list the private names there" >&2
  exit 1
fi

refuse() { echo "check-names: private names; see What stays out in go/STYLE.md" >&2; exit 1; }

if [[ -n "$message" ]]; then
  if grep -niwE -f "$names" "$message" >&2; then refuse; fi
  exit 0
fi

found=0
files() { git ls-files --cached --others --exclude-standard -z; }
if files | xargs -0 grep -nIiwE -f "$names" -- >&2; then found=1; fi
if files | tr '\0' '\n' | grep -iwE -f "$names" >&2; then found=1; fi
if git rev-parse -q --verify '@{upstream}' >/dev/null; then
  if git log --format='%h %B' '@{upstream}..HEAD' | grep -iwE -f "$names" >&2; then found=1; fi
  if git log -p --format= '@{upstream}..HEAD' | grep '^+' | grep -iwE -f "$names" >&2; then found=1; fi
fi
[[ "$found" -eq 0 ]] || refuse
echo "check-names: ok"
