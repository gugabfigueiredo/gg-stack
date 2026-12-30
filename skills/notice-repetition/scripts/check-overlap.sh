#!/usr/bin/env bash
# check-overlap.sh — detect overlap with existing artifacts in the target repo.
#
# stdin:  ONE classified + host-discovered cluster
# stdout: same object plus
#         {overlap: {has_overlap, overlap_target?, similarity?, extension_kind?, needs_review?}}
#
# For kind=script:  grep existing executable names + comment headers under
#                   <repo>/<bin_path>.
# For kind=skill:   grep frontmatter name+description across <repo>/<skills_path>
#                   AND the agents' own skill folders (~/.agents/skills plus
#                   each adapter's skill-dirs.sh).
#
# Plus: `gh issue list --repo <remote> --label "Skill idea"` if labelled
# issues exist (best-effort).
#
# Thresholds:
#   sim > 0.7  → extend-existing
#   0.4-0.7    → needs_review (skill will issue ONE batched LLM call)
#   < 0.4      → no overlap → new-*
set -euo pipefail

cluster=$(cat)
target_repo=$(printf '%s' "$cluster" | jq -r '.target_repo // ""')
repo_path=$(printf '%s' "$cluster" | jq -r '.repo_path // ""')
kind=$(printf '%s' "$cluster" | jq -r '.kind')
suggested=$(printf '%s' "$cluster" | jq -r '.suggested_name')
pattern=$(printf '%s' "$cluster" | jq -r '.pattern')
bin_path=$(printf '%s' "$cluster" | jq -r '.conventions.bin_path // ""')
skills_path=$(printf '%s' "$cluster" | jq -r '.conventions.skills_path // ""')

# No target → no overlap to check
if [ -z "$target_repo" ] || [ -z "$repo_path" ]; then
  printf '%s' "$cluster" | jq -c '. + {overlap: {has_overlap: false}}'
  exit 0
fi

pattern_tokens=$(printf '%s' "$pattern" \
  | tr 'A-Z' 'a-z' \
  | tr -c 'a-z0-9' '\n' \
  | awk 'length($0) >= 3 && $0 !~ /^(bash|the|and|for|with|cmd)$/' \
  | sort -u)
token_count=$(printf '%s\n' "$pattern_tokens" | grep -c . || echo 0)

# Best match
best_target=""
best_score=0
best_kind="script"

score_text() {
  local text="$1"
  if [ -z "$text" ] || [ -z "$pattern_tokens" ] || [ "$token_count" -eq 0 ]; then
    echo 0
    return
  fi
  local doc_tokens
  doc_tokens=$(printf '%s' "$text" \
    | tr 'A-Z' 'a-z' \
    | tr -c 'a-z0-9' '\n' \
    | awk 'length($0) >= 3' \
    | sort -u)
  local hits
  hits=$(comm -12 <(printf '%s\n' "$pattern_tokens") <(printf '%s\n' "$doc_tokens") | grep -c .)
  awk -v h="$hits" -v t="$token_count" 'BEGIN { if (t>0) printf "%.4f", h/t; else printf "0" }'
}

# Script overlap: scan executables in bin_path
if [ "$kind" = "script" ] && [ -n "$bin_path" ] && [ -d "$repo_path/$bin_path" ]; then
  while IFS= read -r script; do
    [ -z "$script" ] && continue
    name=$(basename "$script")
    header=$(head -10 "$script" 2>/dev/null | grep -E '^# ' | head -5 | sed 's/^# //' || true)
    text="$name $header"
    s=$(score_text "$text")
    cmp=$(awk -v a="$s" -v b="$best_score" 'BEGIN { print (a+0 > b+0) ? "1" : "0" }')
    if [ "$cmp" = "1" ]; then
      best_score="$s"
      best_target="$bin_path/$name"
      best_kind="script"
    fi
  done < <(find "$repo_path/$bin_path" -maxdepth 1 -type f -perm -u+x 2>/dev/null)
fi

# Skill overlap: scan SKILL.md frontmatter
if [ "$kind" = "skill" ]; then
  scan_skill_dir() {
    local dir="$1"
    [ -d "$dir" ] || return 0
    while IFS= read -r skill_md; do
      [ -z "$skill_md" ] && continue
      front=$(awk '/^---$/{c++; if(c==2)exit; next} c==1' "$skill_md" 2>/dev/null)
      name_val=$(printf '%s' "$front" | awk -F: '/^name:/ {sub(/^[^:]+:[ \t]*/, ""); print; exit}')
      desc_val=$(printf '%s' "$front" | awk -F: '/^description:/ {sub(/^[^:]+:[ \t]*/, ""); print}')
      text="$name_val $desc_val"
      s=$(score_text "$text")
      cmp=$(awk -v a="$s" -v b="$best_score" 'BEGIN { print (a+0 > b+0) ? "1" : "0" }')
      if [ "$cmp" = "1" ]; then
        best_score="$s"
        best_target=$(printf '%s' "$skill_md" | sed "s|^${repo_path}/||;s|^${HOME}/||")
        best_kind="skill"
      fi
    done < <(find -L "$dir" -name 'SKILL.md' 2>/dev/null)
  }

  [ -n "$skills_path" ] && scan_skill_dir "$repo_path/$skills_path"
  scan_skill_dir "$HOME/.agents/skills"
  for skill_dirs in "$(cd "$(dirname "$0")/../agents" && pwd)"/*/skill-dirs.sh; do
    [ -x "$skill_dirs" ] || continue
    while IFS= read -r d; do scan_skill_dir "$d"; done < <("$skill_dirs")
  done
fi

# Decide verdict
verdict=$(awk -v s="$best_score" 'BEGIN {
  if (s+0 > 0.7)      print "extend"
  else if (s+0 >= 0.4) print "review"
  else                 print "none"
}')

case "$verdict" in
  extend)
    extension_kind="add-parameter"
    [ "$best_kind" = "skill" ] && extension_kind="add-section"
    printf '%s' "$cluster" | jq -c \
      --arg target "$best_target" --argjson sim "$best_score" --arg ek "$extension_kind" \
      '. + {overlap: {has_overlap: true, overlap_target: $target, similarity: $sim, extension_kind: $ek, needs_review: false}}'
    ;;
  review)
    printf '%s' "$cluster" | jq -c \
      --arg target "$best_target" --argjson sim "$best_score" \
      '. + {overlap: {has_overlap: false, overlap_target: $target, similarity: $sim, needs_review: true}}'
    ;;
  none|*)
    printf '%s' "$cluster" | jq -c \
      --argjson sim "$best_score" \
      '. + {overlap: {has_overlap: false, similarity: $sim, needs_review: false}}'
    ;;
esac
