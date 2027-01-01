#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
pr-preflight.sh — every deterministic step before `gh pr create`.

Gates, in order: on a feature branch / clean tree / ahead of the base /
gh authenticated / tests green / the push closes no open PR stacked on this
branch (pr-push-guard.sh). The go-test skill's style-check.sh runs on Go repos
and commit-check.sh and merge-scope-check.sh on every repo; all print WARN lines without gating.
Then pushes with an explicit upstream and
prints the material needed to write the PR title and body.

Usage:
  pr-preflight.sh [-C <repo-dir>] [--no-test] [--dry-run] [--base <branch>]

--base is the branch the PR will target; default the repo's default branch
(origin/HEAD, else main). Pass the same value the branch was cut from when
chaining a PR onto one that hasn't landed.

Tests: $PR_TEST_CMD when set; otherwise `go test ./...` in the Go module at the
root and in each one the branch touches. With neither, READY says NOT TESTED.
"Clean" counts new files too: one that was never added is missing from the PR.

On any failed gate: one-line reason, exit non-zero, nothing pushed. Test
output is filtered to failures only — a green run prints a summary, not a log.

On the first push of a branch, appends `time, session, owner/repo, branch` to
$PR_LEDGER when a session id is known ($PR_SESSION_ID).
EOF
}

REPO="."; RUN_TESTS=1; DRY_RUN=0; BASE=""
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --no-test) RUN_TESTS=0; shift ;;
        --base) BASE="$2"; shift 2 ;;
        --dry-run) DRY_RUN=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "pr: unknown arg $1" >&2; exit 2 ;;
    esac
done

LEDGER="${PR_LEDGER:-$HOME/.agents/pr-sessions.tsv}"
SESSION_ID="${PR_SESSION_ID:-${AGENT_SESSION_ID:-}}"

g() { git -C "$REPO" "$@"; }

g rev-parse --git-dir >/dev/null 2>&1 || { echo "pr: $REPO is not a git repository" >&2; exit 1; }

DEFAULT_BASE=$(g symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || DEFAULT_BASE=""
DEFAULT_BASE="${DEFAULT_BASE#origin/}"; DEFAULT_BASE="${DEFAULT_BASE:-main}"
BASE="${BASE:-$DEFAULT_BASE}"

BRANCH=$(g rev-parse --abbrev-ref HEAD)
[[ "$BRANCH" != "$BASE" && "$BRANCH" != "$DEFAULT_BASE" && "$BRANCH" != "main" && "$BRANCH" != "master" && "$BRANCH" != "HEAD" ]] || {
    echo "pr: on '$BRANCH' — create a feature branch first (the branch skill)" >&2; exit 1; }

LEFT=$(g status --short --untracked-files=normal)
if [[ -n "$LEFT" ]]; then
    echo "pr: not everything is committed — commit it, stash it, or ignore what isn't meant for the PR:" >&2
    echo "$LEFT" >&2
    exit 1
fi

g fetch --quiet origin "$BASE" || { echo "pr: git fetch origin $BASE failed — is it pushed?" >&2; exit 1; }

AHEAD=$(g rev-list --count "origin/$BASE..HEAD")
[[ "$AHEAD" -gt 0 ]] || { echo "pr: no commits ahead of origin/$BASE — nothing to open" >&2; exit 1; }

gh auth status >/dev/null 2>&1 || { echo "pr: gh is not authenticated (run: gh auth login)" >&2; exit 1; }

# WHY: a repo can hold several Go modules, and `go test ./...` stops at the edge of each. https://go.dev/ref/mod#go-mod-file
go_modules() {
    local file dir
    {
        [[ ! -f "$TOP/go.mod" ]] || echo .
        g -c core.quotePath=false diff --name-only "origin/$BASE...HEAD" | while IFS= read -r file; do
            dir="/$(dirname "$file")/"
            dir="${dir%%/testdata/*}"; dir="${dir%%/vendor/*}"; dir="${dir#/}"; dir="${dir%/}"
            [[ -n "$dir" && "$dir" != ./ ]] || dir=.
            while [[ "$dir" != . && ! -f "$TOP/$dir/go.mod" ]]; do dir=$(dirname "$dir"); done
            [[ ! -f "$TOP/$dir/go.mod" ]] || echo "$dir"
        done
    } | sort -u
}

run_tests() {
    local dir
    if [[ -n "$TEST_CMD" ]]; then (cd "$REPO" && bash -c "$TEST_CMD"); return; fi
    while IFS= read -r dir; do
        (
            cd "$TOP/$dir"
            # WHY: a go.work above that leaves a module out makes go refuse it. https://go.dev/ref/mod#workspaces
            said=$(go list ./... 2>&1 || true)
            [[ "$said" != *"modules listed in go.work"* ]] || export GOWORK=off
            pkgs=$(go list ./... 2>/dev/null) || pkgs=unknown
            [[ -z "$pkgs" ]] || go test ./...
        ) || return 1
    done <<<"$MODULES"
}

TOP=$(g rev-parse --show-toplevel)
TEST_CMD="${PR_TEST_CMD:-}"
MODULES=""
TESTS_NAME="$TEST_CMD"
if [[ "$RUN_TESTS" == "1" && -z "$TEST_CMD" ]]; then
    MODULES=$(go_modules)
    TESTS_NAME="go test ./... in $(paste -sd, - <<<"$MODULES")"
fi

if [[ "$RUN_TESTS" == "1" && -n "$TEST_CMD$MODULES" ]]; then
    TESTLOG=$(mktemp)
    trap 'rm -f "$TESTLOG"' EXIT
    if ! run_tests >"$TESTLOG" 2>&1; then
        echo "pr: tests failed ($TESTS_NAME) — not opening a PR. Failures:" >&2
        failures=$(grep -E '^(--- FAIL|FAIL|panic:|\s+.*_test\.go:[0-9]+)' "$TESTLOG" | head -40 || true)
        if [[ -n "$failures" ]]; then echo "$failures" >&2; else tail -40 "$TESTLOG" >&2; fi
        exit 1
    fi
    go_pkgs=$(grep -c '^ok' "$TESTLOG" || true)
    if [[ "$go_pkgs" -gt 0 ]]; then TESTS_NOTE="$TESTS_NAME passed ($go_pkgs packages)"
    elif [[ -n "$TEST_CMD" ]]; then TESTS_NOTE="$TESTS_NAME passed"
    else TESTS_NOTE="NOT TESTED: no test files for $TESTS_NAME"; fi
elif [[ "$RUN_TESTS" == "1" ]]; then
    TESTS_NOTE="NOT TESTED: no Go module was touched and PR_TEST_CMD isn't set"
else
    TESTS_NOTE="tests skipped (--no-test)"
fi

STYLE_CHECK="$(dirname "$0")/../../go-test/scripts/style-check.sh"
if [[ -f "$REPO/go.mod" && -x "$STYLE_CHECK" ]]; then
    STYLE_WARNINGS=$("$STYLE_CHECK" -C "$REPO" || true)
    [[ -z "$STYLE_WARNINGS" ]] || { echo "style warnings (not gating):"; echo "$STYLE_WARNINGS"; echo; }
fi

COMMIT_WARNINGS=$("$(dirname "$0")/commit-check.sh" -C "$REPO" --base "origin/$BASE" || true)
[[ -z "$COMMIT_WARNINGS" ]] || { echo "commit marker warnings (not gating):"; echo "$COMMIT_WARNINGS"; echo; }

SCOPE_WARNINGS=$("$(dirname "$0")/merge-scope-check.sh" -C "$REPO" --base "origin/$BASE" || true)
[[ -z "$SCOPE_WARNINGS" ]] || { echo "files no commit of yours touched (not gating; reset to the base and reapply if a merge reverted them):"; echo "$SCOPE_WARNINGS"; echo; }

"$(dirname "$0")/pr-push-guard.sh" -C "$REPO" --branch "$BRANCH" || { echo "pr: not pushing" >&2; exit 1; }

if [[ "$DRY_RUN" == "1" ]]; then
    echo "DRY RUN — all gates passed, nothing pushed"
else
    # WHY: long flag only — some command proxies drop the short -u, which silently leaves
    # upstream unset. https://git-scm.com/docs/git-push
    g push --quiet --set-upstream origin "$BRANCH" || { echo "pr: push failed" >&2; exit 1; }
    g rev-parse --abbrev-ref --symbolic-full-name '@{u}' >/dev/null 2>&1 || {
        echo "pr: push succeeded but upstream is unset — set it before continuing" >&2; exit 1; }

    if [[ -n "$SESSION_ID" ]]; then
        SLUG=$(g remote get-url origin 2>/dev/null | sed -E 's#(git@[^:]+:|https://[^/]+/)##; s#\.git$##') || SLUG=""
        if [[ -n "$SLUG" ]]; then
            mkdir -p "$(dirname "$LEDGER")"
            awk -F'\t' -v s="$SLUG" -v b="$BRANCH" \
                '$3 == s && $4 == b { found = 1 } END { exit !found }' \
                "$LEDGER" 2>/dev/null \
                || printf '%s\t%s\t%s\t%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
                     "$SESSION_ID" "$SLUG" "$BRANCH" >> "$LEDGER"
        fi
    fi
fi

echo "READY — branch $BRANCH, $AHEAD commit(s) ahead of origin/$BASE, $TESTS_NOTE"
[[ "$BASE" == "$DEFAULT_BASE" ]] || echo "base is $BASE — pass --base $BASE to gh pr create and to pr-verify-body.sh"
echo
echo "commits:"
g log --oneline "origin/$BASE..HEAD"
echo
echo "files changed:"
# WHY: three-dot diffs from the merge base, matching pr-verify-body.sh; uncapped, since a
# file the agent never saw is one the body cannot describe. https://git-scm.com/docs/git-diff
g diff --stat "origin/$BASE...HEAD"
echo
echo "recent commit style (for title):"
g log --oneline -8 "origin/$BASE"
