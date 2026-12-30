#!/usr/bin/env bash
# apply-proposal.sh — execute an approved proposal.
#
# stdin: ONE classified + host-discovered + overlap-checked cluster, plus an
#        optional `.proposal_kind` override (extend|new|host-tbd).
#
# Behavior driven entirely by target_repo + conventions from discovery.
# No hardcoded repos.
#
# Pure shell. No LLM.
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "$0")/.." && pwd)"
REF_DIR="$SKILL_DIR/references"

cluster=$(cat)
get() { printf '%s' "$cluster" | jq -r "$1"; }

target_repo=$(get '.target_repo // ""')
repo_path=$(get '.repo_path // ""')
artifact=$(get '.target_artifact_path // ""')
kind=$(get '.kind')
suggested=$(get '.suggested_name')
overlap_has=$(get '.overlap.has_overlap // false')
overlap_target=$(get '.overlap.overlap_target // ""')

if [ -z "$target_repo" ] || [ -z "$repo_path" ]; then
  echo "apply-proposal: host-tbd cluster — user must pick a target repo first" >&2
  exit 2
fi

cd "$repo_path"

# Are we operating on the local repo (cwd-aligned) or cross-repo?
current_dir=$(git rev-parse --show-toplevel 2>/dev/null || echo "")
same_repo=0
if [ "$current_dir" = "$repo_path" ]; then same_repo=1; fi

# Discover branch base
git fetch origin main --quiet 2>/dev/null || true
branch_name="notice-repetition/${suggested}"

git rev-parse --verify "$branch_name" >/dev/null 2>&1 && {
  echo "apply-proposal: branch $branch_name already exists; checking out" >&2
  git checkout "$branch_name"
} || {
  git checkout -b "$branch_name" origin/main
}

# Render artifact from template
target_full="$repo_path/$artifact"
mkdir -p "$(dirname "$target_full")"

render_script() {
  local out="$1"
  local script_tpl="$REF_DIR/script-template.md"
  # Extract the bash code block (first ```bash ... ``` block)
  awk '/^```bash$/{p=1; next} /^```$/{p=0} p' "$script_tpl" \
    | sed "s|<script-name>|$suggested|g" \
    | sed "s|<one-line description>|auto-proposed by notice-repetition|" \
    | sed "s|<HELPER_IMPORTS>|# helpers: $(printf '%s' "$cluster" | jq -r '.conventions.entry_helpers | join(", ")')|" \
    | sed "s|<SUBCOMMAND_HELP>|  # subcommands TBD|" \
    | sed "s|<SUBCOMMAND_DISPATCH>|echo \"$suggested: TODO — fill in dispatch\" >\&2; exit 1|" \
    > "$out"
  chmod +x "$out"
}

render_skill() {
  local out="$1"
  local skill_tpl="$REF_DIR/skill-template.md"
  awk '/^```yaml$/{p=1; next} /^```$/{p=0} p' "$skill_tpl" \
    | sed "s|<slug>|$suggested|g" \
    | sed "s|<Skill Title>|$(printf '%s' "$suggested" | tr '-' ' ' | awk '{for(i=1;i<=NF;i++) $i=toupper(substr($i,1,1)) substr($i,2)} 1')|" \
    | sed "s|<human-readable signal>|recurring \"$(get '.pattern')\" invocations|" \
    | sed "s|<One-sentence summary of what the skill does.>|auto-proposed by notice-repetition; fill in.|" \
    | sed "s|<tool1>, <tool2>, ...|$(get '.tool')|" \
    | sed "s|<author>|${NOTICE_REPETITION_AUTHOR:-<author>}|" \
    > "$out"
}

case "$kind" in
  script)
    if [ "$overlap_has" = "true" ]; then
      # Extend existing: append at the anchor marker
      anchor='<!-- notice-repetition: extend here -->'
      existing="$repo_path/$overlap_target"
      if [ ! -f "$existing" ]; then
        echo "apply-proposal: overlap target $existing missing; falling back to new-script" >&2
        render_script "$target_full"
      elif ! grep -qF "$anchor" "$existing"; then
        echo "apply-proposal: anchor missing in $existing; falling back to new-script" >&2
        render_script "$target_full"
      else
        # Append a variant stub above the anchor
        tmp=$(mktemp)
        awk -v anchor="$anchor" -v variant_count=$(get '.variants | length') '
          $0 == anchor { print "# extended by notice-repetition: " variant_count " new variants"; print ""; }
          { print }
        ' "$existing" > "$tmp" && mv "$tmp" "$existing"
        target_full="$existing"
      fi
    else
      render_script "$target_full"
    fi
    ;;
  skill)
    render_skill "$target_full"
    ;;
esac

# Stage and commit (named file only — never -A)
git add "$artifact" 2>/dev/null || git add "$overlap_target" 2>/dev/null || true
git commit -m "notice-repetition: propose $suggested" >/dev/null

# Push and draft PR for cross-repo only — same-repo commits stay local until
# the user pushes themselves (never push unless asked).
if [ "$same_repo" = "0" ]; then
  remote=$(git remote get-url origin 2>/dev/null | sed -E 's|.*github.com[:/]([^/]+/[^/.]+).*|\1|')
  echo "apply-proposal: cross-repo target. Branch ready at $branch_name in $repo_path. Open draft PR with:"
  echo "  gh pr create --repo $remote --draft --title 'notice-repetition: $suggested' --body 'Auto-proposed.'"
else
  echo "apply-proposal: local commit on $branch_name (not pushed)."
fi
