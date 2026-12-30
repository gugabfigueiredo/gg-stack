#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
pr-verify-body.sh — check a PR body against the diff it claims to describe.

A body written from session memory drifts from the branch: it describes work
that was reverted, omits commits someone else pushed, or keeps a claim that
the last round of review edits made false. This compares the prose against
`origin/<base>...HEAD` and fails on the mismatches that are decidable without
reading intent — including a Target that measures the toolchain instead of
the Case.

Usage:
  pr-verify-body.sh [-C <repo-dir>] --body-file <path> [--title "<t>"] [--base <branch>]
  pr-verify-body.sh [-C <repo-dir>] --pr <number>     (verify the live PR)
  cat body.md | pr-verify-body.sh [-C <repo-dir>]
  pr-verify-body.sh [-C <repo-dir>] --create --title "<t>" [--base <branch>] <<'EOF' … EOF
  pr-verify-body.sh [-C <repo-dir>] --apply <number> [--title "<t>"] <<'EOF' … EOF

--create opens a draft PR with the body, --apply replaces an open PR's body
(and title, when given); both only after every check passes, so writing,
verifying and opening the PR is one call. --apply refuses a merged or closed
PR: a merged PR's description is frozen, and post-merge reads belong on the
card.

--base is the branch the PR targets; default the repo's default branch
(origin/HEAD, else main), and with --pr it is read off the PR itself. A chained
PR verified against the default branch would demand prose for the parent PR's
files.

Without --create or --apply it is read-only: it reads the PR with gh and
fetches the base; it never edits.

Checks: template placeholders; the CATS shape (the cats skill's
cats-check.sh: TL;DR, section order, Origin, Target dates); cited paths that exist nowhere; changed files
the body never accounts for (generated and lockfile churn exempt); the title
carries the card key found in the branch name ([A-Z]+-[0-9]+, e.g. [ABC-123]);
a Target section that names an instrument, a scope, and a fenced before/after
artefact, and is not only build/test invocations.

Exit 0 = body matches. Exit 1 = it does not; every mismatch is printed with
the file or phrase that caused it.
EOF
}

REPO="."; BODY_FILE=""; PR=""; TITLE=""; BASE=""; CREATE=""; APPLY=""
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --body-file) BODY_FILE="$2"; shift 2 ;;
        --pr) PR="$2"; shift 2 ;;
        --title) TITLE="$2"; shift 2 ;;
        --base) BASE="$2"; shift 2 ;;
        --create) CREATE=1; shift ;;
        --apply) APPLY="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "pr-verify-body: unknown arg $1" >&2; exit 2 ;;
    esac
done

CARD_RE='[A-Z]+-[0-9]+'

[[ -z "$CREATE" || -n "$TITLE" ]] || { echo "pr-verify-body: --create needs --title" >&2; exit 2; }
[[ -z "$PR" || ( -z "$CREATE" && -z "$APPLY" ) ]] || { echo "pr-verify-body: --pr only verifies; give the body on stdin or --body-file to write it" >&2; exit 2; }

g() { git -C "$REPO" "$@"; }

# WHY: parameter expansion, not sed — BSD sed has no lazy quantifier, and -R must be
# right for both git@host:owner/repo and https remotes. https://man.freebsd.org/sed
url=$(g remote get-url origin); url="${url%.git}"
NWO="${url%/*}"; NWO="${NWO##*[:/]}/${url##*/}"

BODY=$(mktemp); trap 'rm -f "$BODY"' EXIT
if [[ -n "$PR" ]]; then
    gh pr view "$PR" -R "$NWO" --json body --jq '.body' >"$BODY" 2>/dev/null \
        || { echo "pr-verify-body: could not read PR $PR from $NWO" >&2; exit 2; }
    [[ -n "$TITLE" ]] || TITLE=$(gh pr view "$PR" -R "$NWO" --json title --jq '.title' 2>/dev/null || true)
    [[ -n "$BASE" ]] || BASE=$(gh pr view "$PR" -R "$NWO" --json baseRefName --jq '.baseRefName' 2>/dev/null || true)
elif [[ -n "$BODY_FILE" ]]; then
    cat "$BODY_FILE" >"$BODY"
else
    cat >"$BODY"
fi
[[ -s "$BODY" ]] || { echo "pr-verify-body: empty body" >&2; exit 1; }
if [[ -n "$APPLY" ]]; then
    state=$(gh pr view "$APPLY" -R "$NWO" --json state --jq '.state' 2>/dev/null || true)
    if [[ "$state" != "OPEN" ]]; then
        echo "pr-verify-body: PR #$APPLY is ${state:-unreadable}, not OPEN — nothing written; post-merge reads go on the card" >&2
        exit 1
    fi
    [[ -n "$TITLE" ]] || TITLE=$(gh pr view "$APPLY" -R "$NWO" --json title --jq '.title' 2>/dev/null || true)
    [[ -n "$BASE" ]] || BASE=$(gh pr view "$APPLY" -R "$NWO" --json baseRefName --jq '.baseRefName' 2>/dev/null || true)
fi
if [[ -z "$BASE" ]]; then
    BASE=$(g symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || BASE=""
    BASE="${BASE#origin/}"; BASE="${BASE:-main}"
fi

g fetch --quiet origin "$BASE" 2>/dev/null || true
CHANGED=$(g diff --name-only "origin/$BASE...HEAD")
[[ -n "$CHANGED" ]] || { echo "pr-verify-body: no changes vs origin/$BASE" >&2; exit 1; }

fail=0

check_placeholders() {
    if grep -nE '<bullet [0-9]|<verification step|<title>|\bTBD\b|XXX' "$BODY"; then
        echo "FAIL: body still contains template placeholders (lines above)"
        fail=1
    fi
}

check_cited_paths() {
    local missing="" unchanged="" tok m u
    for tok in $(sed -E 's#[a-z]+://[^[:space:])>]+##g' "$BODY" | grep -oE '[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+\.[A-Za-z]+' | sort -u); do
        tok="${tok%.}"
        grep -qxF "$tok" <<<"$CHANGED" && continue
        if [[ -e "$REPO/$tok" ]]; then unchanged="$unchanged $tok"; else missing="$missing $tok"; fi
    done
    if [[ -n "$missing" ]]; then
        echo "FAIL: body cites paths that do not exist:"
        for m in $missing; do echo "    $m"; done
        fail=1
    fi
    if [[ -n "$unchanged" ]]; then
        echo "note: cited but not changed by this branch (fine if referenced for context):"
        for u in $unchanged; do echo "    $u"; done
    fi
}

is_generated_or_lockfile() {
    case "$1" in
        go.sum|*/go.sum|*.pb.go|*_gen.go|*_generated.go|*.golden|\
        */mocks/*|*/testdata/*|*/vendor/*|docs/swagger*|*/docs/docs.go|*/docs/swagger.*) return 0 ;;
    esac
    return 1
}

check_coverage() {
    local lower uncovered="" f base stem dir probe p
    lower=$(tr '[:upper:]' '[:lower:]' <"$BODY")
    while IFS= read -r f; do
        is_generated_or_lockfile "$f" && continue
        base=$(basename "$f"); stem="${base%.*}"; dir=$(basename "$(dirname "$f")")
        for probe in "$f" "$base" "$stem" "$dir"; do
            [[ -n "$probe" && "$probe" != "." ]] || continue
            p=$(tr '[:upper:]' '[:lower:]' <<<"$probe")
            [[ "${#p}" -ge 3 ]] || continue
            if [[ "$lower" == *"$p"* ]]; then continue 2; fi
        done
        uncovered="$uncovered$f"$'\n'
    done <<<"$CHANGED"

    if [[ -n "$uncovered" ]]; then
        echo "FAIL: changed files the body never accounts for:"
        printf '%s' "$uncovered" | sed 's/^/    /'
        echo "  Describe them, or say explicitly why they ride along."
        fail=1
    fi
}

check_card_in_title() {
    [[ -n "$TITLE" ]] || return 0
    local branch card upper
    branch=$(g rev-parse --abbrev-ref HEAD)
    card=$(grep -oiE "(^|/)${CARD_RE}" <<<"$branch" | head -1 | sed 's#^/##' || true)
    [[ -n "$card" ]] || return 0
    # WHY: tr, not ${card^^} — macOS ships bash 3.2, where that expansion is a parse error
    # that set -e does not stop on. https://www.gnu.org/software/bash/manual/html_node/Shell-Parameter-Expansion.html
    upper=$(tr '[:lower:]' '[:upper:]' <<<"$card")
    if ! grep -qiE "\[$card\]" <<<"$TITLE"; then
        echo "FAIL: branch is for $upper but the title does not carry [$upper]: $TITLE"
        fail=1
    fi
}

check_target() {
    local target tl real
    target=$(awk '
        tolower($0) ~ "^#+[[:space:]]*target([[:space:]]|$)" { f=1; next }
        f && $0 ~ "^#+[[:space:]]" { f=0 }
        f' "$BODY" | sed -e 's/^[[:space:]]*[-*][[:space:]]*\[[ xX]\][[:space:]]*//' \
                         -e 's/^[[:space:]]*[-*][[:space:]]*//' \
                         -e 's/^[[:space:]]*//' | grep -v '^$' || true)

    if [[ -z "$target" ]]; then
        echo "FAIL: body has no Target section (a markdown heading), or it is empty"
        echo "  State the observation that settles whether the Case is answered once this lands."
        fail=1
        return
    fi
    tl=$(tr '[:upper:]' '[:lower:]' <<<"$target")
    real=$(tr -d '`' <<<"$tl" | grep -viE '^(go (test|build|vet|generate|run)|make |golangci-lint|ci\b|.*\btests?( suite)? (pass|passes|passing|are green|is green|green)|.*\bbuild (is )?green|.*\bci (is )?(green|passing|passes)|.*\blint(ing)? (clean|passes|green))' | grep -v '^$' || true)
    if [[ -z "$real" ]]; then
        echo "FAIL: Target measures only the toolchain — that is a gate, not a Target"
        echo "  Name what changes for the Case once this deploys, not that the build went green."
        fail=1
        return
    fi
    if ! grep -qE '`|https?://|\b(quer(y|ies)|dashboard|grafana|panel|trace|span|metric|count|gauge|alert|logs?|rows?|select |sum\(|rate\()' <<<"$tl"; then
        echo "FAIL: Target names no instrument — say what is read to check it"
        echo "  A query, a dashboard, a trace, a count, a log filter. Backtick it."
        fail=1
    fi
    if ! grep -qE '\b(account|connector|source|destination|integration|environment|staging|production|prod|fleet|fleetwide|tenant|workspace|org|region|cluster|customer|pipeline)s?\b' <<<"$tl"; then
        echo "FAIL: Target names no scope — say what it covers"
        echo "  One account, one connector, one environment, fleetwide."
        fail=1
    fi
    if [[ $(grep -cE '^```' <<<"$target") -lt 2 ]]; then
        echo "FAIL: Target shows no rendered output — put the artefact in a fenced block"
        echo "  What the reader sees: report lines, log line, message, response, count."
        fail=1
    elif ! { grep -qiE '\bbefore\b' <<<"$tl" && grep -qiE '\bafter\b' <<<"$tl"; }; then
        echo "FAIL: Target shows output but not the change — label it before and after"
        echo "  One block for what the Case renders today, one for what it renders once this lands."
        fail=1
    fi
}

check_cats() {
    local here cats out
    here="$(cd "$(dirname "$0")" && pwd)"
    cats="$here/../../cats/scripts/cats-check.sh"
    if [[ ! -f "$cats" ]]; then
        echo "FAIL: the cats skill's scripts/cats-check.sh is not installed next to this skill"
        fail=1
        return
    fi
    out=$(bash "$cats" --body-file "$BODY") || { sed 's/^CATS: /FAIL: /' <<<"$out"; fail=1; }
}

check_placeholders
check_cats
check_cited_paths
check_coverage
check_card_in_title
check_target

if [[ "$fail" == "0" ]]; then
    n=$(wc -l <<<"$CHANGED" | tr -d ' ')
    echo "BODY OK — $n changed file(s) vs origin/$BASE, all accounted for"
fi
[[ "$fail" == "0" ]] || { [[ -z "$CREATE$APPLY" ]] || echo "nothing written: fix the body and re-run"; exit 1; }

if [[ -n "$CREATE" ]]; then
    gh pr create -R "$NWO" --draft --base "$BASE" --head "$(g rev-parse --abbrev-ref HEAD)" --title "$TITLE" --body-file "$BODY"
elif [[ -n "$APPLY" ]]; then
    gh pr edit "$APPLY" -R "$NWO" --title "$TITLE" --body-file "$BODY"
fi
