#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: memory-save.sh --topic <word>...
       memory-save.sh --type <feedback|project|reference|user> --slug <kebab-slug>
                      --description <line> [--title <index title>] [--hook <index hook>]
                      [--update] < body

--topic ranks the existing memories that mention any of the words (file name
and description count double), so a duplicate is found before writing.

Otherwise writes <type><sep><slug>.md with frontmatter and the body read from
stdin, and adds its MEMORY.md index line (or replaces it on --update when
--title or --hook is given). <sep> follows the directory's existing files.
A new file refuses to overwrite one that exists; --update refuses a missing one.
The directory is the memory-load skill's memory-dir.sh (honours MEMORY_DIR).
USAGE
	exit 2
}

here="$(cd "$(dirname "$0")" && pwd)"
dir=$("$here/../../memory-load/scripts/memory-dir.sh") || { echo "memory-save: create the memory directory first (confirm the path with the user)" >&2; exit 1; }
index="$dir/MEMORY.md"

topic() {
	[ "$#" -gt 0 ] || usage
	for f in "$dir"/*.md; do
		[ "$(basename "$f")" = MEMORY.md ] && continue
		desc=$(sed -n 's/^description: *//p' "$f" | head -1)
		score=0
		for w in "$@"; do
			if printf '%s %s\n' "$(basename "$f" .md)" "$desc" | grep -qiF -- "$w"; then
				score=$((score + 2))
			elif grep -qiF -- "$w" "$f"; then
				score=$((score + 1))
			fi
		done
		[ "$score" -gt 0 ] && printf '%d\t%s\t%s\n' "$score" "$(basename "$f")" "$desc"
	done | sort -t$'\t' -k1,1nr -k2,2 | head -10
	return 0
}

[ "${1:-}" = "--topic" ] && { shift; topic "$@"; exit 0; }

type="" slug="" description="" title="" hook="" update=0
while [ "$#" -gt 0 ]; do
	case "$1" in
	--type) type="${2:-}"; shift 2 ;;
	--slug) slug="${2:-}"; shift 2 ;;
	--description) description="${2:-}"; shift 2 ;;
	--title) title="${2:-}"; shift 2 ;;
	--hook) hook="${2:-}"; shift 2 ;;
	--update) update=1; shift ;;
	*) usage ;;
	esac
done
case "$type" in feedback | project | reference | user) ;; *) echo "memory-save: --type must be feedback, project, reference or user" >&2; exit 2 ;; esac
printf '%s' "$slug" | grep -Eq '^[a-z0-9]+(-[a-z0-9]+)*$' || { echo "memory-save: --slug must be kebab-case" >&2; exit 2; }
[ -n "$description" ] || { echo "memory-save: --description is required" >&2; exit 2; }

sep=-
if ls "$dir" | grep -Eq '^(feedback|project|reference|user)_' && ! ls "$dir" | grep -Eq '^(feedback|project|reference|user)-'; then
	sep=_
fi
name="$type$sep$( [ "$sep" = _ ] && printf '%s' "$slug" | tr - _ || printf '%s' "$slug")"
file="$name.md"
path="$dir/$file"

if [ "$update" -eq 1 ]; then
	[ -f "$path" ] || { echo "memory-save: $file does not exist; drop --update to create it" >&2; exit 1; }
else
	[ ! -f "$path" ] || { echo "memory-save: $file exists; pass --update to replace it" >&2; exit 1; }
fi

body=$(cat)
[ -n "$(printf '%s' "$body" | tr -d '[:space:]')" ] || { echo "memory-save: the body on stdin is empty" >&2; exit 2; }

printf -- '---\nname: %s\ndescription: %s\nmetadata:\n  type: %s\n---\n\n%s\n' "$slug" "$(printf '%s' "$description" | jq -Rs .)" "$type" "$body" >"$path"

line="- [${title:-$file}]($file)${hook:+ — $hook}"
touch "$index"
if grep -qF "]($file)" "$index"; then
	if [ -n "$title$hook" ]; then
		tmp=$(mktemp "$index.XXXXXX")
		awk -v f="]($file)" -v l="$line" 'index($0, f) { print l; next } { print }' "$index" >"$tmp" && mv "$tmp" "$index"
	fi
else
	[ -z "$(tail -c1 "$index")" ] || echo >>"$index"
	printf '%s\n' "$line" >>"$index"
fi

echo "Saved as $file"
