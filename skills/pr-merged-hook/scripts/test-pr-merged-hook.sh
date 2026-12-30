#!/usr/bin/env bash
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
hook="$here/pr-merged-hook.sh"

T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/fix"
export FIX="$T/fix" CURL_LOG="$T/curl.log"
: >"$CURL_LOG"

stub() {
	{ printf '\x23!/usr/bin/env bash\n'; cat; } >"$T/bin/$1"
	chmod +x "$T/bin/$1"
}

stub gh <<'GH'
case "$1 $2" in
"pr view") cat "$FIX/view-$3.json" ;;
"pr diff") cat "$FIX/diff-$3.diff" ;;
"pr list") cat "$FIX/list.json" ;;
*) exit 1 ;;
esac
GH

stub curl <<'CURL'
url="" query="" auth="" prev=""
for a in "$@"; do
	case "$prev" in
	-H) auth="$a" ;;
	--data-urlencode) case "$a" in query=*) query="${a:6}" ;; esac ;;
	esac
	case "$a" in http*) url="$a" ;; esac
	prev="$a"
done
[ "$auth" = "Authorization: Bearer test-token" ] || exit 22
printf '%s\n' "$query" >>"$CURL_LOG"
empty='{"data":{"result":[]}}'
case "$url" in
*/query_range) echo '{"data":{"result":[{"values":[["1764400000000000000","line"]]}]}}'; exit 0 ;;
esac
case "$query" in
*panic*) echo "$empty" ;;
"sum by (service_name)"*"quota exhausted"*) echo '{"data":{"result":[{"metric":{"service_name":"billing-worker"},"value":[1,"12"]}]}}' ;;
"sum by (service_name)"*exports-legacy-v1*) echo '{"data":{"result":[{"metric":{"service_name":"exports-api"},"value":[1,"5"]}]}}' ;;
"sum("*exports-legacy-v1*) echo '{"data":{"result":[{"metric":{},"value":[1,"7"]}]}}' ;;
*) echo "$empty" ;;
esac
CURL

merged=$(jq -rn 'now - 3600 | todate')
view() {
	local n="$1" state="$2"; shift 2
	jq -n --argjson n "$n" --arg s "$state" --arg m "$merged" --args \
		'{number: $n, title: "pr \($n)", url: "https://example.test/pull/\($n)", state: $s,
		  mergedAt: (if $s == "MERGED" then $m else null end), mergeCommit: {oid: "abc\($n)"},
		  files: [$ARGS.positional[] | {path: .}]}' "$@" >"$FIX/view-$n.json"
}

view 1 MERGED docs/guide.md README.md
view 2 MERGED internal/billing/quota.go
cat >"$FIX/diff-2.diff" <<'D'
diff --git a/internal/billing/quota.go b/internal/billing/quota.go
--- a/internal/billing/quota.go
+++ b/internal/billing/quota.go
@@ -1,3 +1,4 @@
+	slog.Info("quota exhausted, retry after %s", d)
D
view 3 MERGED internal/exports/name.go
cat >"$FIX/diff-3.diff" <<'D'
diff --git a/internal/exports/name.go b/internal/exports/name.go
--- a/internal/exports/name.go
+++ b/internal/exports/name.go
@@ -1,3 +1,3 @@
+	name := "exports-legacy-v1"
D
view 4 MERGED pkg/thing/x.go pkg/thing/x_test.go
cat >"$FIX/diff-4.diff" <<'D'
diff --git a/pkg/thing/x.go b/pkg/thing/x.go
--- a/pkg/thing/x.go
+++ b/pkg/thing/x.go
@@ -1,3 +1,5 @@
-	log.Printf("kept the same string literal")
+	log.Printf("kept the same string literal")
+	// "commented string literal"
+	log.Printf("never logged anywhere %d", n)
+	import "github.com/example/module"
diff --git a/pkg/thing/x_test.go b/pkg/thing/x_test.go
--- a/pkg/thing/x_test.go
+++ b/pkg/thing/x_test.go
@@ -1,3 +1,4 @@
+	t.Run("a test case name here", func(t *testing.T) {})
D
view 5 MERGED pkg/thing/x_test.go
view 6 OPEN pkg/thing/x.go
echo '[{"number":2},{"number":1}]' >"$FIX/list.json"

export PATH="$T/bin:$PATH"
export GRAFANA_URL=https://grafana.example GRAFANA_API_KEY=test-token
export PR_MERGED_HOOK_LOKI_UID=logs PR_MERGED_HOOK_SELECTOR='{cluster="prod"}'
unset PR_MERGED_HOOK_REPO_ROOT PR_MERGED_HOOK_INERT_PATHS

pass=0
check() {
	local name="$1" out="$2" expr="$3"
	if jq -e "$expr" >/dev/null 2>&1 <<<"$out"; then
		echo "✓ $name"; pass=$((pass + 1))
	else
		echo "✗ $name"; printf '%s\n' "$out" | sed 's/^/    /'; exit 1
	fi
}

out=$("$hook" --repo o/r --pr 1 5 6)
check "docs-only and test-only PRs have no observable signal, an open PR is not merged" "$out" \
	'map({pr, hint}) | sort_by(.pr) == [{pr: 1, hint: "no-observable-signal"}, {pr: 5, hint: "no-observable-signal"}, {pr: 6, hint: "not-merged"}]'

out=$("$hook" --repo o/r --pr 2)
check "a new log line seen only since the merge is a signal" "$out" \
	'.[0] | .hint == "signal" and .candidates == [{text: "quota exhausted, retry after", hits: 12, services: {"billing-worker": 12}, preHits: 0, firstSeen: "2025-11-29T07:06:40Z"}] and .crashes == {"billing-worker": {before: 0, since: 0}}'

out=$("$hook" --repo o/r --pr 3)
check "a string also logged before the merge is pre-existing" "$out" \
	'.[0] | .hint == "pre-existing" and .candidates[0].preHits == 7 and .candidates[0].hits == 5'

out=$("$hook" --repo o/r --pr 4)
check "only new, uncommented, non-test, non-import literals are candidates" "$out" \
	'.[0] | .hint == "no-hits" and (.candidates | map(.text)) == ["never logged anywhere"]'

grep -qF '{cluster="prod"} |= "quota exhausted, retry after"' "$CURL_LOG" && { echo "✓ the selector and the candidate reach the LogQL query"; pass=$((pass + 1)); } ||
	{ echo "✗ the selector and the candidate reach the LogQL query"; sed 's/^/    /' "$CURL_LOG"; exit 1; }

out=$("$hook" --repo o/r --since 7d)
check "--since lists merged PRs and returns them sorted by merge time" "$out" \
	'map(.pr) | sort == [1, 2] and length == 2'

out=$("$hook" --repo o/r --pr 2 404)
check "a PR whose check fails comes back as an error row, the others still report" "$out" \
	'(map(select(.pr == 404))[0] | .hint == "error" and (.error | length > 0)) and (map(select(.pr == 2))[0].hint == "signal")'

if err=$(GRAFANA_API_KEY="" "$hook" --repo o/r --pr 2 2>&1); then
	echo "✗ a missing token is refused"; exit 1
fi
[[ "$err" == *"GRAFANA_API_KEY is required"* ]] && { echo "✓ a missing token is refused"; pass=$((pass + 1)); } ||
	{ echo "✗ a missing token is refused"; echo "    $err"; exit 1; }

echo "$pass passed"
