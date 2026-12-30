#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
prs.sh — list the open PRs that belong to the work checked out here.

Usage:
  prs.sh [--session <id|current>] [--all] [--repo <name>[,<name>...]]
         [--state open|merged|closed|all] [--author <login>] [--json]
  prs.sh --self-test

Repos scanned: every git repo directly under $PR_WORKSPACE_ROOT, or, when that
is unset, only the repo the current directory belongs to. --repo narrows the
set by directory name.

"Belongs here" means the PR's head branch has a live worktree in one of those
repos — the set the branch skill creates and prunes. That is the default
filter. --all drops it and lists every PR you authored in those repos.

--session narrows to the PRs one agent session opened, read from the ledger
pr-preflight.sh appends to on every first push of a branch ($PR_LEDGER).
"current" means this session ($PR_SESSION_ID). A branch pushed before the
ledger existed, or outside pr-preflight.sh, has no row and shows "-".

--state defaults to open. merged/all exist so a plan can show finished work
as finished; a merged PR's worktree is long pruned, so pair them with --all.

Output is TSV with a header: repo, pr, session, state, checks, review,
mergeable, age, branch, title, url, worktree.

  checks    ok | fail:<name>,... | wait:<name>,... | hold:<name>,... | none
            wait names the checks that have not concluded. hold means every
            unconcluded check is a manual approval gate listed in
            $PR_CI_APPROVAL_CONTEXTS (plus the run held behind it): nothing
            is outstanding but a human approval. $PR_CI_CONTEXT_PREFIX is
            stripped from check names.
  review    APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED | -
  mergeable MERGEABLE | CONFLICTING | UNKNOWN | -
EOF
}

ALL=false; ONLY=""; AUTHOR="@me"; JSON=false; SELFTEST=false; SESSION=""; STATE=open
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --all) ALL=true; shift ;;
        --session) SESSION="$2"; shift 2 ;;
        --state) STATE="$2"; shift 2 ;;
        --repo) ONLY="$2"; shift 2 ;;
        --author) AUTHOR="$2"; shift 2 ;;
        --json) JSON=true; shift ;;
        --self-test) SELFTEST=true; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "prs: unknown arg $1" >&2; exit 2 ;;
    esac
done

LEDGER="${PR_LEDGER:-$HOME/.agents/pr-sessions.tsv}"
CI_PREFIX="${PR_CI_CONTEXT_PREFIX:-}"
APPROVAL_JSON=$(tr ',' '\n' <<<"${PR_CI_APPROVAL_CONTEXTS:-}" | jq -R -s -c 'split("\n") | map(select(length > 0))')

workspace_repos() {
    if [[ -n "${PR_WORKSPACE_ROOT:-}" ]]; then
        local d
        for d in "$PR_WORKSPACE_ROOT"/*/; do echo "${d%/}"; done
    else
        git worktree list --porcelain 2>/dev/null | sed -n '1s/^worktree //p'
    fi
}

JQ='
def state:
  if .__typename == "CheckRun" then
    (if .status != "COMPLETED" then "RUNNING" else (.conclusion // "") end)
  else (.state // "") end;
def rollup:
  (.statusCheckRollup // []) as $c
  | ($c | map({n: ((.name // .context // "?") | ltrimstr($prefix)), s: state})) as $s
  | ($s | map(select(.s | IN("FAILURE","ERROR","TIMED_OUT","CANCELLED","STARTUP_FAILURE"))) | map(.n)) as $bad
  | ($s | map(select(.s | IN("RUNNING","PENDING","EXPECTED","QUEUED"))) | map(.n) | unique) as $wait
  | if   ($c | length) == 0   then "none"
    elif ($bad | length) > 0  then "fail:" + ($bad | join(","))
    elif ($wait | length) > 0 then
        (if ($approval | length) > 0 and ($wait | all(. as $n | $approval | any(. == $n)))
         then "hold:" else "wait:" end) + ($wait | join(","))
    else "ok" end;
def age:
  ((now - (.updatedAt | fromdateiso8601)) / 3600) as $h
  | if $h < 48 then "\($h | floor)h" else "\(($h / 24) | floor)d" end;
map(select(
    if   $sess != "" then ($sl[.headRefName] // "") == $sess
    elif $all        then true
    else ($wt[.headRefName] != null) end))
| map({ repo: $repo, pr: .number,
        session: ($sl[.headRefName] // "-"),
        state: (if   .state == "MERGED" then "merged"
                   elif .state == "CLOSED" then "closed"
                   elif .isDraft           then "draft"
                   else "ready" end),
        checks: rollup, review: (if (.reviewDecision // "") == "" then "-" else .reviewDecision end),
        mergeable: (if (.mergeable // "") == "" then "-" else .mergeable end), age: age,
        branch: .headRefName, title: .title, url: .url,
        worktree: ($wt[.headRefName] // "-") })'

run_jq() {
    local prefix="$1" approval="$2"
    jq -c --arg repo r --argjson wt '{}' --argjson sl '{}' --arg sess "" --argjson all true \
        --arg prefix "$prefix" --argjson approval "$approval" "$JQ"
}

if [[ "$SELFTEST" == true ]]; then
    fixture='[
 {"number":1,"title":"t","url":"u","headRefName":"b","isDraft":true,"reviewDecision":"","mergeable":"MERGEABLE","updatedAt":"2000-01-01T00:00:00Z",
  "statusCheckRollup":[{"__typename":"CheckRun","name":"deploy","status":"IN_PROGRESS","conclusion":""},
                       {"__typename":"StatusContext","context":"ci/x: deploy/approval","state":"PENDING"},
                       {"__typename":"StatusContext","context":"ci/x: test","state":"SUCCESS"}]},
 {"number":2,"title":"t","url":"u","headRefName":"b","isDraft":true,"reviewDecision":"","mergeable":"MERGEABLE","updatedAt":"2000-01-01T00:00:00Z",
  "statusCheckRollup":[{"__typename":"StatusContext","context":"ci/x: test","state":"FAILURE"},
                       {"__typename":"CheckRun","name":"deploy","status":"IN_PROGRESS","conclusion":""}]},
 {"number":3,"title":"t","url":"u","headRefName":"b","isDraft":true,"reviewDecision":"","mergeable":"MERGEABLE","updatedAt":"2000-01-01T00:00:00Z",
  "statusCheckRollup":[{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"},
                       {"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"SKIPPED"}]},
 {"number":4,"title":"t","url":"u","headRefName":"b","isDraft":true,"reviewDecision":"","mergeable":"MERGEABLE","updatedAt":"2000-01-01T00:00:00Z",
  "statusCheckRollup":[]},
 {"number":5,"title":"t","url":"u","headRefName":"b","isDraft":true,"reviewDecision":"","mergeable":"MERGEABLE","updatedAt":"2000-01-01T00:00:00Z",
  "statusCheckRollup":[{"__typename":"CheckRun","name":"deploy","status":"IN_PROGRESS","conclusion":""},
                       {"__typename":"StatusContext","context":"ci/x: test","state":"PENDING"}]}
]'
    expect() {
        [[ "$2" == "$3" ]] || { printf 'prs self-test FAILED: %s\nwant:\n%s\ngot:\n%s\n' "$1" "$2" "$3" >&2; exit 1; }
    }
    expect "approval gates configured" \
        $'hold:deploy,deploy/approval\nfail:test\nok\nnone\nwait:deploy,test' \
        "$(run_jq "ci/x: " '["deploy","deploy/approval"]' <<<"$fixture" | jq -r '.[].checks')"
    expect "no approval gates configured" \
        $'wait:deploy,deploy/approval\nfail:test\nok\nnone\nwait:deploy,test' \
        "$(run_jq "ci/x: " '[]' <<<"$fixture" | jq -r '.[].checks')"
    expect "no prefix configured" \
        "wait:ci/x: deploy/approval,deploy" \
        "$(run_jq "" '[]' <<<"$fixture" | jq -r '.[0].checks')"
    expect "empty review/mergeable rendered as -" "- -" \
        "$(run_jq "" '[]' <<< '[{"number":1,"title":"t","url":"u","headRefName":"b","isDraft":false,"reviewDecision":"","mergeable":"","updatedAt":"2000-01-01T00:00:00Z","statusCheckRollup":[]}]' | jq -r '.[] | .review + " " + .mergeable')"
    echo "prs self-test ok"
    exit 0
fi

gh auth status >/dev/null 2>&1 || { echo "prs: gh not authenticated" >&2; exit 1; }

if [[ "$SESSION" == "current" ]]; then
    SESSION="${PR_SESSION_ID:-${AGENT_SESSION_ID:-}}"
    [[ -n "$SESSION" ]] || { echo "prs: --session current, but no session id is set (PR_SESSION_ID)" >&2; exit 1; }
fi
if [[ -n "$SESSION" && ! -s "$LEDGER" ]]; then
    echo "prs: no session ledger at $LEDGER — nothing has been pushed through pr-preflight.sh yet" >&2
    exit 1
fi

TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT

worktrees_for() {
    local r="$1" def
    def=$(git -C "$r" symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || def=""
    def="${def#origin/}"; def="${def:-main}"
    git -C "$r" worktree list --porcelain 2>/dev/null | awk -v def="$def" '
        /^worktree /   { p = substr($0, 10) }
        /^branch refs\/heads\// { b = substr($0, 19); if (b != def) print b "\t" p }'
}

sessions_for() {
    [[ -s "$LEDGER" ]] || { echo '{}'; return; }
    awk -F'\t' -v slug="$1" '$3 == slug && !seen[$4]++ { print $4 "\t" $2 }' "$LEDGER" \
    | jq -R -n '[inputs | split("\t") | {(.[0]): .[1]}] | add // {}'
}

while IFS= read -r d; do
    [[ -n "$d" ]] || continue
    name=$(basename "$d")
    [[ -n "$ONLY" ]] && [[ ",$ONLY," != *",$name,"* ]] && continue
    git -C "$d" rev-parse --git-dir >/dev/null 2>&1 || continue
    slug=$(git -C "$d" remote get-url origin 2>/dev/null | sed -E 's#(git@[^:]+:|https://[^/]+/)##; s#\.git$##') || continue
    [[ -n "$slug" ]] || continue

    wt=$(worktrees_for "$d" | jq -R -n '[inputs | split("\t") | {(.[0]): .[1]}] | add // {}')
    sl=$(sessions_for "$slug")

    if [[ -n "$SESSION" ]]; then
        jq -e --arg s "$SESSION" 'to_entries | any(.value == $s)' <<<"$sl" >/dev/null || continue
    elif [[ "$ALL" == false && "$wt" == "{}" ]]; then
        continue
    fi

    (
        gh pr list -R "$slug" --author "$AUTHOR" --state "$STATE" --limit 100 \
           --json number,title,url,headRefName,isDraft,state,reviewDecision,mergeable,updatedAt,statusCheckRollup 2>/dev/null \
        | jq --arg repo "$name" --argjson wt "$wt" --argjson sl "$sl" \
             --argjson all "$ALL" --arg sess "$SESSION" \
             --arg prefix "$CI_PREFIX" --argjson approval "$APPROVAL_JSON" "$JQ" > "$TMP/$name.json"
    ) &
done < <(workspace_repos)
wait

jq -s 'add // [] | sort_by(.repo, -.pr)' "$TMP"/*.json 2>/dev/null > "$TMP/all.json" || echo '[]' > "$TMP/all.json"

if [[ "$JSON" == true ]]; then
    cat "$TMP/all.json"
    exit 0
fi

{ printf 'repo\tpr\tsession\tstate\tchecks\treview\tmergeable\tage\tbranch\ttitle\turl\tworktree\n'
  jq -r '.[] | [.repo, "#\(.pr)", (.session | .[0:8]), .state, .checks, .review, .mergeable, .age,
                .branch, .title, .url, .worktree] | @tsv' "$TMP/all.json"
} | column -t -s $'\t'

printf '\n%s PR(s)\n' "$(jq 'length' "$TMP/all.json")"
