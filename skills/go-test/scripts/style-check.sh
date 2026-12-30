#!/usr/bin/env bash
set -uo pipefail

usage() {
    cat <<'USAGE'
style-check.sh: warn on Go style rules in code this branch adds.

Lints only the packages holding changed files, and judges only lines added since the branch left the default branch (committed,
uncommitted or untracked), so existing code never floods the output. Every
finding prints as "WARN <file>:<line> <message>"; the exit is always 0.

  - golangci-lint with this skill's golangci-style.yml, a second pass that
    never replaces the repo's own config: testifylint
  - a comment directly above a test case's name: field
  - a file under pkg/ importing the same module's internal/ packages

Usage:
  style-check.sh [-C <module-or-worktree>] [pkg ...]     default pkg: ./...
USAGE
}

REPO="."; PKGS=()
while [ -n "${1+set}" ]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "style-check: unknown flag $1" >&2; exit 2 ;;
        *) PKGS+=("$1"); shift ;;
    esac
done
[[ -n "${PKGS[*]:-}" ]] || PKGS=("./...")
HERE="$(cd "$(dirname "$0")" && pwd -P)"
STACK="${GG_STACK_DIR:-$HERE/../../..}"
cd "$REPO" && cd "$(pwd -P)" || exit 0
[[ -f go.mod ]] || exit 0

ref=$(git symbolic-ref -q --short refs/remotes/origin/HEAD || echo origin/main)
base=$(git merge-base HEAD "$ref" 2>/dev/null) || { echo "WARN style-check: no merge base with $ref, skipped"; exit 0; }

added=$(git diff --relative -U0 "$base" -- '*.go' 2>/dev/null || true)
while IFS= read -r f; do
    [[ -z "$f" ]] || added+=$'\n'$(git diff -U0 --no-index /dev/null "$f" 2>/dev/null || true)
done < <(git ls-files --others --exclude-standard -- '*.go')

grep -q "^+++ b/" <<<"$added" || exit 0

module=$(awk '$1 == "module" { print $2; exit }' go.mod)
awk -v mod="$module" '
    /^\+\+\+ b\// { file = substr($0, 7); test = file ~ /_test\.go$/; pkg = file ~ /(^|\/)pkg\//; next }
    /^@@/ { split($3, a, ","); line = substr(a[1], 2) - 1; cline = 0; next }
    /^\+/ {
        line++; body = substr($0, 2)
        if (test) {
            if (body ~ /^[[:space:]]*name:/ && cline)
                printf "WARN %s:%d comment above a case — the name is the expectation\n", file, cline
            if (body ~ /^[[:space:]]*\/\//) cline = line
            else if (body !~ /^[[:space:]]*\{[[:space:]]*$/) cline = 0
        }
        if (pkg && index(body, "\"" mod "/") && body ~ /\/internal(\/|")/)
            printf "WARN %s:%d pkg/ imports internal/ — the contract must not depend on internals\n", file, line
    }
' <<<"$added"

if [[ "${PKGS[*]}" == "./..." ]]; then
    PKGS=()
    while IFS= read -r d; do PKGS+=("./$d"); done < <(
        sed -nE 's#^\+\+\+ b/(.+)/[^/]+\.go$#\1#p' <<<"$added" | sort -u)
    grep -qE '^\+\+\+ b/[^/]+\.go$' <<<"$added" && PKGS+=(".")
fi

if command -v gocheck >/dev/null 2>&1; then
    gocheck -since "$base" -habit 3 . 2>/dev/null | sed 's/^/WARN /'
elif [[ -d "$STACK/go/gocheck" ]]; then
    go run -C "$STACK/go/gocheck" . -C "$PWD" -since "$base" -habit 3 . 2>/dev/null | sed 's/^/WARN /'
fi

if command -v golangci-lint >/dev/null 2>&1; then
    golangci-lint run -c "$HERE/../golangci-style.yml" --new-from-merge-base "$ref" \
        --output.text.path stdout --output.text.print-issued-lines=false --output.text.colors=false \
        --show-stats=false "${PKGS[@]}" 2>/dev/null \
        | sed -nE 's/^([^:]+:[0-9]+):[0-9]+: (.*)$/WARN \1 \2/p'
else
    echo "WARN style-check: golangci-lint not installed, testifylint skipped"
fi
exit 0
