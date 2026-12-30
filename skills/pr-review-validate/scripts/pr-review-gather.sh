#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
pr-review-gather.sh: everything needed to judge a PR's review feedback, in one
call. Gathers; never decides and never edits.

Prints, in order: PR mergeability, the conflicting hunks (without touching the
working tree), the review comments as `path:line` blocks, the test verdict for
every package a comment cites, and a one-row-per-comment report.

Usage:
  pr-review-gather.sh <pr-number> [-C <repo-or-worktree>] [-R <owner/repo>] [--no-test]

Env:
  PR_REVIEW_TEST_CMD   command run as `<cmd> -C <repo> <pkg>` per cited package.
                       Default: the go-test skill's go-test.sh when the repo has
                       a go.mod, else none. Set it empty to disable.

Exit 0 whenever the gathering succeeded: a red test or a conflict is a finding
to report, not a failure of this script.
EOF
}

# WHY: bash 3.2 errors on "${arr[@]}" of an empty array under set -u, hence the +-form
# https://git.savannah.gnu.org/cgit/bash.git/tree/CHANGES?h=bash-4.4 (fixed in 4.4)
PR=""; REPO="."; REPO_FLAG=(); REPO_POS=(); RUN_TESTS=1
while [ -n "${1+set}" ]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        -R) REPO_FLAG=(-R "$2"); REPO_POS=("$2"); shift 2 ;;
        --no-test) RUN_TESTS=0; shift ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "pr-review: unknown flag $1" >&2; exit 2 ;;
        *) PR="$1"; shift ;;
    esac
done
[[ -n "$PR" ]] || { usage >&2; exit 2; }

SKILLS_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
TEST_CMD="${PR_REVIEW_TEST_CMD-}"
if [[ -z "${PR_REVIEW_TEST_CMD+set}" && -f "$REPO/go.mod" ]]; then
    TEST_CMD="$SKILLS_DIR/go-test/scripts/go-test.sh"
fi

g() { git -C "$REPO" "$@"; }
g rev-parse --git-dir >/dev/null 2>&1 || { echo "pr-review: $REPO is not a git repository" >&2; exit 1; }

NWO=$(cd "$REPO" && gh repo view ${REPO_POS[@]+"${REPO_POS[@]}"} --json nameWithOwner -q .nameWithOwner 2>/dev/null) || {
    echo "pr-review: cannot resolve repo (run from the repo, or pass -R owner/repo)" >&2; exit 1; }
REPO_FLAG=(-R "$NWO")

WORK=$(mktemp -d); trap 'rm -rf "$WORK"' EXIT

# WHY: mergeable is computed asynchronously and reads UNKNOWN for seconds after a push
# https://docs.github.com/en/rest/guides/using-the-rest-api-to-interact-with-your-git-database#checking-mergeability-of-pull-requests
STATE=""
for attempt in 1 2 3 4 5 6; do
    STATE=$(gh pr view "$PR" ${REPO_FLAG[@]+"${REPO_FLAG[@]}"} \
        --json mergeable,mergeStateStatus,isDraft,headRefOid,baseRefName,title 2>/dev/null) || {
        echo "pr-review: PR #$PR not found in $NWO" >&2; exit 1; }
    [[ "$(jq -r .mergeable <<<"$STATE")" == "UNKNOWN" ]] || break
    sleep 5
done

TITLE=$(jq -r .title <<<"$STATE")
BASE=$(jq -r .baseRefName <<<"$STATE")
HEAD_OID=$(jq -r .headRefOid <<<"$STATE")
MERGEABLE=$(jq -r .mergeable <<<"$STATE")

echo "## PR"
echo "$NWO#$PR — $TITLE"
printf 'base: %s · draft: %s · mergeable: %s · state: %s\n' \
    "$BASE" "$(jq -r .isDraft <<<"$STATE")" "$MERGEABLE" "$(jq -r .mergeStateStatus <<<"$STATE")"
[[ "$MERGEABLE" == "UNKNOWN" ]] && echo "note: still UNKNOWN after 6 polls — GitHub has not finished computing it; re-run before trusting the conflict section"

LOCAL_HEAD=$(g rev-parse HEAD)
if [[ "$LOCAL_HEAD" != "$HEAD_OID" ]]; then
    echo "WARNING: local HEAD ($(cut -c1-8 <<<"$LOCAL_HEAD")) != PR head ($(cut -c1-8 <<<"$HEAD_OID"))."
    echo "         Everything below describes the local checkout, not the PR. Fetch and check out the PR branch first."
fi
echo

echo "## Conflicts vs origin/$BASE"
g fetch --quiet origin "$BASE" 2>/dev/null || echo "note: could not fetch origin/$BASE — using the local ref"
# WHY: merge-tree --write-tree merges in the object store, so a dirty worktree is safe
# https://git-scm.com/docs/git-merge-tree
MT="$WORK/merge-tree"; MT_RC=0
g merge-tree --write-tree "origin/$BASE" HEAD >"$MT" 2>"$WORK/mt.err" || MT_RC=$?

if (( MT_RC > 1 )); then
    echo "merge-tree failed:"; cat "$WORK/mt.err"
elif (( MT_RC == 0 )); then
    echo "none — merges cleanly."
else
    TREE=$(head -n1 "$MT")
    grep -E '^CONFLICT' "$MT" || true
    echo
    grep -E '^CONFLICT' "$MT" \
      | sed -E 's/^CONFLICT \([^)]*\): Merge conflict in (.*)$/\1/; t
                 s/^CONFLICT \([^)]*\): ([^ ]+) .*/\1/; t
                 s/.*//' | sort -u | while read -r path; do
        [[ -n "$path" ]] || continue
        echo "### $path"
        if g cat-file -p "$TREE:$path" >"$WORK/blob" 2>/dev/null; then
            awk '/^<<<<<<< /{inh=1} inh{print} /^>>>>>>> /{inh=0; print "---"}' "$WORK/blob" | head -n 120
        else
            echo "(no merged blob — add/add, delete/modify or rename conflict; read both sides with"
            echo " git show origin/$BASE:$path and git show HEAD:$path)"
        fi
        echo
    done
fi
echo

echo "## Review summaries"
SUMMARIES="$WORK/summaries"
gh api --paginate "repos/$NWO/pulls/$PR/reviews" \
  -q '.[] | select((.body // "") != "") | "— \(.user.login) (\(.state)) \(.submitted_at)\n\(.body)\n"' >"$SUMMARIES" 2>/dev/null || true
sed -E 's/<picture>.*<\/picture>//g; s/<[^>]*>//g; s/&nbsp;/ /g' "$SUMMARIES" \
  | grep -v 'Configure MCP servers' | cat -s
echo

SEVMAP="$WORK/sevmap"
awk 'match($0, /alt="[A-Za-z]+ severity"/) {
       sev = substr($0, RSTART+5, RLENGTH-6); sub(/ severity/, "", sev)
       if (match($0, /#discussion_r[0-9]+/)) {
         id = substr($0, RSTART+13, RLENGTH-13); print id "\t" tolower(sev) } }' \
  "$SUMMARIES" >"$SEVMAP" 2>/dev/null || : >"$SEVMAP"

REC="$WORK/comments"
gh api --paginate "repos/$NWO/pulls/$PR/comments" \
  -q '.[] | select(.in_reply_to_id == null)
      | "@@REC@@\t\(.path)\t\(.line // .original_line // 0)\t\(.user.login)\t\(.id)\n\(.body)"' >"$REC" || true

if [[ ! -s "$REC" ]]; then
    echo "## Comments"; echo "none."; exit 0
fi

rank_of() {
    case "$1" in
        critical) echo "1 critical" ;; high) echo "2 high" ;;
        medium) echo "3 medium" ;; low) echo "4 low" ;;
        nit) echo "5 nit" ;; *) echo "6 unrated" ;;
    esac
}

severity_of() {
    local head; head=$(tr '[:upper:]' '[:lower:]' <<<"${1:0:160}")
    case "$head" in
        *critical*) echo "1 critical" ;;
        *"high severity"*|*"severity: high"*|*"[high]"*) echo "2 high" ;;
        *"medium severity"*|*"severity: medium"*|*"[medium]"*) echo "3 medium" ;;
        *"low severity"*|*"severity: low"*|*"[low]"*) echo "4 low" ;;
        *nitpick*|*"[nit]"*|"nit:"*) echo "5 nit" ;;
        *) echo "6 unrated" ;;
    esac
}

awk -v dir="$WORK" 'BEGIN{n=0}
  /^@@REC@@\t/{n++; f=sprintf("%s/c%03d", dir, n); hdr=sprintf("%s/h%03d", dir, n);
               sub(/^@@REC@@\t/,""); print > hdr; next}
  n>0{print > f}' "$REC"

echo "## Comments"
echo
ROWS="$WORK/rows"; : >"$ROWS"
for hdr in "$WORK"/h[0-9]*; do
    n="${hdr##*/h}"; body="$WORK/c$n"
    IFS=$'\t' read -r path line login id <"$hdr"
    [[ -f "$body" ]] || : >"$body"
    SEV=$(awk -F'\t' -v i="$id" '$1==i{print $2}' "$SEVMAP" | head -n1)
    if [[ -n "$SEV" ]]; then SEV=$(rank_of "$SEV")
    else SEV=$(severity_of "$(head -c 200 "$body" | tr '\n' ' ')"); fi
    CLAIM=$(grep -m1 -E '[^[:space:]]' "$body" | sed -E 's/^#+ *//; s/\*\*//g' | cut -c1-70)
    printf '### [%s] %s:%s — %s\n' "${SEV#* }" "$path" "$line" "$login"
    cat "$body"
    echo "---"
    echo
    printf '%s\t%s\t%s\t%s\n' "$SEV" "$path" "$line" "$CLAIM" >>"$ROWS"
done

PKGS="$WORK/pkgs"; : >"$PKGS"
: >"$WORK/verdicts"
if (( RUN_TESTS )) && [[ -z "$TEST_CMD" ]]; then
    echo "## Tests for the cited packages"
    echo
    echo "no test command (set PR_REVIEW_TEST_CMD, or run from a Go module)."
    echo
elif (( RUN_TESTS )); then
    echo "## Tests for the cited packages"
    echo
    while IFS=$'\t' read -r _ path _ _; do
        d=$(dirname "$path")
        [[ -d "$REPO/$d" ]] || continue
        ls "$REPO/$d"/*.go >/dev/null 2>&1 || continue
        echo "./$d"
    done <"$ROWS" | sort -u >"$PKGS"

    if [[ -s "$PKGS" ]]; then
        while read -r pkg; do
            if OUT=$("$TEST_CMD" -C "$REPO" "$pkg" 2>&1); then V="PASS"; else V="RED"; fi
            printf '%s\t%s\n' "$pkg" "$V" >>"$WORK/verdicts"
            echo "### $pkg — $V"
            echo "$OUT" | head -n 25
            echo
        done <"$PKGS"
    else
        echo "no Go package among the cited files."
        echo
    fi
fi

echo "## Report"
echo
echo "| sev | file:line | claim | test |"
echo "|---|---|---|---|"
while IFS=$'\t' read -r sev path line claim; do
    d="./$(dirname "$path")"
    V=$(awk -F'\t' -v p="$d" '$1==p{print $2}' "$WORK/verdicts" 2>/dev/null | head -n1)
    printf '| %s | %s:%s | %s | %s |\n' "${sev#* }" "$path" "$line" "${claim//|/\\|}" "${V:-}"
done < <(sort "$ROWS")
echo
echo "Verdict column empty = no test covers it. A PASS is not a rejection and a"
echo "RED is not yet an accepted finding — judge each claim per the pr-review-validate skill."
