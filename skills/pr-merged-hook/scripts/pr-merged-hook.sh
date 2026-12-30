#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: pr-merged-hook.sh --repo <owner/repo> --since <YYYY-MM-DD|Nd> [--until <YYYY-MM-DD>]
       pr-merged-hook.sh --repo <owner/repo> --pr <number>...
       options: [--max-candidates <n>] [--jobs <n>]

For each merged PR, prints one JSON object (all of them as one array):
  hint        no-observable-signal  every changed file matches PR_MERGED_HOOK_INERT_PATHS
              no-candidates         no string the new code adds is long enough to search for
              signal                a candidate is in production logs since the merge, and was not before
              pre-existing          every candidate found was already logged before the merge
              no-hits               no candidate logged since the merge: not deployed, or the path not run
              not-merged            the PR is not merged
              error                 the check failed; error holds its stderr
  candidates  string literals on the diff's added lines, minus those its removed lines
              (or the base commit, when a local checkout has it) already held; each with
              hits since the merge by service_name, hits in the same-length window before,
              and the first time it was seen
  crashes     per service with hits: "panic|fatal" lines in the window before vs since

The hint is a starting point for the verdict, never the verdict.

Environment:
  GRAFANA_URL, GRAFANA_API_KEY   Grafana stack and a token that can query Loki (required)
  PR_MERGED_HOOK_LOKI_UID        Loki datasource uid (required)
  PR_MERGED_HOOK_SELECTOR        LogQL stream selector for production, e.g. {cluster="prod"} (required)
  PR_MERGED_HOOK_INERT_PATHS     regex for files that change no production behaviour
  PR_MERGED_HOOK_REPO_ROOT       directory holding local checkouts, for the base-commit check
USAGE
	exit 2
}

inert_default='(^|/)(docs?|testdata|tests?|\.github|\.circleci)/|_test\.go$|\.md$|(^|/)(LICENSE|CODEOWNERS|\.gitignore|go\.sum)$'
export PR_MERGED_HOOK_INERT_PATHS="${PR_MERGED_HOOK_INERT_PATHS:-$inert_default}"

repo="" since="" until="" max=5 jobs=4 one="" prs=()
while [ "$#" -gt 0 ]; do
	case "$1" in
	--repo) repo="${2:-}"; shift 2 ;;
	--since) since="${2:-}"; shift 2 ;;
	--until) until="${2:-}"; shift 2 ;;
	--pr) shift; while [ "$#" -gt 0 ] && [[ "$1" != --* ]]; do prs+=("$1"); shift; done ;;
	--max-candidates) max="${2:-}"; shift 2 ;;
	--jobs) jobs="${2:-}"; shift 2 ;;
	--one) one="${2:-}"; shift 2 ;;
	-h | --help) usage ;;
	*) usage ;;
	esac
done
[ -n "$repo" ] || usage
for v in GRAFANA_URL GRAFANA_API_KEY PR_MERGED_HOOK_LOKI_UID PR_MERGED_HOOK_SELECTOR; do
	[ -n "${!v:-}" ] || { echo "pr-merged-hook: $v is required" >&2; exit 2; }
done

loki="${GRAFANA_URL%/}/api/datasources/proxy/uid/$PR_MERGED_HOOK_LOKI_UID/loki/api/v1"
sel="$PR_MERGED_HOOK_SELECTOR"

loki_get() {
	curl -sfG --max-time 60 -H "Authorization: Bearer $GRAFANA_API_KEY" "$loki/$1" "${@:2}"
}

logql_string() { printf '"%s"' "$(printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g')"; }

with_service() { printf '%s, service_name="%s"}' "${sel%\}}" "$1"; }

vector_total() { jq '[.data.result[].value[1] | tonumber] | add // 0'; }

candidates_of() {
	perl -ne '
		BEGIN { $inert = $ENV{PR_MERGED_HOOK_INERT_PATHS} }
		if (/^\+\+\+ (?:b\/)?(.*)$/) { $skip = ($1 =~ /$inert/); next }
		next if /^--- /;
		next if $skip;
		next unless /^([+-])(.*)$/;
		($s, $l) = ($1, $2);
		next if $l =~ /^\s*(\/\/|\x23)/;
		while ($l =~ /"((?:[^"\\]|\\.)*)"/g) { print "$s\t$1\n" }
	' | jq -R -s --argjson max "$max" '
		split("\n") | map(select(length > 0) | split("\t") | {s: .[0], t: (.[1:] | join("\t"))}) as $rows
		| ($rows | map(select(.s == "-").t)) as $removed
		| [$rows[] | select(.s == "+") | .t | select(IN($removed[]) | not)
			| gsub("\\\\[nt]"; " ") | gsub("\\\\\""; "\"")
			| [splits("%[-+ 0-9.*]*[a-zA-Z]")] | map(gsub("^\\s+|\\s+$"; "")) | max_by(length) // ""
			| select(length >= 8 and test("[A-Za-z]") and (test("^[a-z0-9.-]+\\.[a-z]{2,}/") | not))]
		| unique | sort_by([(test(" ") | not), -length]) | .[0:$max]'
}

in_base() {
	local text="$1" merge="$2" dir="${PR_MERGED_HOOK_REPO_ROOT:-}/${repo#*/}"
	[ -n "${PR_MERGED_HOOK_REPO_ROOT:-}" ] && [ -n "$merge" ] || return 1
	git -C "$dir" cat-file -e "$merge^1" 2>/dev/null || return 1
	git -C "$dir" grep -qF -- "$text" "$merge^1" 2>/dev/null
}

check_pr() {
	local n="$1" view merged_at merge files now from window diff cands
	view=$(gh pr view "$n" --repo "$repo" --json number,title,url,state,mergedAt,mergeCommit,files)
	if [ "$(jq -r .state <<<"$view")" != MERGED ]; then
		jq '{pr: .number, title, url, hint: "not-merged"}' <<<"$view"
		return
	fi
	merged_at=$(jq -r .mergedAt <<<"$view")
	merge=$(jq -r '.mergeCommit.oid // ""' <<<"$view")
	files=$(jq -r '.files[].path' <<<"$view")
	if ! grep -vqE "$PR_MERGED_HOOK_INERT_PATHS" <<<"$files"; then
		jq '{pr: .number, title, url, mergedAt, hint: "no-observable-signal",
			reason: "every changed file matches the inert paths", files: [.files[].path]}' <<<"$view"
		return
	fi

	diff=$(gh pr diff "$n" --repo "$repo")
	cands=$(candidates_of <<<"$diff")
	if [ -n "$merge" ] && [ -n "${PR_MERGED_HOOK_REPO_ROOT:-}" ]; then
		local kept='[]' c
		while IFS= read -r c; do
			in_base "$c" "$merge" || kept=$(jq --arg c "$c" '. + [$c]' <<<"$kept")
		done < <(jq -r '.[]' <<<"$cands")
		cands="$kept"
	fi

	now=$(date +%s)
	from=$(jq -rn --arg t "$merged_at" '$t | sub("\\.[0-9]+"; "") | fromdateiso8601')
	window=$((now - from)); [ "$window" -ge 60 ] || window=60

	local results='[]' c q post pre first services
	while IFS= read -r c; do
		q="$sel |= $(logql_string "$c")"
		post=$(loki_get query --data-urlencode "time=$now" \
			--data-urlencode "query=sum by (service_name) (count_over_time($q [${window}s]))" | jq '[.data.result[] | {key: (.metric.service_name // "unknown"), value: (.value[1] | tonumber)}] | from_entries')
		pre=$(loki_get query --data-urlencode "time=$from" \
			--data-urlencode "query=sum(count_over_time($q [${window}s]))" | vector_total)
		first=null
		if [ "$(jq 'add // 0' <<<"$post")" -gt 0 ]; then
			first=$(loki_get query_range --data-urlencode "start=$from" --data-urlencode "end=$now" \
				--data-urlencode "limit=1" --data-urlencode "direction=forward" --data-urlencode "query=$q" |
				jq '[.data.result[].values[0][0] | tonumber] | min | if . then (. / 1e9 | floor | todate) else null end')
		fi
		results=$(jq --arg c "$c" --argjson post "$post" --argjson pre "$pre" --argjson first "$first" \
			'. + [{text: $c, hits: ($post | add // 0), services: $post, preHits: $pre, firstSeen: $first}]' <<<"$results")
	done < <(jq -r '.[]' <<<"$cands")

	local crashes='{}' svc before after
	services=$(jq -r '[.[].services | keys[]] | unique | .[]' <<<"$results")
	while IFS= read -r svc; do
		[ -n "$svc" ] || continue
		q="$(with_service "$svc") |~ \"panic|fatal\""
		before=$(loki_get query --data-urlencode "time=$from" --data-urlencode "query=sum(count_over_time($q [${window}s]))" | vector_total)
		after=$(loki_get query --data-urlencode "time=$now" --data-urlencode "query=sum(count_over_time($q [${window}s]))" | vector_total)
		crashes=$(jq --arg s "$svc" --argjson b "$before" --argjson a "$after" '. + {($s): {before: $b, since: $a}}' <<<"$crashes")
	done <<<"$services"

	jq --argjson cands "$results" --argjson crashes "$crashes" --argjson window "$window" '
		{pr: .number, title, url, mergedAt, windowSeconds: $window,
		 hint: (if ($cands | length) == 0 then "no-candidates"
			elif any($cands[]; .hits > 0 and .preHits == 0) then "signal"
			elif any($cands[]; .hits > 0) then "pre-existing"
			else "no-hits" end),
		 candidates: $cands, crashes: $crashes}' <<<"$view"
}

if [ -n "$one" ]; then
	check_pr "$one"
	exit 0
fi

if [ "${#prs[@]}" -eq 0 ]; then
	[ -n "$since" ] || usage
	if [[ "$since" =~ ^([0-9]+)d$ ]]; then
		since=$(jq -rn --argjson d "${BASH_REMATCH[1]}" 'now - $d * 86400 | strftime("%Y-%m-%d")')
	fi
	until="${until:-$(date -u +%Y-%m-%d)}"
	while IFS= read -r n; do prs+=("$n"); done < <(
		gh pr list --repo "$repo" --state merged --search "merged:$since..$until" --json number --limit 200 | jq -r '.[].number')
fi
[ "${#prs[@]}" -gt 0 ] || { echo '[]'; exit 0; }

one_or_error='err=$("$0" --repo "$1" --max-candidates "$2" --one "$3" 2>&1 >&3) ||
	jq -n --argjson n "$3" --arg e "$err" "{pr: \$n, hint: \"error\", error: \$e}"'
printf '%s\n' "${prs[@]}" |
	xargs -P "$jobs" -I{} bash -c "$one_or_error" "$0" "$repo" "$max" {} 3>&1 |
	jq -s 'sort_by(.mergedAt // "")'
