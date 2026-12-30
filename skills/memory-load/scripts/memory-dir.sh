#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: memory-dir.sh [--list]

Prints the memory directory for the current project: $MEMORY_DIR when set,
else $MEMORY_PROJECTS_DIR/<project path with every non-alphanumeric
character replaced by "-">/memory, where the project path is $MEMORY_PROJECT
or the current directory. --list also prints the MEMORY.md index.
Exits 1 when the directory does not exist.
USAGE
	exit 2
}

list=0
case "${1:-}" in
"") ;;
--list) list=1 ;;
*) usage ;;
esac

if [ -n "${MEMORY_DIR:-}" ]; then
	dir="$MEMORY_DIR"
else
	project="${MEMORY_PROJECT:-$PWD}"
	if [ -z "${MEMORY_PROJECT:-}" ] &&
		common=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) &&
		[ "$common" != "$(git rev-parse --path-format=absolute --git-dir)" ]; then
		main_checkout=$(dirname "$common")
		prefix=$(git rev-parse --show-prefix)
		project="$main_checkout${prefix:+/${prefix%/}}"
	fi
	dir="${MEMORY_PROJECTS_DIR:-${AGENT_PROJECTS_DIR:-$HOME/.agents/projects}}/$(printf '%s' "$project" | sed 's/[^A-Za-z0-9]/-/g')/memory"
fi

echo "$dir"
[ -d "$dir" ] || { echo "memory-dir: $dir does not exist" >&2; exit 1; }
[ "$list" -eq 0 ] || { [ ! -f "$dir/MEMORY.md" ] || cat "$dir/MEMORY.md"; }
