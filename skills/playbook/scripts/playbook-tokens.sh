#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: playbook-tokens.sh <playbook>

Prints one TSV row per form of the playbook: form, words, tokens, and tokens
against the prose form. The tokenizer used goes to stderr.

Env:
  PLAYBOOK_TOKENIZER   tokenizer.json to count with
                       (default: the first Qwen3 one in the Hugging Face cache)

Exit 0 = ok. Exit 1 = a form is missing or its frontmatter differs from the
prose form's; every miss is printed. Exit 2 = usage, or a missing tool or
tokenizer.
USAGE
	exit 2
}

[ "$#" -eq 1 ] || usage
case "$1" in -* | */* | "") usage ;; esac

skills="$(cd "$(dirname "$0")/../.." && pwd)"
prose="$skills/playbook/variants/$1/prose.md"
mermaid="$skills/playbook/variants/$1/mermaid.md"
terse="$skills/$1/SKILL.md"

frontmatter() { awk '/^---$/ { n++; next } n == 1 { print } n > 1 { exit }' "$1"; }

misses=()
miss() { misses+=("$1"); }
for form in "$prose" "$mermaid" "$terse"; do
	if [ ! -f "$form" ]; then
		miss "missing $form"
	elif [ -f "$prose" ] && [ "$(frontmatter "$form")" != "$(frontmatter "$prose")" ]; then
		miss "frontmatter differs from the prose form: $form"
	fi
done
if [ "${#misses[@]}" -gt 0 ]; then
	printf 'playbook-tokens: %s\n' "${misses[@]}" >&2
	exit 1
fi

command -v uv >/dev/null || { echo "playbook-tokens: uv not found" >&2; exit 2; }
tokenizer="${PLAYBOOK_TOKENIZER:-}"
if [ -z "$tokenizer" ]; then
	for found in "${HF_HOME:-$HOME/.cache/huggingface}"/hub/models--Qwen--Qwen3*/snapshots/*/tokenizer.json; do
		[ -f "$found" ] && tokenizer="$found" && break
	done
fi
[ -f "$tokenizer" ] || { echo "playbook-tokens: no tokenizer.json found; set PLAYBOOK_TOKENIZER" >&2; exit 2; }
echo "playbook-tokens: counting with $tokenizer" >&2

uv run -q --no-project --with 'tokenizers==0.22.1' python -I -c '
import sys
from tokenizers import Tokenizer

tokenizer = Tokenizer.from_file(sys.argv[1])
base = None
print("form", "words", "tokens", "vs prose", sep="\t")
for form, path in zip(("prose", "mermaid", "terse"), sys.argv[2:]):
    text = open(path, encoding="utf-8").read()
    tokens = len(tokenizer.encode(text, add_special_tokens=False).ids)
    base = base or tokens
    print(form, len(text.split()), tokens, f"{(tokens - base) / base:+.0%}", sep="\t")
' "$tokenizer" "$prose" "$mermaid" "$terse"
