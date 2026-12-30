#!/usr/bin/env bash
# session-digest.sh — SessionStart hook: orientation without spending turns.
#
# Emits the handful of facts an agent otherwise gathers with 3-5 separate git
# calls at the start of every session. Those calls cost turns; this costs a
# fixed ~200 tokens of prefix.
#
# The budget matters: prefix is re-sent every turn, so ~200 tokens over a
# 320-turn session is ~64k tokens. It only pays for itself by removing at least
# one round trip — so keep this SHORT. Local refs only, never a network fetch.
set -uo pipefail

cd "${CLAUDE_PROJECT_DIR:-$PWD}" 2>/dev/null || exit 0
git rev-parse --git-dir >/dev/null 2>&1 || exit 0   # not a repo: say nothing

BRANCH=$(git rev-parse --abbrev-ref HEAD 2>/dev/null) || exit 0
REPO=$(basename "$(git rev-parse --show-toplevel 2>/dev/null)")

# Compare against the last-fetched origin/main. Deliberately not fetching:
# a network round trip on every session start is worse than slightly stale
# counts, and the numbers are for orientation, not for gating.
AHEAD=0; BEHIND=0
if git rev-parse --verify --quiet origin/main >/dev/null 2>&1; then
    read -r BEHIND AHEAD < <(git rev-list --left-right --count origin/main...HEAD 2>/dev/null || echo "0 0")
fi

DIRTY=$(git status --porcelain --untracked-files=no 2>/dev/null | wc -l | tr -d ' ')

printf '<session-digest>\n'
printf 'repo=%s branch=%s ahead=%s behind=%s dirty=%s (vs last-fetched origin/main)\n' \
    "$REPO" "$BRANCH" "$AHEAD" "$BEHIND" "$DIRTY"

if [[ "$DIRTY" -gt 0 && "$DIRTY" -le 8 ]]; then
    printf 'modified: '
    git status --porcelain --untracked-files=no 2>/dev/null | awk '{printf "%s ", $2}'
    printf '\n'
fi

printf 'recent: '
git log --oneline -3 --no-decorate 2>/dev/null | tr '\n' ' | ' | sed 's/ | $//'
printf '\n'
TRIALS="$HOME/.agents/bin/trials"
[[ ! -x "$TRIALS" ]] || "$TRIALS" 2>/dev/null
printf '</session-digest>\n'
