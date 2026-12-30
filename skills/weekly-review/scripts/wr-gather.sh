#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
wr-gather.sh — the week's merge list as a triage list, plus the promises ledger.

Usage:
  wr-gather.sh --from <YYYY-MM-DD> --to <YYYY-MM-DD> [-C <repo>] [--team <org/slug> | --authors a,b --owner <org>]

One `gh search prs` per author, merged inside the window. Per PR it prints the
repo and number, merge date, author, title and URL, then the body's four-line
TL;DR; a PR whose body has none is marked `no TL;DR`, so it gets read in full.
Then every `- **Readable:**` line from those bodies (the promises ledger), and
the card keys found in the titles, whose own Readable lines live in the issue
tracker where this script cannot see them.

Whose PRs count: by default the team that owns <repo> (default: the current
directory) in its CODEOWNERS — the `*` rule's first `@org/team`, else the
file's first — with its members read live, so the list follows the team.
--team takes an `@org/team` directly; --authors (or WEEKLY_REVIEW_AUTHORS)
skips teams and needs --owner (or WEEKLY_REVIEW_OWNER) for the org.
EOF
}

from="" to=""
owner="${WEEKLY_REVIEW_OWNER:-}"
authors="${WEEKLY_REVIEW_AUTHORS:-}"
team=""
repo="."
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --from) from="$2"; shift 2 ;;
        --to) to="$2"; shift 2 ;;
        --owner) owner="$2"; shift 2 ;;
        --authors) authors="$2"; shift 2 ;;
        --team) team="${2#@}"; shift 2 ;;
        -C) repo="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done
date_re='^[0-9]{4}-[0-9]{2}-[0-9]{2}$'
[[ "$from" =~ $date_re && "$to" =~ $date_re ]] || { echo "--from and --to take YYYY-MM-DD" >&2; exit 2; }

codeowners_team() {
    local top f
    top=$(git -C "$repo" rev-parse --show-toplevel 2>/dev/null) || return 0
    for f in "$top/.github/CODEOWNERS" "$top/CODEOWNERS" "$top/docs/CODEOWNERS"; do
        [[ -f "$f" ]] || continue
        { grep -E '^\*[[:space:]]' "$f"; cat "$f"; } | grep -v '^#' \
            | grep -oE '@[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+' | head -1 | sed 's/^@//'
        return 0
    done
}
[[ -n "$team" || -n "$authors" ]] || team=$(codeowners_team)
if [[ -n "$team" ]]; then
    owner="${team%%/*}"
    authors=$(gh api "orgs/$owner/teams/${team#*/}/members" --paginate --jq '.[].login' | paste -sd, -)
    [[ -n "$authors" ]] || { echo "team @$team has no members readable with this gh login" >&2; exit 2; }
fi
[[ -n "$authors" ]] || { echo "no CODEOWNERS team in ${repo}: pass -C <repo>, --team @org/team, or --authors with --owner" >&2; exit 2; }
[[ -n "$owner" ]] || { echo "--authors needs --owner <org> (or WEEKLY_REVIEW_OWNER)" >&2; exit 2; }

prs=$(mktemp "${TMPDIR:-/tmp}/wr-gather.XXXXXX")
trap 'rm -f "$prs"' EXIT
IFS=, read -ra logins <<<"$authors"
for login in "${logins[@]}"; do
    gh search prs --owner "$owner" --author "$login" --merged-at "$from..$to" --limit 200 \
        --json repository,number,title,url,author,closedAt,body >>"$prs"
done

jq -rs --arg from "$from" --arg to "$to" --arg authors "$authors" '
  def ref: "\(.repository.name) \(.number)";
  def tldr: (.body // "") | split("\n") | (map(test("^\\*\\*TL;DR\\*\\*")) | index(true)) as $i
    | if $i == null then null else .[$i:$i+4] end;
  [.[][]] | unique_by(.url) | sort_by(.closedAt) | . as $all
  | "== merged \($from)..\($to): \(length) PRs by \($authors)",
    (.[] | "",
      "-- \(ref) · \(.closedAt[0:10]) · \(.author.login) · \(.title)",
      "   \(.url)",
      (tldr // ["no TL;DR, read the body"] | .[] | "   \(.)")),
    "",
    "== promises ledger (PR bodies)",
    ($all[] | ref as $r
      | (.body // "") | split("\n")[] | select(test("^- \\*\\*Readable:\\*\\*"))
      | "\($r)\t\(.)"),
    "",
    "== card keys to read for their own Readable lines",
    ([$all[] | .title | scan("[A-Z][A-Z0-9]*-[0-9]+")] | unique | join(" "))
' "$prs"
