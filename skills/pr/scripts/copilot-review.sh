#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
copilot-review.sh — request a Copilot review on a GitHub PR and wait for it, in one call.

Collapses the node-ID lookups, the GraphQL mutation and the poll loop. Prints
the review comments as `path:line` + body blocks for the caller to validate.
It does not judge the comments — that stays with the agent (the
pr-review-validate skill).

Usage:
  copilot-review.sh <pr-number> [-R <owner/repo>] [--timeout <seconds>]

--timeout defaults to 180. Copilot can review a draft PR; do not undraft first.
Exit 0 = a review newer than the previous one landed. Exit 1 = none within the
timeout, or the request failed.
EOF
}

PR=""; REPO_FLAG=(); REPO_POS=(); TIMEOUT=180
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        # WHY: `gh pr view` takes -R but `gh repo view` takes the repo positionally.
        -R) REPO_FLAG=(-R "$2"); REPO_POS=("$2"); shift 2 ;;
        --timeout) TIMEOUT="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "copilot-review: unknown flag $1" >&2; exit 2 ;;
        *) PR="$1"; shift ;;
    esac
done
[[ -n "$PR" ]] || { echo "copilot-review: need a PR number" >&2; exit 2; }

NWO=$(gh repo view ${REPO_POS[@]+"${REPO_POS[@]}"} --json nameWithOwner -q .nameWithOwner) || {
    echo "copilot-review: cannot resolve repo" >&2; exit 1; }
OWNER="${NWO%%/*}"; NAME="${NWO##*/}"

PRID=$(gh pr view "$PR" ${REPO_FLAG[@]+"${REPO_FLAG[@]}"} --json id -q .id) || {
    echo "copilot-review: PR $PR not found in $NWO" >&2; exit 1; }

BOT=$(gh api graphql -f query='{ repository(owner:"'"$OWNER"'", name:"'"$NAME"'") {
  suggestedActors(capabilities:[CAN_BE_ASSIGNED], first:50) {
    nodes { login __typename ... on Bot { id } } } } }' \
  -q '.data.repository.suggestedActors.nodes[] | select(.login=="copilot-swe-agent") | .id' 2>/dev/null || true)
[[ -n "$BOT" ]] || { echo "copilot-review: copilot-swe-agent not available on $NWO" >&2; exit 1; }

# WHY: the review is authored by copilot-pull-request-reviewer, not the copilot-swe-agent
# bot that was requested. https://docs.github.com/en/copilot/using-github-copilot/code-review/using-copilot-code-review
latest_review() {
    gh pr view "$PR" ${REPO_FLAG[@]+"${REPO_FLAG[@]}"} --json reviews \
      -q '([.reviews[]? | select(.author.login=="copilot-pull-request-reviewer").submittedAt] | last) // ""' 2>/dev/null || true
}

# WHY: baseline before requesting — matching on author alone reports "landed" on the first
# poll of any PR Copilot ever reviewed, and prints every comment it ever carried.
export BASE
BASE=$(latest_review)

# WHY: botIds, not userIds — userIds rejects Bot node IDs ("Could not resolve to User node").
# https://docs.github.com/en/graphql/reference/input-objects#requestreviewsinput
gh api graphql -f query='mutation($pr:ID!,$bot:ID!){
  requestReviews(input:{pullRequestId:$pr, botIds:[$bot], union:true}){ clientMutationId } }' \
  -f pr="$PRID" -f bot="$BOT" >/dev/null || {
    echo "copilot-review: requestReviews mutation failed" >&2; exit 1; }
echo "requested Copilot review on $NWO PR $PR — polling up to ${TIMEOUT}s"

if [[ -n "$BASE" ]]; then
    echo "previous Copilot review: $BASE"
    HEAD_AT=$(gh pr view "$PR" ${REPO_FLAG[@]+"${REPO_FLAG[@]}"} --json commits -q '.commits | last | .committedDate' 2>/dev/null || true)
    if [[ -n "$HEAD_AT" && ! "$HEAD_AT" > "$BASE" ]]; then
        echo "note: head commit ($HEAD_AT) predates it — Copilot has already seen this code and may post nothing"
    fi
fi

elapsed=0
while (( elapsed < TIMEOUT )); do
    sleep 20; elapsed=$((elapsed + 20))
    LATEST=$(latest_review)
    [[ -n "$LATEST" && "$LATEST" > "$BASE" ]] || continue

    echo "review landed after ${elapsed}s"
    echo
    # WHY: REST comments are authored by `Copilot`, a third login besides the GraphQL
    # reviewer and the requested bot; created_at > BASE keeps only this review's.
    gh api --paginate "repos/$NWO/pulls/$PR/comments" \
      -q '.[] | select((.user.login=="Copilot" or .user.login=="copilot-pull-request-reviewer") and .created_at > env.BASE)
             | "\(.path):\(.line // .original_line)\n\(.body)\n---"'
    exit 0
done

echo "copilot-review: no review newer than '${BASE:-<none>}' within ${TIMEOUT}s" >&2
echo "copilot-review: the request is accepted and dequeued even when Copilot declines to re-review" >&2
exit 1
