#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

INBOX_STATE=$(mktemp -d "${TMPDIR:-/tmp}/inbox-test.XXXXXX")
export INBOX_STATE INBOX_SLACK_ME=UME INBOX_LINEAR_TEAM=T INBOX_SLACK_CHANNELS=product-questions
export INBOX_CADENCE_LABELS="Ticket,Other ticket" INBOX_CADENCE_LEVELS=P1=1,P2=2,P3=7,P4=7
trap 'rm -rf "$INBOX_STATE"' EXIT
fail=0
now=$(date +%s)
iso() { jq -rn --argjson s "$1" '$s | todate'; }

hook_reply() {
	jq -n --arg s "$1" --arg t "$2" --arg r "$3" \
		'{session_id: $s, tool_name: $t, tool_use_id: ($t + ($r | length | tostring)), tool_response: [{type: "text", text: $r}]}' |
		./inbox.sh capture
}

notifications() {
	jq -n --arg t "$(iso $((now - 300)))" '{notifications: [
		{type: "issueCommentMention", title: "Resync request", subtitle: "alex mentioned you: @me did it run?",
		 url: "https://linear.app/acme/issue/T-1/resync#comment-1", createdAt: $t},
		{type: "pullRequestApproved", title: "[T-2] Refresh tokens", subtitle: "sam approved",
		 url: "https://linear.app/acme/review/t-2-refresh", createdAt: $t}]}'
}

issues() {
	jq -n --arg t "$(iso $((now - 200)))" --arg old "$(iso $((now - 9 * 86400)))" '{issues: [
		{id: "T-1", title: "Resync request", url: "https://linear.app/acme/issue/T-1/resync", updatedAt: $t, status: "In Review"},
		{id: "T-3", title: "Quiet card", url: "https://linear.app/acme/issue/T-3/quiet", updatedAt: $t, status: "Backlog"},
		{id: "T-4", title: "Stale card", url: "https://linear.app/acme/issue/T-4/stale", updatedAt: $old, status: "Done"}]}'
}

cadence() {
	jq -n --arg d3 "$(iso $((now - 3 * 86400 - 60)))" --arg d1 "$(iso $((now - 86400 - 60)))" '{issues: [
		{id: "T-5", title: "Due ticket", url: "https://linear.app/acme/issue/T-5/due", updatedAt: $d3, status: "Backlog", statusType: "backlog", labels: ["Ticket", "P2"], createdBy: "Ana"},
		{id: "T-6", title: "Fresh ticket", url: "https://linear.app/acme/issue/T-6/fresh", updatedAt: $d1, status: "Backlog", statusType: "backlog", labels: ["Ticket", "P3"], createdBy: "Ana"},
		{id: "T-7", title: "Unleveled ticket", url: "https://linear.app/acme/issue/T-7/unleveled", updatedAt: $d1, status: "Todo", statusType: "unstarted", labels: ["Ticket"], createdBy: "Bo"},
		{id: "T-8", title: "Closed ticket", url: "https://linear.app/acme/issue/T-8/closed", updatedAt: $d3, status: "Done", statusType: "completed", labels: ["Ticket"], createdBy: "Bo"},
		{id: "T-9", title: "Asked ticket", url: "https://linear.app/acme/issue/T-9/asked", updatedAt: $d3, status: "Todo", statusType: "unstarted", labels: ["Ticket"], createdBy: "Bo"},
		{id: "T-10", title: "Two levels", url: "https://linear.app/acme/issue/T-10/two", updatedAt: $d1, status: "In Progress", statusType: "started", labels: ["Ticket", "P3", "P1"], createdBy: "Cy"},
		{id: "T-11", title: "Untracked label", url: "https://linear.app/acme/issue/T-11/untracked", updatedAt: $d3, status: "Todo", statusType: "unstarted", labels: ["Bug"], createdBy: "Cy"}]}'
}

search() {
	awk -v now="$now" '{
		while (match($0, /@T[0-9]+@/)) $0 = substr($0, 1, RSTART - 1) (now - substr($0, RSTART + 2, RLENGTH - 3)) substr($0, RSTART + RLENGTH)
		print
	}' testdata/slack-search.txt | jq -Rs '{results: .}'
}

check() {
	if printf '%s\n' "$3" | grep -Eq "$2"; then
		printf 'ok    %s\n' "$1"
	else
		printf 'FAIL  %s -> %s (wanted %s)\n' "$1" "${3:-<nothing>}" "$2"
		fail=1
	fi
}
rows() { printf '%s\n' "$out" | awk -F'\t' -v k="$1" '$2 ~ k'; }

hook_reply S1 mcp__linear__get_notifications "$(notifications)"
check "capture outside a sweep is dropped" '^$' "$(ls "$INBOX_STATE/capture" 2>/dev/null)"

hook_reply_saved_to_file() {
	notifications >"$INBOX_STATE/saved-reply.txt"
	jq -n --arg s "$1" --arg t "$2" --arg p "$INBOX_STATE/saved-reply.txt" \
		'{session_id: $s, tool_name: $t, tool_use_id: "saved", tool_response: "Error: result exceeds maximum allowed tokens. Output has been saved to \($p).\nFormat: JSON"}' |
		./inbox.sh capture
}

./inbox.sh start --since $((now - 3600)) >/dev/null
hook_reply_saved_to_file S1 mcp__linear__get_notifications
hook_reply S1 mcp__linear__list_issues "$(issues)"
hook_reply S1 mcp__linear__list_issues "$(cadence)"
./inbox.sh asked T-9
check "sweep refuses a missing Slack capture" 'no capture for: results' "$(./inbox.sh sweep 2>&1 || true)"

hook_reply S1 mcp__slack__search "$(search)"
hook_reply S2 mcp__slack__search "$(search | jq '.results |= sub("quick question"; "OTHER SESSION")')"
cp -R "$INBOX_STATE" "$INBOX_STATE.view"
view=$(INBOX_STATE="$INBOX_STATE.view" ./inbox.sh sweep)
rm -rf "$INBOX_STATE.view"
out=$(./inbox.sh sweep --tsv)

check "every entry in the default view links its item" '^0$' \
	"$(printf '%s\n' "$view" | awk '{ n++; if ($0 !~ /^- \*\*(yes|due|miss|ask|fyi)\*\* \[.*\]\(https:\/\/[^)]+\)/) bad++ } END { print (n ? bad + 0 : "none") }')"
check "the default view carries the latest update" '@me did it run\?' "$(printf '%s\n' "$view" | grep -F '**yes** [T-1 ')"
check "brackets in a title are escaped inside the link text" '1' \
	"$(printf '%s\n' "$view" | grep -cF '\[T-2\] Refresh tokens](https://linear.app/acme/review/t-2-refresh)')"

check "one row per card across Linear inbox, issues and Slack bot DM" '^1$' "$(rows '^T-1 ' | wc -l | tr -d ' ')"
check "card row keeps the mention, the actor and the status" \
	$'^linear\\+slack\tT-1 Resync request\talex\t.*\tyes\tIn Review\t@me did it run\\?' "$(rows '^T-1 ')"
check "review approval is fyi under its card id" $'^linear\tT-2 .*\tsam\t.*\tfyi' "$(rows '^T-2 ')"
check "assigned card with activity and no mention is fyi" $'\tfyi\tBacklog\t' "$(rows '^T-3 ')"
check "card updated before the window is left out" '^$' "$(rows '^T-4 ')"
check "thread reply mentioning me waits on me" $'^slack\t#errors\tAlex Doe\t.*\tyes\t' "$(rows '^#errors')"
check "my own reply is not a row" '^$' "$(printf '%s\n' "$out" | grep 'my own reply' || true)"
check "a DM waits on me without a mention" $'^slack\tDM\tSam Roe\t.*\tyes\t' "$(rows '^DM$')"
check "a question in a watched channel is ask, after what waits on me" $'^slack\t#product-questions\tPat Poe\t.*\task\t' "$(rows '^#product-questions')"
check "a tracked card quiet past its level's cadence is due" $'^linear\tT-5 Due ticket\tAna\t.*\tdue\tBacklog\tP2 · quiet 3d, cadence 2d\t' "$(rows '^T-5 ')"
check "a tracked card inside its cadence is left out" '^$' "$(rows '^T-6 ')"
check "a tracked card without a level asks its filer" $'\tmiss\tTodo\tno level label \\(P1/P2/P3/P4\\): ask Bo for it\t' "$(rows '^T-7 ')"
check "a closed tracked card is left out" '^$' "$(rows '^T-8 ')"
check "a card already asked about is left out" '^$' "$(rows '^T-9 ')"
check "the strictest of two levels sets the cadence" $'\tdue\t.*\tP1 · quiet 1d, cadence 1d\t' "$(rows '^T-10 ')"
check "a card without a tracked label is left out" '^$' "$(rows '^T-11 ')"
check "rows sort yes, due, miss, then ask" '^yes yes yes due due miss ask' "$(printf '%s\n' "$out" | awk -F'\t' 'NR > 1 { printf "%s ", $5 }')"
check "another session's capture is ignored" '^$' "$(printf '%s\n' "$out" | grep 'OTHER SESSION' || true)"
check "sweep records the window start as last run" "^($now|$((now + 1)))$" "$(cat "$INBOX_STATE/last-run")"
check "start prints a search per watched channel" 'query="in:#product-questions"' "$(./inbox.sh start)"
check "start prints a Linear call per tracked label" '^2$' "$(./inbox.sh start | grep -cE 'label="(Ticket|Other ticket)" team=T ')"
check "the next start opens from the last run" "\\(($now|$((now + 1)))\\)" "$(./inbox.sh start | head -1)"

exit "$fail"
