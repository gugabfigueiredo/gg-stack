#!/usr/bin/env bash
# merge-clusters.sh — coalesce narrow clusters into parameterized supersets.
#
# stdin: JSON array of clusters from find-repetition.sh
# stdout: JSON array of merged clusters; each carries a `variants` array
#         describing the parameter surface.
#
# Grouping rule:
#   key = "<tool>|<binary>|<primary-subcommand>" where:
#     tool       = cluster.tool
#     binary     = first token after the tool prefix in the pattern
#     subcommand = second token (if present and not a flag)
#
# All clusters sharing the same key collapse into one merged cluster.
# Variants enumerate the distinct *remaining* token shapes.
set -euo pipefail

jq -c '
  def key:
    .pattern as $p
    | ($p | split(" ")) as $parts
    | .tool as $t
    | (
        if $t == "Bash" and ($parts|length) > 1 then
          # parts[0] == "bash"; parts[1] = binary
          ($parts[1] // "") as $bin
          | ($parts[2] // "") as $sub
          | if ($sub | startswith("-")) or $sub == "" then
              "Bash|" + $bin + "|"
            else
              "Bash|" + $bin + "|" + $sub
            end
        elif $t == "WebFetch" or $t == "WebSearch" then
          # parts[0] == tool; parts[1] = host
          ($parts[1] // "") as $host
          | $t + "|" + $host + "|"
        elif ($t | startswith("mcp__")) then
          $t + "||"
        else
          $t + "||"
        end
      );

  def variant:
    .pattern as $p
    | ($p | split(" ")) as $parts
    | .tool as $t
    | (
        if $t == "Bash" and ($parts|length) > 2 then
          $parts[2:] | join(" ")
        elif ($t == "WebFetch" or $t == "WebSearch") and ($parts|length) > 1 then
          $parts[1:] | join(" ")
        elif ($t | startswith("mcp__")) and ($parts|length) > 1 then
          $parts[1:] | join(" ")
        else
          ""
        end
      );

  map(. + {_key: key, _variant: variant})
  | group_by(._key)
  | map({
      pattern: (.[0]._key | sub("\\|$"; "") | sub("\\|"; " ")),
      tool: .[0].tool,
      group_key: .[0]._key,
      count: ([.[].count] | add),
      sessions: ([.[].sessions] | add),
      first_seen: ([.[].first_seen] | min),
      last_seen: ([.[].last_seen] | max),
      samples: ([.[].samples] | flatten | unique | .[0:5]),
      variants: ([.[] | {pattern, variant: ._variant, count}] | unique_by(.variant))
    })
  | sort_by(-.count)
'
