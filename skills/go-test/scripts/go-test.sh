#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
go-test.sh: build + test a Go module (or worktree) and return a verdict.

A green run prints one line; a red run prints only the failing packages and
assertion lines, capped.

Usage:
  go-test.sh [-C <module-or-worktree>] [pkg ...]     default pkg: ./...
  go-test.sh --full [-C <dir>] <pkg>                 scoped pkgs, then full ./...

Exit 0 = build and tests green. Non-zero = first failing stage.

style-check.sh runs first on the lines this branch adds; its findings print
as WARN and never change the exit.
EOF
}

REPO="."; FULL=0; PKGS=()
while [ -n "${1+set}" ]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --full) FULL=1; shift ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "go-test: unknown flag $1" >&2; exit 2 ;;
        *) PKGS+=("$1"); shift ;;
    esac
done
[[ -n "${PKGS[*]:-}" ]] || PKGS=("./...")

cd "$REPO" || { echo "go-test: cannot cd to $REPO" >&2; exit 1; }
[[ -f go.mod ]] || { echo "go-test: no go.mod in $PWD (wrong directory?)" >&2; exit 1; }

LOG=$(mktemp); trap 'rm -f "$LOG" "$LOG.sites" "$LOG.fails"' EXIT

emit_bounded() {
    local max_lines="$1" src="$2" shown total
    total=$(wc -l < "$src" | tr -d ' ')
    head -n "$max_lines" "$src" | cut -c1-180
    shown=$(( total < max_lines ? total : max_lines ))
    (( total > shown )) && echo "… $(( total - shown )) more lines suppressed (full log: re-run the command directly)"
    return 0
}

if ! go build "${PKGS[@]}" >"$LOG" 2>&1; then
    echo "BUILD FAILED"
    grep -E '^[^[:space:]]' "$LOG" > "$LOG.sites" 2>/dev/null || cp "$LOG" "$LOG.sites"
    emit_bounded 12 "$LOG.sites"
    exit 1
fi

run_tests() {
    local label="$1"; shift
    if go test "$@" >"$LOG" 2>&1; then
        echo "PASS $label ($(grep -c '^ok' "$LOG" || true) packages)"
        return 0
    fi
    echo "FAIL $label"
    grep -E '^(--- FAIL|FAIL|panic:)|_test\.go:[0-9]+' "$LOG" > "$LOG.fails" 2>/dev/null || true
    emit_bounded 25 "$LOG.fails"
    return 1
}

"$(dirname "$0")/style-check.sh" "${PKGS[@]}"

run_tests "${PKGS[*]}" "${PKGS[@]}" || exit 1

if [[ "$FULL" == "1" && "${PKGS[*]}" != "./..." ]]; then
    run_tests "./... (full)" ./... || exit 1
fi
