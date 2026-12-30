#!/usr/bin/env bash
set -uo pipefail

usage() {
    cat <<'USAGE'
commit-check.sh: warn on semver markers that would mislead a version bump.

Markers are optional; an unmarked commit is never flagged. For each commit
in <base>..HEAD that carries one ("type(scope):", "type(scope)!:"):

  - in a repo of separately tagged modules (<dir>/vX.Y.Z tags, as the
    semver-howto skill reads them), a scope that names none of the modules
    the commit touches, so the marker points at the wrong module. Commits
    touching no tagged module, and single-module repos, are not judged.
  - "!" with no "BREAKING CHANGE: <what consumers must change>" footer

A leading tracker key ([ABC-123], (ABC-7)) is skipped, as semver-howto does.
Every finding prints as "WARN <sha> <message>"; the exit is always 0.

Usage:
  commit-check.sh [-C <repo-dir>] [--base <ref>]     default base: origin/HEAD
USAGE
}

REPO="."; BASE=""
while [ -n "${1+set}" ]; do
    case "$1" in
        -C) REPO="$2"; shift 2 ;;
        --base) BASE="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "commit-check: unknown arg $1" >&2; exit 2 ;;
    esac
done
g() { git -C "$REPO" "$@"; }
BASE="${BASE:-$(g symbolic-ref -q --short refs/remotes/origin/HEAD || echo origin/main)}"
tagged=$(g tag -l '*/v*' | sed -E 's#/v[0-9][^/]*$##' | sort -u)

for sha in $(g rev-list --no-merges "$BASE..HEAD" 2>/dev/null); do
    subject=$(g log -1 --format=%s "$sha" | sed -E 's/^[[:space:]]*[\[(][A-Za-z]+-[0-9]+[])][[:space:]]*//')
    [[ "$subject" =~ ^[a-z]+(\(([^\)]+)\))?(!)?:\  ]] || continue
    scope="${BASH_REMATCH[2]}"; bang="${BASH_REMATCH[3]}"; short=${sha:0:9}
    if [[ -n "$scope" && -n "$tagged" ]]; then
        touched=$(g diff-tree --no-commit-id --name-only -r "$sha" | while IFS= read -r f; do
            m=$f; while [[ "$m" == */* ]]; do m=${m%/*}; grep -qxF "$m" <<<"$tagged" && { echo "$m"; break; }; done
        done | sort -u)
        if [[ -n "$touched" ]]; then
            IFS=',' read -ra scopes <<<"$scope"
            for s in "${scopes[@]}"; do
                s="${s// /}"
                grep -qE "(^|/)$s\$" <<<"$touched" \
                    || echo "WARN $short scope ($s) names none of the modules touched: $(echo $touched)"
            done
        fi
    fi
    if [[ -n "$bang" ]] && ! g log -1 --format=%B "$sha" | grep -qE '^BREAKING[ -]CHANGE: *[^ ]'; then
        echo "WARN $short \"!\" without a BREAKING CHANGE footer saying what consumers must change"
    fi
done
exit 0
