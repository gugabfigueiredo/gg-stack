#!/usr/bin/env bash
# discover-target-host.sh — pick the best host repo for a classified cluster.
#
# stdin:  ONE classified cluster (JSON object) from classify-cluster.sh
# stdout: same object plus
#         {target_repo, repo_path, target_artifact_path, host_affinity,
#          host_candidates: [{repo, score, top_keywords}, ...],
#          conventions: {entry_helpers, naming_pattern, packaging?, install_via?, skills_path?, bin_path?}}
#
# Affinity:
#   For each repo R under $NOTICE_REPETITION_ROOT/* that
#   contains a `.git`, read its CLAUDE.md, AGENTS.md and README.md. Tokenize. Score is
#   #(pattern_tokens ∩ doc_tokens) / #(pattern_tokens).
#
# Conventions detection:
#   bin_path:    presence of bin/ with executable files
#   skills_path: presence of skills/, .claude/skills/, or commands/
#   packaging:   agr.toml / mise.toml / package.json
#
# Threshold: max affinity < 0.2 → target_repo = null → host_tbd.
set -euo pipefail

MONOREPO_ROOT="${NOTICE_REPETITION_ROOT:-}"

cluster=$(cat)
pattern=$(printf '%s' "$cluster" | jq -r '.pattern')

# Tokenize pattern: split on non-alnum, lowercase, drop tokens < 3 chars and
# generic glue.
pattern_tokens=$(printf '%s' "$pattern" \
  | tr 'A-Z' 'a-z' \
  | tr -c 'a-z0-9' '\n' \
  | awk 'length($0) >= 3 && $0 !~ /^(bash|the|and|for|with|cmd)$/' \
  | sort -u)

if [ -z "$pattern_tokens" ]; then
  printf '%s' "$cluster" | jq -c '. + {
    target_repo: null, repo_path: null, target_artifact_path: null,
    host_affinity: 0, host_candidates: [], conventions: {}
  }'
  exit 0
fi

token_count=$(printf '%s\n' "$pattern_tokens" | wc -l | tr -d ' ')

# Iterate candidate repos
declare -a candidates_json=()

if [ -d "$MONOREPO_ROOT" ]; then
  while IFS= read -r repo_dir; do
    repo_name=$(basename "$repo_dir")
    docs=""
    for doc in "$repo_dir/CLAUDE.md" "$repo_dir/AGENTS.md" "$repo_dir/README.md"; do
      [ -r "$doc" ] && docs="$docs $(cat "$doc")"
    done
    if [ -z "$docs" ]; then continue; fi

    # Tokenize docs
    doc_tokens=$(printf '%s' "$docs" \
      | tr 'A-Z' 'a-z' \
      | tr -c 'a-z0-9' '\n' \
      | awk 'length($0) >= 3' \
      | sort -u)

    # Intersect
    intersect=$(comm -12 <(printf '%s\n' "$pattern_tokens") <(printf '%s\n' "$doc_tokens"))
    if [ -z "$intersect" ]; then
      hits=0
      top_keywords="[]"
    else
      hits=$(printf '%s\n' "$intersect" | wc -l | tr -d ' ')
      top_keywords=$(printf '%s\n' "$intersect" | head -5 | jq -R -s 'split("\n") | map(select(length>0))')
    fi
    score=$(awk -v h="$hits" -v t="$token_count" 'BEGIN { if (t > 0) printf "%.4f", h/t; else printf "0" }')

    cand=$(jq -nc --arg repo "$repo_name" --argjson score "$score" --argjson kw "$top_keywords" \
      '{repo: $repo, score: $score, top_keywords: $kw}')
    candidates_json+=("$cand")
  done < <(find "$MONOREPO_ROOT" -mindepth 1 -maxdepth 1 -type d -exec test -d {}/.git \; -print 2>/dev/null)
fi

# Pick top
candidates=$(printf '%s\n' "${candidates_json[@]:-}" | jq -s 'sort_by(-.score)')
top_repo=$(printf '%s' "$candidates" | jq -r '.[0].repo // ""')
top_score=$(printf '%s' "$candidates" | jq -r '.[0].score // 0')

# Threshold gate
needs_host=$(awk -v s="$top_score" 'BEGIN { print (s+0 < 0.2) ? "1" : "0" }')

if [ "$needs_host" = "1" ] || [ -z "$top_repo" ]; then
  printf '%s' "$cluster" | jq -c --argjson cands "$candidates" --argjson aff "$top_score" '. + {
    target_repo: null, repo_path: null, target_artifact_path: null,
    host_affinity: $aff, host_candidates: $cands, conventions: {}
  }'
  exit 0
fi

repo_path="$MONOREPO_ROOT/$top_repo"

# Convention detection
bin_path=""
[ -d "$repo_path/bin" ] && [ -n "$(find "$repo_path/bin" -maxdepth 1 -type f -perm -u+x 2>/dev/null)" ] && bin_path="bin"

skills_path=""
if   [ -d "$repo_path/skills" ];           then skills_path="skills"
elif [ -d "$repo_path/.claude/skills" ];   then skills_path=".claude/skills"
elif [ -d "$repo_path/commands" ];         then skills_path="commands"
fi

packaging=""
if   [ -f "$repo_path/agr.toml" ];      then packaging="agr"
elif [ -f "$repo_path/mise.toml" ];     then packaging="mise"
elif [ -f "$repo_path/package.json" ];  then packaging="npm"
fi

# Entry helpers: list executables in bin/ (up to 5 names)
entry_helpers=$(
  if [ -n "$bin_path" ]; then
    find "$repo_path/$bin_path" -maxdepth 1 -type f -perm -u+x 2>/dev/null \
      | sed 's|.*/||' | head -5 | jq -R -s 'split("\n") | map(select(length>0))'
  else
    echo "[]"
  fi
)

# Determine target_artifact_path based on kind
kind=$(printf '%s' "$cluster" | jq -r '.kind')
suggested=$(printf '%s' "$cluster" | jq -r '.suggested_name')

if [ "$kind" = "script" ]; then
  if [ -n "$bin_path" ]; then
    artifact="$bin_path/$suggested"
  else
    artifact="scripts/$suggested"
  fi
else
  if [ -n "$skills_path" ]; then
    artifact="$skills_path/$suggested/SKILL.md"
  else
    artifact="skills/$suggested/SKILL.md"
  fi
fi

printf '%s' "$cluster" | jq -c \
  --arg repo "$top_repo" \
  --arg path "$repo_path" \
  --arg artifact "$artifact" \
  --argjson aff "$top_score" \
  --argjson cands "$candidates" \
  --arg bin_path "$bin_path" \
  --arg skills_path "$skills_path" \
  --arg packaging "$packaging" \
  --argjson helpers "$entry_helpers" \
  '. + {
     target_repo: $repo,
     repo_path: $path,
     target_artifact_path: $artifact,
     host_affinity: $aff,
     host_candidates: $cands,
     conventions: {
       bin_path: (if $bin_path == "" then null else $bin_path end),
       skills_path: (if $skills_path == "" then null else $skills_path end),
       packaging: (if $packaging == "" then null else $packaging end),
       entry_helpers: $helpers
     }
   }'
