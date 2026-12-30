#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

MEMORY_DIR=$(mktemp -d "${TMPDIR:-/tmp}/memory-test.XXXXXX")
export MEMORY_DIR
trap 'rm -rf "$MEMORY_DIR"' EXIT
fail=0

check() {
	local name="$1" wanted="$2" actual="$3"
	if printf '%s\n' "$actual" | grep -Eq "$wanted"; then
		printf 'ok    %s\n' "$name"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$name" "${actual:-<nothing>}" "$wanted"
		fail=1
	fi
}

save() { ./memory-save.sh "$@" 2>&1 || true; }

printf -- '- [Old entry](reference-old.md) — kept as is' >"$MEMORY_DIR/MEMORY.md"
printf -- '---\nname: old\ndescription: where the staging dashboard lives\nmetadata:\n  type: reference\n---\n\nGrafana folder.\n' >"$MEMORY_DIR/reference-old.md"

check "a new memory is saved" '^Saved as feedback-branch-from-main.md$' \
	"$(printf 'Branch from origin/main.\n**Why:** local main is stale.\n' | save --type feedback --slug branch-from-main --description 'never author on local main' --title 'Branch from main' --hook 'local main is stale')"
check "its frontmatter carries the type" '^  type: feedback$' "$(cat "$MEMORY_DIR/feedback-branch-from-main.md")"
check "a description with a colon is quoted" '^description: "where: here"$' \
	"$(echo body | save --type user --slug colon --description 'where: here' >/dev/null; sed -n 3p "$MEMORY_DIR/user-colon.md")"
check "the index line is appended on its own line" '^- \[Branch from main\]\(feedback-branch-from-main.md\) — local main is stale$' "$(sed -n 2p "$MEMORY_DIR/MEMORY.md")"
check "an existing file is not overwritten" 'exists; pass --update' \
	"$(echo body | save --type feedback --slug branch-from-main --description x)"
check "--update replaces the index line" '^- \[Branch from main\]\(feedback-branch-from-main.md\) — now with a new hook$' \
	"$(echo new body | save --type feedback --slug branch-from-main --description x --title 'Branch from main' --hook 'now with a new hook' --update >/dev/null; grep -F 'feedback-branch-from-main' "$MEMORY_DIR/MEMORY.md")"
check "--update keeps one index line" '^1$' "$(grep -cF 'feedback-branch-from-main' "$MEMORY_DIR/MEMORY.md")"
check "--update of a missing file is refused" 'does not exist' \
	"$(echo body | save --type user --slug nobody --description x --update)"
check "an empty body is refused" 'body on stdin is empty' \
	"$(printf '  \n' | save --type user --slug empty --description x)"
check "a non-kebab slug is refused" 'must be kebab-case' \
	"$(echo body | save --type user --slug Bad_Slug --description x)"
check "--topic ranks a description match first" '^2	reference-old.md	where the staging dashboard lives$' \
	"$(./memory-save.sh --topic dashboard | head -1)"
check "--topic finds a body-only match" '^1	feedback-branch-from-main.md' "$(./memory-save.sh --topic 'new body')"

rm "$MEMORY_DIR"/*-*.md
printf -- '---\nname: x\n---\nx\n' >"$MEMORY_DIR/project_existing_style.md"
check "an underscore directory gets an underscore name" '^Saved as user_works_late.md$' \
	"$(echo body | save --type user --slug works-late --description x)"

exit "$fail"
