#!/usr/bin/env bash
# classify-cluster.sh — decide kind (script vs skill) deterministically.
#
# stdin: ONE merged cluster (JSON object)
# stdout: same object plus {kind, parameterized, suggested_name}
#
# Rules (no LLM):
#   * Single tool, single normalized arg pattern → kind: script.
#   * Single tool, multiple variants (>=2)        → kind: script, parameterized: true.
#   * variants count >=4 OR tool ~ Skill territory (MCP composing multiple
#     domains via prompt+code)                    → kind: skill.
#
# suggested_name slugifies the pattern: strip non-alnum, kebab-case, truncate
# to 4 tokens.
set -euo pipefail

jq -c '
  def slug:
    . | ascii_downcase
    | gsub("[^a-z0-9 ]"; " ")
    | gsub(" +"; " ")
    | sub("^ "; "") | sub(" $"; "")
    | split(" ") | .[0:4] | join("-")
    | if length == 0 then "unnamed-cluster" else . end;

  . as $c
  | ($c.variants | length) as $vcount
  | (
      if $vcount >= 4 then
        {kind: "skill", parameterized: true}
      elif $vcount >= 2 then
        {kind: "script", parameterized: true}
      else
        {kind: "script", parameterized: false}
      end
    ) as $kc
  | $c + $kc + {suggested_name: ($c.pattern | slug)}
'
