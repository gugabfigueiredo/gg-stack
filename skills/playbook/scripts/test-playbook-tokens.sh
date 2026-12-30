#!/usr/bin/env bash
set -uo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/playbook-tokens.sh"

T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/playbook/scripts" "$T/playbook/variants/demo" "$T/demo"
cp "$script" "$T/playbook/scripts/playbook-tokens.sh"
chmod +x "$T/playbook/scripts/playbook-tokens.sh"
printf '#!/bin/sh\necho counted\n' >"$T/bin/uv"
chmod +x "$T/bin/uv"
echo '{}' >"$T/tokenizer.json"
export PATH="$T/bin:$PATH" PLAYBOOK_TOKENIZER="$T/tokenizer.json"

run() {
	local code=0
	"$T/playbook/scripts/playbook-tokens.sh" "$@" 2>&1 || code=$?
	echo "exit=$code"
}
fail=0
check() {
	if printf '%s' "$3" | tr '\n' ' ' | grep -Eq "$2"; then
		echo "ok $1"
	else
		echo "FAIL $1: $3"; fail=1
	fi
}

form() { printf -- '---\nname: %s\n---\nbody\n' "$1"; }
form demo >"$T/playbook/variants/demo/prose.md"
form demo >"$T/demo/SKILL.md"
check "a missing form is named" 'missing .*mermaid\.md exit=1' "$(run demo)"
form other >"$T/playbook/variants/demo/mermaid.md"
check "a form with other frontmatter is refused" 'frontmatter differs.*mermaid\.md exit=1' "$(run demo)"
form demo >"$T/playbook/variants/demo/mermaid.md"
check "three matching forms are counted" 'counted exit=0' "$(run demo)"
check "a missing tokenizer is an error" 'no tokenizer.json found.*exit=2' "$(PLAYBOOK_TOKENIZER=$T/none run demo)"
check "no playbook name prints the usage" 'usage:.*exit=2' "$(run)"
exit "$fail"
