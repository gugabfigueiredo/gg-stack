#!/usr/bin/env bash
# draft-proposal.sh — slot-fill the framework templates into a markdown proposal.
#
# stdin:  ONE classified + host-discovered + overlap-checked cluster
# stdout: markdown proposal block (one cluster → one proposal).
#
# No LLM. Pure template substitution.
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "$0")/.." && pwd)"
REF_DIR="$SKILL_DIR/references"

cluster=$(cat)

get() { printf '%s' "$cluster" | jq -r "$1"; }
getj() { printf '%s' "$cluster" | jq -c "$1"; }

pattern=$(get '.pattern')
tool=$(get '.tool')
count=$(get '.count')
sessions=$(get '.sessions')
kind=$(get '.kind')
parameterized=$(get '.parameterized')
suggested=$(get '.suggested_name')
target_repo=$(get '.target_repo // ""')
artifact=$(get '.target_artifact_path // ""')
affinity=$(get '.host_affinity // 0')

overlap_has=$(get '.overlap.has_overlap // false')
overlap_target=$(get '.overlap.overlap_target // ""')
overlap_sim=$(get '.overlap.similarity // 0')
overlap_ext_kind=$(get '.overlap.extension_kind // ""')
overlap_review=$(get '.overlap.needs_review // false')

variants_count=$(printf '%s' "$cluster" | jq '.variants | length')

# Branch: host-tbd
if [ -z "$target_repo" ] || [ "$target_repo" = "null" ]; then
  candidates_table=$(printf '%s' "$cluster" | jq -r '.host_candidates[]? | "| `\(.repo)` | \(.score) | \(.top_keywords | join(", ")) |"')
  if [ -z "$candidates_table" ]; then
    candidates_table="| _(no candidates discovered)_ | 0 | — |"
  fi
  samples_block=$(printf '%s' "$cluster" | jq -r '.samples[]? | "- `\(. )`"' | head -3)

  cat <<EOF
## Proposal: \`$suggested\` — host TBD

- **Pattern:** \`$pattern\`
- **Tool:** \`$tool\`
- **Kind:** \`$kind\` (parameterized: $parameterized, variants: $variants_count)
- **Recurrence:** $count occurrences across $sessions sessions

**No clear target host** (top affinity $affinity < 0.2). Candidates:

| Repo | Affinity | Top keywords |
|---|---|---|
$candidates_table

**Sample invocations:**
$samples_block

**Choices:** pick a repo from above, type a different one, or skip.
EOF
  exit 0
fi

# Branch: extend-existing
if [ "$overlap_has" = "true" ]; then
  cat <<EOF
## Proposal: extend \`$overlap_target\` (in \`$target_repo\`)

- **Why:** $count recent invocations across $sessions sessions match the surface already covered by \`$overlap_target\` (similarity $overlap_sim).
- **Extension kind:** \`$overlap_ext_kind\`
- **Anchor:** \`<!-- notice-repetition: extend here -->\` (if present in target; otherwise falls back to new-$kind)

**Observed variants triggering the extension:**
$(printf '%s' "$cluster" | jq -r '.variants[]? | "- `\(.variant)` (\(.count)x)"' | head -5)

**Test plan:**
- Re-run each variant through the extended $kind.
- Existing behavior unchanged for inputs already covered.
EOF
  exit 0
fi

# Branch: needs_review (medium overlap)
if [ "$overlap_review" = "true" ]; then
  cat <<EOF
## Proposal: \`$suggested\` — needs review

- **Pattern:** \`$pattern\`
- **Kind:** \`$kind\` (parameterized: $parameterized, variants: $variants_count)
- **Target repo:** \`$target_repo\`
- **Possible overlap:** \`$overlap_target\` (similarity $overlap_sim — mid-confidence)
- **Recurrence:** $count occurrences across $sessions sessions

_LLM judgment requested at approval time — one batched call decides whether to extend or create new._
EOF
  exit 0
fi

# Branch: new artifact
helpers=$(printf '%s' "$cluster" | jq -r '.conventions.entry_helpers[]? | "- \(. )"' | head -5)
bin_path=$(get '.conventions.bin_path // "scripts"')

if [ "$kind" = "script" ]; then
  # Compose script proposal
  variants_block=$(printf '%s' "$cluster" | jq -r '.variants[]? | "- `\(.variant)` (\(.count)x)"' | head -5)
  param_note=""
  if [ "$parameterized" = "true" ]; then
    param_note="**Parameterized:** seeds \`$bin_path/$suggested.d/\` with one starter per observed variant. Script takes \`--query-name=\`/\`--template=\` to dispatch."
  fi

  cat <<EOF
## Proposal: new script \`$artifact\` in \`$target_repo\`

- **Pattern:** \`$pattern\`
- **Tool:** \`$tool\`
- **Kind:** \`$kind\` (parameterized: $parameterized)
- **Recurrence:** $count occurrences across $sessions sessions
- **Host affinity:** $affinity

$param_note

**Variants:**
$variants_block

**Helpers detected in target repo's \`$bin_path/\`:**
$helpers

**Slot-fill source:** \`references/script-template.md\`. Includes \`<!-- notice-repetition: extend here -->\` anchor.

**Sample invocations:**
$(printf '%s' "$cluster" | jq -r '.samples[]? | "- \(. )"' | head -3)
EOF
else
  # Skill proposal — uses canonical SKILL.md template
  variants_block=$(printf '%s' "$cluster" | jq -r '.variants[]? | "- `\(.variant)` (\(.count)x)"' | head -5)
  automation_strategy="**TODO: fill in** — cluster signal insufficient to declare scripted vs inferred breakdown automatically."

  cat <<EOF
## Proposal: new skill \`$artifact\` in \`$target_repo\`

- **Pattern:** \`$pattern\`
- **Tool:** \`$tool\`
- **Kind:** \`$kind\` (parameterized: $parameterized, variants: $variants_count)
- **Recurrence:** $count occurrences across $sessions sessions
- **Host affinity:** $affinity

**Slot-fill source:** \`references/skill-template.md\`. Mandatory \`## Automation Strategy\` section emitted with placeholder if cluster doesn't supply enough signal.

**Automation Strategy (draft):** $automation_strategy

**Variants (drive the parameter surface):**
$variants_block

**Sample invocations:**
$(printf '%s' "$cluster" | jq -r '.samples[]? | "- \(. )"' | head -3)
EOF
fi
