#!/usr/bin/env bash
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
PRS="$HERE/../../pr/scripts/prs.sh"
MAIN=$(git worktree list --porcelain 2>/dev/null | sed -n '1s/^worktree //p') || MAIN=""
WS="${PR_WORKSPACE_ROOT:-$(dirname "${MAIN:-$PWD/.}")}"
DIR="${PR_PLAN_DIR:-$HOME/.agents/plans}"
STALE_DAYS="${PR_PLAN_STALE_DAYS:-7}"
SID="${PR_SESSION_ID:-${AGENT_SESSION_ID:-}}"
CARD_RE='[A-Z]+-[0-9]+'
KEEP_EARLIER=50
HERE_TAG='YOU-ARE-HERE'

# WHY: in a UTF-8 locale GNU grep drops lines with a byte that isn't UTF-8, and BSD sed stops at them.
grep() { LC_ALL=C command grep "$@"; }
sed()  { LC_ALL=C command sed "$@"; }

cats_check() {
    local who="$1" f="$2" miss="" sec n_here bad
    for sec in Case Approach Target; do
        grep -qE "^## $sec( - $HERE_TAG)?[[:space:]]*$" "$f" || miss="$miss $sec"
    done
    [[ -z "$miss" ]] || { echo "$who: body is not CATS — missing section(s):$miss" >&2
                          echo "              start from '$0 template'" >&2; return 1; }
    n_here=$({ grep -cE "^#{2,4} .* - ${HERE_TAG}[[:space:]]*$" "$f" || true; })
    if [[ "$n_here" != 1 ]]; then
        echo "$who: exactly one heading, '##' to '####', must end in ' - $HERE_TAG'" >&2
        echo "              (found $n_here) — it marks where the work is now; move it as the plan advances" >&2
        return 1
    fi
    if bad=$(grep -nE '^###+ ' "$f" | grep -vE "^[0-9]+:####? (${CARD_RE}|\(no card\)) " ); then
        echo "$who: every '###' under ## Approach is a slice's child CATS, every '####' a" >&2
        echo "              slice of that one, and nothing nests deeper. Each starts with its" >&2
        echo "              card id — '### ABC-123 — <slice>' — or with '(no card) — <slice>'" >&2
        echo "              for work that has none. Found:" >&2
        sed 's/^/                /' <<<"$bad" >&2
        return 1
    fi
    if bad=$(deferred_of "$f" | grep -vE '^- When [^:]+: .'); then
        echo "$who: every item under ## Deferred says what brings it back:" >&2
        echo "              '- When <what makes it relevant>: <what to do>'. Found:" >&2
        sed 's/^/                /' <<<"$bad" >&2
        return 1
    fi
}

deferred_of() { awk '/^## /{ on = /^## Deferred/ } on && /^[-*] /' "$1"; }

if [[ "${1:-}" == "check" ]]; then
    f=$(mktemp); trap 'rm -f "$f"' EXIT
    if [[ -n "${2:-}" ]]; then cat "$2" > "$f"; else cat > "$f"; fi
    cats_check "plan check" "$f"
    exit $?
fi

if [[ "${1:-}" == "template" ]]; then
    cat "$HERE/../reference/plan-template.md"
    exit 0
fi

if [[ "${1:-}" == "--self-test" ]]; then
    d=$(mktemp -d); trap 'rm -rf "$d"' EXIT
    mkdir "$d/tmp"; export TMPDIR="$d/tmp"
    export PR_SESSION_ID=self-test-a
    fail() { echo "plan self-test FAILED: $1" >&2; exit 1; }
    good=$'## Case\nc\n\n## Approach\n### ABC-1 — slice one - YOU-ARE-HERE\nCase: x\nTarget: y\n\n## Target\nt\n'

    p() { PR_PLAN_DIR="$d" "$0" "$@"; }
    b() { PR_SESSION_ID=self-test-b p "$@"; }
    resave() { local c; c=$(p open --task "$1" 2>/dev/null); { head -1 "$c"; cat; } | p save --task "$1"; }

    printf '%s' "$good" | PR_PLAN_DIR="$d" "$0" save --task t --repos api >/dev/null
    grep -q 'slice one' "$d/t.md" || fail "body not written"
    grep -qx 'cards: ABC-1' "$d/t.md" || fail "cards not derived from headings: $(grep '^cards:' "$d/t.md")"

    printf '## Case\nonly a case\n' | resave t >/dev/null 2>&1 \
        && fail "accepted a body with no Approach/Target"
    grep -q 'slice one' "$d/t.md" || fail "refused save damaged the stored plan"
    printf '## Case\nonly a case\n' | "$0" check >/dev/null 2>&1 && fail "check accepted a body that is not CATS"
    printf '%s' "$good" | "$0" check >/dev/null 2>&1 || fail "check refused a CATS body"

    printf '## Case\nc\n\n## Approach\n### (no card) — tooling slice - YOU-ARE-HERE\nCase: x\n\n## Target\nt\n' \
        | PR_PLAN_DIR="$d" "$0" save --task nc >/dev/null || fail "rejected the (no card) form"
    PR_PLAN_DIR="$d" "$0" show --task nc | grep -q 'no card — this plan is the only record' \
        || fail "(no card) slice not rendered"
    grep -qx 'cards: ' "$d/nc.md" || fail "(no card) leaked into the cards list"

    printf '## Case\nc\n\n## Approach\n### some slice - YOU-ARE-HERE\n\n## Target\nt\n' \
        | resave t >/dev/null 2>&1 \
        && fail "accepted a child heading with no card id"

    printf '## Case\nc\n\n## Approach\n### ABC-1 — slice one\n\n## Target\nt\n' \
        | resave t >/dev/null 2>&1 \
        && fail "accepted a body with no YOU-ARE-HERE"
    printf '## Case - YOU-ARE-HERE\nc\n\n## Approach\n### ABC-1 — slice one - YOU-ARE-HERE\n\n## Target\nt\n' \
        | resave t >/dev/null 2>&1 \
        && fail "accepted two YOU-ARE-HERE tags"
    printf '## Case\nc\n\n## Approach - YOU-ARE-HERE\n### ABC-1 — slice one\n\n## Target\nt\n' \
        | PR_PLAN_DIR="$d" "$0" save --task sec >/dev/null || fail "rejected the tag on a ## section heading"
    out=$(PR_PLAN_DIR="$d" "$0" show --task t)
    grep -q '^here  *ABC-1 — slice one$' <<<"$out" || fail "show did not print the tag"
    grep -q '^### ABC-1 — slice one  ◀ YOU ARE HERE$' <<<"$out" || fail "show did not mark the tagged heading"

    PR_PLAN_DIR="$d" "$0" save --task t --repos web </dev/null >/dev/null
    grep -q 'slice one' "$d/t.md" || fail "empty stdin wiped the body"
    grep -qx 'repos: api web' "$d/t.md" || fail "repos not merged"
    [[ $(grep -c '^created:' "$d/t.md") == 1 ]] || fail "frontmatter duplicated across saves"

    c1=$(grep '^created:' "$d/t.md")
    PR_PLAN_DIR="$d" "$0" save --task t </dev/null >/dev/null
    [[ "$(grep '^created:' "$d/t.md")" == "$c1" ]] || fail "created was overwritten"

    sed -i.bak "s/^updated: .*/updated: 2000-01-01T00:00:00Z/" "$d/t.md"; rm -f "$d"/*.bak
    PR_PLAN_DIR="$d" "$0" list | grep -q STALE || fail "old plan not marked STALE"
    PR_PLAN_DIR="$d" PR_PLAN_STALE_DAYS=99999 "$0" list | grep -q fresh || fail "PR_PLAN_STALE_DAYS ignored"

    b list | grep -q '^nc ' && fail "another session's plan leaked into list"
    b show >/dev/null 2>&1 && fail "show fell back to another session's plan"
    b list --all | grep -q '^nc ' || fail "list --all hid another session's plan"
    b show --task nc | grep '^plan  *nc$' >/dev/null || fail "--task could not reach another session's plan"

    p ignore --task nc >/dev/null
    p list | grep -q '^nc ' && fail "ignored plan still listed"
    p list --all | grep -q '^nc .*ignored' || fail "list --all did not mark the ignored plan"
    p show --task nc >/dev/null 2>&1 && fail "--task opened an ignored plan"
    printf '%s' "$good" | p save --task nc >/dev/null 2>&1 && fail "save took on an ignored plan"
    b list --all | grep -q '^nc .*ignored' && fail "ignore leaked to another session"
    p unignore --task nc >/dev/null
    p list | grep -q '^nc ' || fail "unignore did not restore the plan"

    rc=0; p archive --task nc >/dev/null || rc=$?
    [[ $rc == 3 && -f "$d/nc.md" ]] || fail "archive without --confirm acted (rc=$rc)"
    p archive --task nc --confirm >/dev/null
    p list --all | grep -q '^nc ' && fail "archived plan shown by list --all"
    p list --archived | grep -q '^nc ' || fail "list --archived missed the archived plan"
    p show --task nc >/dev/null 2>&1 && fail "--task opened an archived plan without --archived"
    p show --task nc --archived | grep '^plan  *nc$' >/dev/null || fail "--archived could not open the archived plan"
    printf '%s' "$good" | p save --task nc >/dev/null 2>&1 && fail "save shadowed an archived plan"
    p unarchive --task nc >/dev/null
    [[ -f "$d/nc.md" ]] || fail "unarchive did not restore the plan"

    PR_SESSION_ID= AGENT_SESSION_ID= p list >/dev/null 2>&1 && fail "ran without a session id"

    printf '%s\n## Deferred\n- When ABC-2 starts: do x\n  at a.go:3\n- When asked: y\n\n## Story\n- not counted\n' "$good" \
        | p save --task df >/dev/null || fail "refused deferred items that say when"
    out=$(p show --task df); grep -q '^deferred 2 waiting' <<<"$out" || fail "show did not count the deferred items"
    out=$(p show --task sec); grep -q '^deferred' <<<"$out" && fail "show counted deferred items where there are none"
    printf '%s\n## Deferred\n- some day\n' "$good" | resave df >/dev/null 2>&1 \
        && fail "accepted a deferred item that says no when"
    nested=$'## Case\nc\n\n## Approach\n### (no card) — outer\nCase: o\n#### ABC-7 — inner one - YOU-ARE-HERE\nCase: i\n#### (no card) — inner two\nCase: j\n### (no card) — last slice\nCase: k\n\n## Target\nt\n'
    printf '%s' "$nested" | p save --task ne | grep 'ABC-7' >/dev/null || fail "a nested card was not declared"
    out=$(p show --task ne); grep -q '^here     ABC-7 — inner one$' <<<"$out" || fail "a nested heading can't hold the tag"
    grep -A1 '^#### ABC-7' <<<"$out" | grep -q 'todo' || fail "show gave a nested card no state"
    [[ $(grep -c 'no card — this plan' <<<"$out") == 2 ]] || fail "show marked nested slices without a card"
    out=$(p show --task ne --part OUTER); grep -q 'inner two' <<<"$out" || fail "--part left out what is nested"
    grep -q 'last slice\|^## Target' <<<"$out" && fail "--part ran on into the next heading"
    p show --task ne --part 'inner one' | grep -q 'inner two' && fail "--part ran on into a sibling"
    p show --task ne --part nowhere >/dev/null 2>&1 && fail "--part accepted a heading that isn't there"
    printf '%s' "${nested/'#### (no card)'/'##### (no card)'}" | resave ne >/dev/null 2>&1 && fail "accepted a third level"
    printf '%s' "${nested/'#### (no card)'/'#### loose'}" | resave ne >/dev/null 2>&1 && fail "accepted a nested slice that names no card"
    out=$(p archive --task df) || true; grep -q '2 deferred' <<<"$out" || fail "archive did not mention the deferred items"

    two=$'## Case\nc\n\n## Approach\n### (no card) — one - YOU-ARE-HERE\nCase: x\n\n## Target\nt\n'
    printf '%s' "$two" | p save --task sh >/dev/null
    c1=$(p open --task sh 2>/dev/null); c2=$(b open --task sh 2>/dev/null)
    [[ "$c1" != "$c2" ]] || fail "two agents were given the same copy"
    echo 'from a' >> "$c1"; echo 'from b' >> "$c2"
    p save --task sh --file "$c1" >/dev/null || fail "refused a copy of the current plan"
    [[ ! -e "$c1" ]] || fail "a saved copy was left to be saved again"
    err=$(b save --task sh --file "$c2" 2>&1) && fail "a copy from before another save overwrote it"
    grep -q '^+from a$' <<<"$err" || fail "the refusal does not show what was saved meanwhile"
    grep -q 'open --task sh' <<<"$err" || fail "the refusal does not say how to go on"
    grep -q 'from a' "$d/sh.md" && ! grep -q 'from b' "$d/sh.md" || fail "the refused save changed the plan"
    [[ -s "$c2" ]] || fail "the refused copy was thrown away"
    c3=$(b open --task sh 2>/dev/null); echo 'from b' >> "$c3"
    b save --task sh --file "$c3" >/dev/null || fail "refused after opening again"
    grep -q 'from a' "$d/sh.md" && grep -q 'from b' "$d/sh.md" || fail "a change was lost"
    grep -q '<!-- plan ' "$d/sh.md" && fail "the line with the version got into the plan"
    c1=$(p open --task sh 2>/dev/null); cp "$c1" "$d/held"; p save --task sh --file "$c1" >/dev/null || fail "refused an unchanged copy"
    echo one >> "$d/held"; p save --task sh --file "$d/held" >/dev/null || fail "refused a copy of the same version"
    echo two >> "$d/held"; p save --task sh --file "$d/held" >/dev/null 2>&1 && fail "the same session overwrote with the copy it held"

    printf '%s' "$two" | p save --task sh >/dev/null 2>&1 && fail "overwrote a plan with text that names no version"
    p show --task sh | p save --task sh >/dev/null 2>&1 && fail "saved what show prints"
    c1=$(p open --task t 2>/dev/null); p save --task sh --file "$c1" >/dev/null 2>&1 && fail "saved the copy of another plan"
    p save --task sh --repos web </dev/null >/dev/null || fail "--repos alone needs no copy"
    p save --task sh --file "$d/sh.md" >/dev/null || fail "refused the plan as it stands"
    n=$(wc -l < "$d/sh.md"); p save --task sh </dev/null >/dev/null; p save --task sh </dev/null >/dev/null
    [[ $(wc -l < "$d/sh.md") == "$n" ]] || fail "the plan grows with each save"

    c1=$(p open --task fresh 2>/dev/null); c2=$(b open --task fresh 2>/dev/null)
    grep -q '^## Approach' "$c1" || fail "open gave no template for a new plan"
    for c in "$c1" "$c2"; do { head -1 "$c"; printf '%s\n%s\n' "$two" "$c"; } > "$d/new" && mv "$d/new" "$c"; done
    p save --task fresh --file "$c1" >/dev/null || fail "refused a new plan"
    b save --task fresh --file "$c2" >/dev/null 2>&1 && fail "two sessions made the same new plan, and the second overwrote it"

    c1=$(p open --task fresh 2>/dev/null); mv "$d/fresh.md" "$d/moved"
    p save --task fresh --file "$c1" >/dev/null 2>&1 && fail "a copy brought back a plan that is gone"
    mv "$d/moved" "$d/fresh.md"; c1=$(p open --task fresh 2>/dev/null); head -1 "$c1" > "$d/new"
    p save --task fresh --file "$d/new" >/dev/null 2>&1 && fail "took an emptied copy for a save without a body"
    p ignore --task fresh >/dev/null; p open --task fresh >/dev/null 2>&1 && fail "open opened an ignored plan"
    p unignore --task fresh >/dev/null; p archive --task fresh --confirm >/dev/null
    p open --task fresh >/dev/null 2>&1 && fail "open opened an archived plan"

    for i in 1 2 3 4 5 6; do c=$(p open --task sh 2>/dev/null); echo "race $i" >> "$c"; echo "$c"; done > "$d/copies"
    while read -r c; do { p save --task sh --file "$c" >/dev/null 2>&1 && echo won >> "$d/won" || true; } & done < "$d/copies"
    wait
    [[ $(grep -c won "$d/won") == 1 && $(grep -c '^race' "$d/sh.md") == 1 ]] || fail "of six saves at once from one version, not exactly one went through"

    c1=$(p open --task t 2>/dev/null); tbody=$(tail -n +2 "$c1"); printf '%s\n' "$tbody" | p save --task t2 >/dev/null
    { head -1 "$c1"; echo "$tbody"; echo more; } | p save --task t2 >/dev/null 2>&1 && fail "saved a copy of a plan with the same text"
    c1=$(p open --task sh 2>/dev/null); grep -v 'from a' "$c1" > "$d/new"; cat "$d/new" > "$c1"
    out=$(p save --task sh --file "$c1"); grep -q '^  - from a$' <<<"$out" || fail "save did not show the line it removed"
    [[ ! -e "$c1.before" && ! -e "$(dirname "$c1")" ]] || fail "a save left its copy's folder behind"

    hold() { python3 -c 'import fcntl, os, sys, time; f = open(sys.argv[1], "a"); fcntl.flock(f, 2); print("held", flush=True)
while os.path.exists(sys.argv[2]): time.sleep(0.02)' "$d/.lock" "$d/hold"; }
    during() { touch "$d/hold"; hold > "$d/held.out" & until [[ -s "$d/held.out" ]]; do sleep 0.02; done; "$@" > "$d/late" 2>&1 & sleep 0.4; rm "$d/held.out"; }
    c1=$(p open --task sh 2>/dev/null); echo first >> "$c1"
    during p save --task sh --file "$c1"; echo second >> "$c1"; rm "$d/hold"; wait
    grep -q '^first$' "$d/sh.md" && grep -q '^second$' "$c1" || fail "an edit made during the save was thrown away"
    grep -q 'not in the plan' "$d/late" || fail "save said nothing about an edit it missed"
    for cmd in ignore unignore "archive --confirm" unarchive; do
        during p $cmd --task t2; [[ ! -s "$d/late" ]] || fail "$cmd did not wait for the lock"; rm "$d/hold"; wait
        [[ -s "$d/late" ]] || fail "$cmd never finished"
    done
    during eval 'printf "%s" "$two" | p save --task t2'; mkdir -p "$d/archive"; mv "$d/t2.md" "$d/archive/"; rm "$d/hold"; wait
    [[ ! -e "$d/t2.md" ]] || fail "save made a second plan next to one archived meanwhile"

    printf '%s- old note\n' "$two" | p save --task kept >/dev/null
    c1=$(p open --task kept 2>/dev/null); out=$({ head -1 "$c1"; printf '%s' "$two"; } | p save --task kept)
    grep -q '^  - - old note$' <<<"$out" || fail "a save from stdin did not show the line it removed"
    eval "set -- $(sed -n 's/^the plan as it was before: //p' <<<"$out")"; grep -q 'old note' "$1" || fail "the text from before is not where save says"
    { printf '%s' "$two"; for i in $(seq 70); do echo "- note $i"; done; } > "$d/many"
    c1=$(p open --task kept 2>/dev/null); out=$({ head -1 "$c1"; cat "$d/many"; } | p save --task kept); grep -q 'removed' <<<"$out" && fail "save reports lines removed when it only added"
    c1=$(p open --task kept 2>/dev/null); out=$({ head -1 "$c1"; printf '%s' "$two"; } | p save --task kept)
    grep -q 'and 10 more$' <<<"$out" || fail "a long list of removed lines was cut without saying so"
    touch "$d/.earlier/kept/"2000010{1,2,3,4,5,6,7}T00000{0,1,2,3,4,5,6,7}Z-x.md
    c1=$(p open --task kept 2>/dev/null); sed 's/^t$/tt/' "$c1" > "$d/new"; p save --task kept --file "$d/new" >/dev/null
    [[ $(find "$d/.earlier/kept" -type f | wc -l | tr -d ' ') == 50 ]] || fail "earlier texts pile up"
    [[ $(grep -l 'old note' "$d/.earlier/kept/"2* | wc -l | tr -d ' ') == 1 ]] || fail "the newest earlier texts were thrown away"
    awk 'NR > 9 { $0 = $0 "\r" } { print }' "$d/kept.md" > "$d/new"; cat "$d/new" > "$d/kept.md"
    c1=$(p open --task kept 2>/dev/null); echo '- new' >> "$c1"
    out=$(p save --task kept --file "$c1"); grep -q removed <<<"$out" && fail "CRLF in the plan counts as every line removed"
    awk 'NR > 9 { $0 = $0 "\r" } { print }' "$d/kept.md" > "$d/new"; cat "$d/new" > "$d/kept.md"
    out=$(p save --task kept --repos y </dev/null); grep -q removed <<<"$out" && fail "CRLF in the plan counts as every line removed by --repos"
    printf 'a\000b\nB-note\n' >> "$d/kept.md"; c1=$(p open --task kept 2>/dev/null); grep -v B-note "$c1" > "$d/new"
    out=$(p save --task kept --file "$d/new"); grep -q B-note <<<"$out" || fail "a NUL byte in the plan hid the lines a save removed"
    printf '%s' "$two" | p save --task stuck >/dev/null; echo x > "$d/.earlier/stuck"; cp "$d/stuck.md" "$d/wanted"
    c1=$(p open --task stuck 2>/dev/null); sed 's/^t$/tt/' "$c1" > "$d/new"
    err=$(p save --task stuck --file "$d/new" 2>&1) && fail "saved without keeping the text from before"
    grep -q 'nothing was saved' <<<"$err" && cmp -s "$d/stuck.md" "$d/wanted" || fail "a save that can't keep the text from before left the plan unclear"
    [[ -z $(find "$d" -maxdepth 1 -name '.save.*') ]] || fail "a refused save left a file behind"
    c1=$(p open --task kept 2>/dev/null); sed 's/^### (no card) — one/### ABC-9 — one/' "$c1" > "$d/new"; printf 'q\000w caf\351\n' >> "$d/new"
    p save --task kept --file "$d/new" >/dev/null; grep -qx 'cards: ABC-9' "$d/kept.md" || fail "odd bytes in the plan hid its cards"
    mkdir "$d/t m p"; out=$(TMPDIR="$d/t m p" p open --task kept 2>&1); c1=$(head -1 <<<"$out")
    (eval "set -- ${out##* --file }"; [[ "$1" == "$c1" ]]) || fail "the command that open prints breaks on a space"
    mkdir "$d/bin"; for t in bash env awk sed grep cat cp mv mkdir mktemp dirname basename date tr cut head tail wc rm paste sort; do ln -s "$(command -v $t)" "$d/bin/$t"; done
    for t in git python3; do
        err=$(PATH="$d/bin" p save --task kept --repos x </dev/null 2>&1) && fail "saved without $t"
        grep -q "needs $t" <<<"$err" || fail "does not say that $t is missing"
        ln -s "$(command -v $t)" "$d/bin/$t"
    done

    self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0"); mkdir "$d/broken" "$d/deleted"; echo 'gitdir: /nowhere' > "$d/broken/.git"
    for at in broken deleted; do
        (cd "$d/$at"; [[ "$at" == broken ]] || rmdir "$d/deleted"
         c=$(PR_PLAN_DIR="$d" "$self" open --task sh 2>/dev/null) && echo "from $at" >> "$c" && PR_PLAN_DIR="$d" "$self" save --task sh --file "$c" >/dev/null 2>&1) \
            || fail "could not save from a $at folder"
    done
    c1=$(p open --task sh 2>/dev/null); printf 'caf\351 log\n```\n<!-- plan q at 0123456789ab -->\n```\n' >> "$c1"; p save --task sh --file "$c1" >/dev/null
    c1=$(p open --task sh 2>/dev/null); echo last >> "$c1"; p save --task sh --file "$c1" >/dev/null
    grep -q "$(printf 'caf\351 log')" "$d/sh.md" || fail "a line that isn't UTF-8 was dropped"
    grep -q '^<!-- plan q at' "$d/sh.md" || fail "a version line quoted in the plan was dropped"
    printf '\n\n' >> "$d/sh.md"; p save --task sh --repos api </dev/null >/dev/null || fail "blank lines at the end stop a save of --repos"
    for at in 'a b' crlf; do
        for round in 1 2; do
            c=$(p open --task "$at" 2>/dev/null); [[ $round == 2 ]] || { { head -1 "$c"; printf '%s' "$two"; } > "$d/new"; cat "$d/new" > "$c"; }
            echo "round $round" >> "$c"; [[ "$at" != crlf ]] || { awk '{ printf "%s\r\n", $0 }' "$c" > "$d/new"; cat "$d/new" > "$c"; }
            p save --task "$at" --file "$c" >/dev/null || fail "could not save '$at', round $round"
        done
        grep -q '<!-- plan' "$d/$at.md" && fail "the version line of '$at' got into the plan"
    done
    grep -q "$(printf '\r')" "$d/crlf.md" && fail "a copy with CRLF turned the plan into CRLF"
    err=$(p open --task a/b 2>&1) || true; grep -q "can't be a file name" <<<"$err" || fail "took a name with a slash"
    err=$(p save --task sh --file "$d/none" 2>&1) || true; grep -q "can't read" <<<"$err" || fail "took a file that isn't there"
    c1=$(p open --task sh 2>/dev/null); printf '\n\n- a\n  \n\n\t- b $HOME %%s \\n\n' >> "$c1"; tail -n +2 "$c1" > "$d/wanted"
    p save --task sh --file "$c1" >/dev/null; sed '1,/^---$/d' "$d/sh.md" | sed 1d | cmp -s - "$d/wanted" \
        || fail "the plan isn't what the copy said, to the letter"

    "$0" template | grep -q '^## Approach$' || fail "template is not CATS"
    echo "plan self-test ok"
    exit 0
fi

usage() {
    cat <<'EOF'
plan.sh — the local working plan for a task, in CATS, and the tracking record
for every card, branch and PR under it.

Usage:
  plan.sh template
  plan.sh check     [file]   (or body on stdin; exit 1 if not CATS, saves nothing)
  plan.sh open      --task <slug>       (prints the path of a copy to edit)
  plan.sh save      --task <slug> [--repos a,b] [--file f]   (or body on stdin)
  plan.sh show      [--task <slug> [--archived]] [--part <text in a heading>]
  plan.sh list      [--all | --archived]
  plan.sh refresh   [--task <slug>]
  plan.sh ignore    --task <slug>
  plan.sh unignore  --task <slug>
  plan.sh archive   --task <slug> [--confirm]
  plan.sh unarchive --task <slug>
  plan.sh --self-test

Plans live outside any repo, one markdown file per task in $PR_PLAN_DIR
(default ~/.agents/plans). They are local; the issue tracker is the outward
record and nothing here is uploaded to it.

Changing a plan: 'open' writes a copy of the plan as it is now and prints its
path. Edit that file, then 'save --file <path>', which uses the copy up; the next
change starts with 'open' again. save prints the lines of the plan it removed,
and where the text from before is kept (the last 50 per plan). The copy's first line says which version it
came from. save refuses it when the plan was saved since, shows what changed,
and leaves both as they are. Never save text kept from an earlier read.

Shape: the body is CATS, like the card and the PR (see 'plan.sh template').
Under the Approach section, each slice is a level-3 heading
'ABC-123 — <slice>' followed by its own Case/Target/Story lines. That heading
is the only thing that declares a card, so the plan cannot list a card it has
not thought about. Work with no card takes '(no card) — <slice>'. A slice too
big for one Case nests its own slices one level down, as '####' headings of the
same form. show --part prints one heading and what is under it.

Position: exactly one heading, '##' to '####', ends in ' - YOU-ARE-HERE' — where
the work is now. save refuses none or more than one. Move it when the plan
advances; show prints it on the 'here' line and marks the heading.

Deferred: what is put off goes under '## Deferred', one '- When <what makes it
relevant>: <what to do>' per item. show counts them; save refuses one without
a When. Keep nothing in memory instead.

No redundancy: a slice holds only why it exists and what settles it. Branch,
PR number, checks and landed state are derived at show time from prs.sh and
git and printed under the heading. Never type a PR number into a plan.

Repos named by --repos are directories under $PR_WORKSPACE_ROOT (default: the
directory holding the current repo's main checkout).

Scope: without --task a session sees only plans its own saves recorded it in.
--task reaches any plan; a save then takes it on. list --all is every live plan.
ignore: hidden from this session everywhere except list --all, where it is marked.
archive: hidden from every session, list --all included. Needs --confirm, which
an agent passes only after the user said yes. Only --archived reaches it.

Staleness: a plan not saved for $PR_PLAN_STALE_DAYS days (default 7) is STALE.
show refuses to present it as current; refresh says how far the repos moved;
only save clears it, because the re-evaluation is the point. Part of that
re-evaluation is the tag: check each card's tracker state and move it.

Session id: $PR_SESSION_ID (falls back to $AGENT_SESSION_ID). Required.
EOF
}

CMD="${1:-}"; [[ "$#" -gt 0 ]] && shift || true
[[ "$CMD" == "-h" || "$CMD" == "--help" ]] && { usage; exit 0; }
TASK=""; REPOS=""; BODYFILE=""; ALL=""; ARCHIVED=""; CONFIRM=""; PART=""
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --task) TASK="$2"; shift 2 ;;
        --repos) REPOS="$2"; shift 2 ;;
        --file) BODYFILE="$2"; shift 2 ;;
        --part) PART="$2"; shift 2 ;;
        --all) ALL=1; shift ;;
        --archived) ARCHIVED=1; shift ;;
        --confirm) CONFIRM=1; shift ;;
        --session) echo "plan: --session is gone; plans are scoped to the current session — 'list --all' for the rest" >&2; exit 2 ;;
        --cards) echo "plan: --cards is gone; declare a card with a '### $CARD_RE — …' heading under ## Approach" >&2; exit 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "plan: unknown arg $1" >&2; exit 2 ;;
    esac
done
[[ -n "$SID" ]] || { echo "plan: no session id (PR_SESSION_ID) — plans are session-scoped, refusing to guess" >&2; exit 2; }
ARCH="$DIR/archive"
PDIR="$DIR"; [[ -n "$ARCHIVED" ]] && PDIR="$ARCH"

mkdir -p "$DIR"
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT

now()   { date -u +%Y-%m-%dT%H:%M:%SZ; }
epoch() { date -j -u -f "%Y-%m-%dT%H:%M:%SZ" "$1" +%s 2>/dev/null || date -u -d "$1" +%s 2>/dev/null || echo 0; }
days_since() { local e; e=$(epoch "$1"); [[ "$e" == 0 ]] && { echo 9999; return; }; echo $(( ( $(date -u +%s) - e ) / 86400 )); }
file_for() { echo "$PDIR/$1.md"; }
need_task() { [[ -n "$TASK" ]] || { echo "plan $CMD: --task <slug> is required" >&2; exit 2; }
              [[ "$TASK" != */* && "$TASK" != .* ]] || { echo "plan $CMD: '$TASK' can't be a file name — use letters, digits and dashes" >&2; exit 2; }; }

fm() {
    [[ -f "$2" ]] || return 0
    awk -v k="$1" '
        /^---[[:space:]]*$/ { n++; if (n == 2) exit; next }
        n == 1 { i = index($0, ":")
                 if (i > 0 && substr($0, 1, i-1) == k) {
                     v = substr($0, i+1); sub(/^[[:space:]]+/, "", v); print v; exit } }' "$2"
}
body_of() { awk '/^---[[:space:]]*$/ { n++; if (n <= 2) next } n >= 2' "$1" | tr -d '\r\000' | trim; }
trim() { LC_ALL=C awk 'NF { printf "%s", blank; blank = ""; print; on = 1; next } on { blank = blank $0 "\n" }'; }
quoted() { printf '%q' "$1"; }
need_tools() {
    local t
    for t in git python3; do
        command -v "$t" >/dev/null || { echo "plan $CMD: needs $t, which isn't installed — nothing was changed" >&2; exit 1; }
    done
}
# WHY: from / and without GIT_*, because the current folder can be a pruned worktree, or a repo with other hashes.
version_of() { (cd / && env -u GIT_DIR -u GIT_DEFAULT_HASH git hash-object --stdin) | cut -c1-12; }
live_version() { if [[ -f "$1" ]]; then body_of "$1" | version_of; else echo new; fi; }
MARK_RE='^<!-- plan (.+) at ([0-9a-f]{12}|new) -->$'
# WHY: flock(2) belongs to the open file, so bash keeps the lock that python takes on fd 9, and macOS has no flock command.
lock_plans() {
    need_tools
    exec 9>>"$DIR/.lock"
    (cd / && python3 -c 'import fcntl; fcntl.flock(9, fcntl.LOCK_EX)') || { echo "plan $CMD: could not lock $DIR — nothing was changed" >&2; exit 1; }
}
union() { tr ', ' '\n\n' <<<"$1 $2" | awk 'NF && !seen[$0]++' | paste -sd' ' -; }
# WHY: `|| true` — a plan whose slices are all `(no card)` has no cards, and grep exiting 1
# would take set -e down with it.
cards_in() { { grep -oE "^####? (${CARD_RE})" "$1" 2>/dev/null || true; } | awk '{print $2}' | awk '!seen[$0]++' | paste -sd' ' -; }
here_of() { sed -nE "s/^#{2,4} (.*) - ${HERE_TAG}[[:space:]]*$/\1/p" "$1" | head -1; }
part_of() {
    awk -v want="$2" '
        /^##+ / { n = index($0, " ") - 1
                  if (on && n <= level) exit
                  if (!on && index(tolower($0), tolower(want))) { on = 1; level = n } }
        on' "$1"
}
without() { tr ' ' '\n' <<<"$1" | awk -v x="$2" 'NF && $0 != x' | paste -sd' ' -; }
ignored() { [[ " $(fm ignored "$1") " == *" $SID "* ]]; }
mine()    { [[ " $(fm sessions "$1") " == *" $SID "* ]] && ! ignored "$1"; }
set_fm() {
    local tmp; tmp=$(mktemp "$DIR/.save.XXXXXX")
    awk -v k="$1" -v v="$2" '
        /^---[[:space:]]*$/ { n++; if (n == 2 && !done) print k ": " v; print; next }
        n == 1 && index($0, k ":") == 1 { if (!done) print k ": " v; done = 1; next }
        { print }' "$3" > "$tmp" && mv "$tmp" "$3"
}

# The text to save doesn't start from the plan as it is. Say what changed and how to go on; change nothing.
refuse_old() {
    {
        if [[ -z "$from" ]]; then
            echo "plan save: '$TASK' exists, and this text doesn't say which version of it you changed."
        elif [[ "$from" != "<!-- plan $TASK at "* ]]; then
            echo "plan save: this is a copy of another plan: $from"
        elif [[ "$live" == new ]]; then
            echo "plan save: the plan '$TASK' this copy came from is gone."
        else
            echo "plan save: '$TASK' was saved by someone else, or by you, after this copy was made."
            if [[ -n "$BODYFILE" && -f "$BODYFILE.before" ]]; then
                echo "Saved meanwhile:"
                body_of "$f" > "$TMP/live"
                diff -u "$BODYFILE.before" "$TMP/live" | tail -n +3 | sed -n '1,200p' || true
            fi
        fi
        echo "Nothing was saved. To go on:"
        echo "  1. $(quoted "$0") open --task $(quoted "$TASK")"
        echo "  2. edit the file it prints in place: add your change, don't replace it with text you already have"
        echo "  3. $(quoted "$0") save --task $(quoted "$TASK") --file <that file>"
        [[ -z "$BODYFILE" || ! -f "$BODYFILE.before" ]] \
            || echo "Your own change: diff -u $(quoted "$BODYFILE.before") $(quoted "$BODYFILE")"
    } >&2
    exit 1
}

if [[ "$CMD" == "save" ]]; then
    need_task
    [[ -z "$ARCHIVED" ]] || { echo "plan save: archived plans are read-only — unarchive first" >&2; exit 2; }
    : > "$TMP/raw"
    if   [[ -n "$BODYFILE" ]]; then
        [[ -r "$BODYFILE" ]] || { echo "plan save: can't read $BODYFILE — nothing was saved" >&2; exit 2; }
        cat "$BODYFILE" > "$TMP/raw"
    elif [[ ! -t 0 ]];         then cat > "$TMP/raw"
    fi
    # WHY: --file is often the plan itself; strip its frontmatter or it doubles on every save.
    if [[ -n "$BODYFILE" && "$(head -1 "$TMP/raw")" == "---" ]]; then body_of "$TMP/raw" > "$TMP/given"
    else                                                              cp "$TMP/raw" "$TMP/given"; fi
    from=$(LC_ALL=C awk 'NF { sub(/\r$/, ""); print; exit }' "$TMP/given")
    [[ "$from" =~ $MARK_RE ]] || from=""
    LC_ALL=C awk -v marked="$from" '{ sub(/\r$/, "") } NF && !seen { seen = 1; if (marked != "") next } { print }' "$TMP/given" \
        | tr -d '\000' | trim > "$TMP/body"

    lock_plans
    [[ -f "$ARCH/$TASK.md" ]] && { echo "plan save: '$TASK' is archived — '$0 unarchive --task $TASK' first" >&2; exit 1; }
    f=$(file_for "$TASK")
    [[ -f "$f" ]] && ignored "$f" && { echo "plan save: '$TASK' is ignored by this session — '$0 unignore --task $TASK' first" >&2; exit 1; }
    # WHY: empty stdin is a metadata-only save, never an erase — an agent's stdin is a pipe
    # or /dev/null, so `cat` succeeds with nothing and would wipe the plan.
    if [[ ! -s "$TMP/body" ]]; then
        [[ -z "$from" ]] || { echo "plan save: the copy is empty — '$0 open --task $TASK' gives a new one" >&2; exit 1; }
        [[ -f "$f" ]] || { echo "plan save: no body — pipe markdown on stdin, or start from '$0 open --task $TASK'" >&2; exit 2; }
        body_of "$f" > "$TMP/body"
    fi

    # WHY: validate before touching the file on disk, so a refused save leaves the plan intact.
    cats_check "plan save" "$TMP/body" || exit 1

    live=$(live_version "$f")
    if [[ "$live" != new && "$(version_of < "$TMP/body")" != "$live" && "$from" != "<!-- plan $TASK at $live -->" ]] \
        || [[ "$live" == new && -n "$from" && "$from" != "<!-- plan $TASK at new -->" ]]; then
        refuse_old
    fi

    created=$(fm created "$f"); created="${created:-$(now)}"
    sessions=$(union "$(fm sessions "$f")" "$SID")
    repos=$(union "$(fm repos "$f")" "$REPOS")
    cards=$(cards_in "$TMP/body")

    tmp=$(mktemp "$DIR/.save.XXXXXX")
    { printf -- '---\ntask: %s\ncreated: %s\nupdated: %s\nsessions: %s\nignored: %s\ncards: %s\nrepos: %s\n---\n\n' \
        "$TASK" "$created" "$(now)" "$sessions" "$(fm ignored "$f")" "$cards" "$repos"
      cat "$TMP/body"; } > "$tmp"
    : > "$TMP/gone"
    if [[ "$live" != new ]]; then
        body_of "$f" > "$TMP/was"
        { diff "$TMP/was" "$TMP/body" || true; } | LC_ALL=C awk '/^< .*[^ \t]/' > "$TMP/gone"
    fi
    if [[ -s "$TMP/gone" ]]; then
        earlier="$DIR/.earlier/$TASK/$(date -u +%Y%m%dT%H%M%SZ)-$live.md"
        mkdir -p "$(dirname "$earlier")" && cp "$TMP/was" "$earlier" \
            || { rm -f "$tmp"; echo "plan save: could not keep the text from before in $DIR/.earlier — nothing was saved" >&2; exit 1; }
        find "$(dirname "$earlier")" -type f -name '*.md' | sort -r | tail -n "+$((KEEP_EARLIER + 1))" | while read -r old; do rm -f "$old"; done
    fi
    mv "$tmp" "$f"
    echo "saved $f — $(wc -w <<<"$cards" | tr -d ' ') card(s): ${cards:--}"
    if [[ -s "$TMP/gone" ]]; then
        echo "this save removed or changed these lines of the plan. If you didn't mean to, open it again and put them back:"
        sed -n '1,60s/^</  -/p' "$TMP/gone"
        n=$(wc -l < "$TMP/gone")
        [[ "$n" -le 60 ]] || echo "  … and $((n - 60)) more"
        echo "the plan as it was before: $(quoted "$earlier")"
    fi
    if [[ -n "$BODYFILE" && -f "$BODYFILE.before" ]]; then
        if cmp -s "$BODYFILE" "$TMP/raw"; then
            rm -f "$BODYFILE" "$BODYFILE.before"
            rmdir "$(dirname "$BODYFILE")" 2>/dev/null || true
            echo "the copy is used up; for the next change: $(quoted "$0") open --task $(quoted "$TASK")"
        else
            echo "!! $BODYFILE was changed while it was being saved, and that change is not in the plan." >&2
            echo "!! Open the plan again and put it in the new copy; yours is kept." >&2
        fi
    fi
    exit 0
fi

resolve() {
    local t="$1" best="" bestu=""
    if [[ -n "$t" ]]; then
        local f; f=$(file_for "$t")
        if [[ ! -f "$f" ]]; then
            [[ -z "$ARCHIVED" && -f "$ARCH/$t.md" ]] && { echo "plan: '$t' is archived — pass --archived to open it" >&2; exit 1; }
            echo "plan: no plan for task '$t' in $PDIR" >&2; exit 1
        fi
        ignored "$f" && { echo "plan: '$t' is ignored by this session — '$0 unignore --task $t' first" >&2; exit 1; }
        echo "$t"; return
    fi
    [[ -z "$ARCHIVED" ]] || { echo "plan: --archived needs --task <slug> — 'list --archived' names them" >&2; exit 2; }
    shopt -s nullglob
    for f in "$DIR"/*.md; do
        mine "$f" || continue
        local u; u=$(fm updated "$f")
        [[ -z "$bestu" || "$u" > "$bestu" ]] && { best=$(fm task "$f"); bestu="$u"; }
    done
    [[ -n "$best" ]] || { echo "plan: no plan in this session — 'list --all' for every plan, then --task <slug> to take one on" >&2; exit 1; }
    echo "$best"
}

if [[ "$CMD" == "open" ]]; then
    need_task
    [[ -z "$ARCHIVED" ]] || { echo "plan open: archived plans are read-only — unarchive first" >&2; exit 2; }
    need_tools
    f=$(file_for "$TASK")
    [[ ! -f "$f" && ! -f "$ARCH/$TASK.md" ]] || resolve "$TASK" >/dev/null
    copy="$(mktemp -d "${TMPDIR:-/tmp}/plan-copy.XXXXXX")/$TASK.md"
    if [[ -f "$f" ]]; then body_of "$f" > "$copy.before"
    else                   cat "$HERE/../reference/plan-template.md" > "$copy.before"; fi
    at=new; [[ ! -f "$f" ]] || at=$(version_of < "$copy.before")
    { echo "<!-- plan $TASK at $at -->"; cat "$copy.before"; } > "$copy"
    echo "$copy"
    echo "read that file, edit it in place, then: $(quoted "$0") save --task $(quoted "$TASK") --file $(quoted "$copy")" >&2
    exit 0
fi

if [[ "$CMD" == "list" ]]; then
    shopt -s nullglob
    { printf 'task\tage\tstate\tcards\trepos\tsessions\n'
      for f in "$PDIR"/*.md; do
          [[ -n "$ALL$ARCHIVED" ]] || mine "$f" || continue
          d=$(days_since "$(fm updated "$f")")
          printf '%s\t%sd\t%s\t%s\t%s\t%s\n' "$(fm task "$f")" "$d" \
              "$([[ "$d" -ge "$STALE_DAYS" ]] && echo STALE || echo fresh)$(ignored "$f" && echo ',ignored')" \
              "$(fm cards "$f" | tr ' ' ',')" "$(fm repos "$f" | tr ' ' ',')" \
              "$(wc -w <<<"$(fm sessions "$f")" | tr -d ' ')"
      done; } | column -t -s $'\t'
    exit 0
fi

if [[ "$CMD" == "ignore" || "$CMD" == "unignore" ]]; then
    need_task; lock_plans; f=$(file_for "$TASK")
    [[ -f "$f" ]] || { echo "plan: no plan for task '$TASK' in $PDIR" >&2; exit 1; }
    if [[ "$CMD" == "ignore" ]]; then set_fm ignored "$(union "$(fm ignored "$f")" "$SID")" "$f"
    else                              set_fm ignored "$(without "$(fm ignored "$f")" "$SID")" "$f"; fi
    echo "${CMD}d '$TASK' for session ${SID:0:8}"
    exit 0
fi

if [[ "$CMD" == "archive" ]]; then
    need_task; lock_plans; f="$DIR/$TASK.md"
    [[ -f "$f" ]] || { echo "plan archive: no live plan for task '$TASK'" >&2; exit 1; }
    ignored "$f" && { echo "plan archive: '$TASK' is ignored by this session — '$0 unignore --task $TASK' first" >&2; exit 1; }
    [[ -e "$ARCH/$TASK.md" ]] && { echo "plan archive: $ARCH/$TASK.md already exists" >&2; exit 1; }
    if [[ -z "$CONFIRM" ]]; then
        echo "would archive '$TASK' — cards: $(fm cards "$f"), updated $(fm updated "$f")"
        n=$(deferred_of "$f" | wc -l | tr -d ' ')
        [[ "$n" == 0 ]] || { echo "!! $n deferred item(s) would disappear with it:"; deferred_of "$f" | sed 's/^/     /'; }
        echo "it disappears from every session, 'list --all' included, until unarchived."
        echo "ask the user; only on an explicit yes, rerun with --confirm."
        exit 3
    fi
    mkdir -p "$ARCH"; mv "$f" "$ARCH/"
    echo "archived '$TASK' → $ARCH/$TASK.md"
    exit 0
fi

if [[ "$CMD" == "unarchive" ]]; then
    need_task; lock_plans
    [[ -f "$ARCH/$TASK.md" ]] || { echo "plan unarchive: no archived plan '$TASK'" >&2; exit 1; }
    [[ -e "$DIR/$TASK.md" ]] && { echo "plan unarchive: a live '$TASK' already exists" >&2; exit 1; }
    mv "$ARCH/$TASK.md" "$DIR/"
    echo "unarchived '$TASK'"
    exit 0
fi

if [[ "$CMD" == "refresh" ]]; then
    TASK=$(resolve "$TASK"); f=$(file_for "$TASK")
    upd=$(fm updated "$f"); repos=$(fm repos "$f")
    [[ -n "$repos" ]] || { echo "plan: plan '$TASK' lists no repos — nothing to refresh" >&2; exit 1; }
    echo "plan '$TASK' last saved $upd ($(days_since "$upd")d ago)"
    echo
    for r in $repos; do
        d="$WS/$r"
        git -C "$d" rev-parse --git-dir >/dev/null 2>&1 || { echo "  $r — not a repo at $d"; continue; }
        base=$(git -C "$d" symbolic-ref --short refs/remotes/origin/HEAD 2>/dev/null) || base=""
        base="${base#origin/}"; base="${base:-main}"
        git -C "$d" fetch --quiet origin "$base" 2>/dev/null || { echo "  $r — fetch failed"; continue; }
        n=$(git -C "$d" rev-list --count --since="$upd" "origin/$base" 2>/dev/null || echo "?")
        printf '  %-28s origin/%s moved %s commit(s) since this plan\n' "$r" "$base" "$n"
        [[ "$n" == "0" || "$n" == "?" ]] || git -C "$d" log --since="$upd" --format='      %h %s' -5 "origin/$base"
    done
    echo
    echo "YOU-ARE-HERE: $(here_of "$f")"
    echo "  cards: $(fm cards "$f")"
    echo
    echo "Re-evaluate before continuing: does the Approach still hold against what landed?"
    echo "Check each card's tracker state and move ' - $HERE_TAG' to the heading the work is"
    echo "actually at. Then '$0 open --task $TASK', change the copy and save it — that is what clears STALE."
    exit 0
fi

[[ "$CMD" == "show" || -z "$CMD" ]] || { echo "plan: unknown command '$CMD'" >&2; exit 2; }
TASK=$(resolve "$TASK"); f=$(file_for "$TASK")
upd=$(fm updated "$f"); age=$(days_since "$upd")
cards=$(fm cards "$f"); repos=$(fm repos "$f"); sessions=$(fm sessions "$f")
body_of "$f" > "$TMP/body"

cp "$TMP/body" "$TMP/shown"
if [[ -n "$PART" ]]; then
    part_of "$TMP/body" "$PART" > "$TMP/shown"
    [[ -s "$TMP/shown" ]] || { echo "plan show: no heading in '$TASK' has '$PART'. It has:" >&2
                               grep -E '^#{2,4} ' "$TMP/body" >&2; exit 1; }
fi

# WHY: --state all --all — a plan shows finished work as finished, and a merged PR's
# worktree is long pruned, so the worktree filter would hide it.
if [[ -n "$repos" && -x "$PRS" ]]; then
    PR_WORKSPACE_ROOT="$WS" "$PRS" --repo "$(tr ' ' ',' <<<"$repos")" --all --state all --json 2>/dev/null > "$TMP/prs.json" || echo '[]' > "$TMP/prs.json"
else
    echo '[]' > "$TMP/prs.json"
fi

jq -r --arg re "$CARD_RE" '
  def card:
    ((.branch | capture("^(?<c>[a-z]+-[0-9]+)-"; "i") | .c | ascii_upcase)
     // (.title | capture("^\\[(?<c>" + $re + ")\\]") | .c)
     // "");
  map(. + {card: card}) | map(select(.card != ""))
  | sort_by(.pr) | reverse | .[]
  | [.card, .state, .repo, "#\(.pr)",
     (if .state == "merged" or .state == "closed" then "" else .checks + "  " + .mergeable end),
     .age, .branch, .url, .session] | @tsv
' "$TMP/prs.json" > "$TMP/prs.tsv"

# WHY: a card started but not yet pushed must not read the same as one nobody touched.
: > "$TMP/branches.tsv"
for r in $repos; do
    d="$WS/$r"
    git -C "$d" rev-parse --git-dir >/dev/null 2>&1 || continue
    git -C "$d" for-each-ref --format='%(refname:short)' refs/heads 2>/dev/null \
      | awk -v r="$r" 'tolower($0) ~ /^[a-z]+-[0-9]+-/ {
            n = index($0, "-"); m = index(substr($0, n+1), "-")
            print toupper(substr($0, 1, n+m-1)) "\t" r "\t" $0 }' >> "$TMP/branches.tsv"
done

printf 'plan     %s\n' "$TASK"
printf 'updated  %s (%sd ago)\n' "$upd" "$age"
printf 'repos    %s\n' "${repos:--}"
[[ -x "$PRS" ]] || echo "prs      unknown — the pr skill isn't installed next to this one"
printf 'sessions %s\n' "$(for s in $sessions; do printf '%s%s ' "${s:0:8}" "$([[ "$s" == "$SID" ]] && echo '(current)')"; done)"

m=0; o=0; b=0; n=0
for c in $cards; do
    if   awk -F'\t' -v c="$c" '$1==c && $2=="merged"' "$TMP/prs.tsv" | grep -q . \
      && ! awk -F'\t' -v c="$c" '$1==c && ($2=="open"||$2=="draft"||$2=="ready")' "$TMP/prs.tsv" | grep -q .; then ((m++)) || true
    elif awk -F'\t' -v c="$c" '$1==c' "$TMP/prs.tsv" | grep -q .;     then ((o++)) || true
    elif awk -F'\t' -v c="$c" '$1==c' "$TMP/branches.tsv" | grep -q .; then ((b++)) || true
    else ((n++)) || true; fi
done
here=$(here_of "$TMP/body")
printf 'here     %s\n' "${here:-— none; add ' - $HERE_TAG' to one heading}"
printf 'change   %s open --task %s\n' "$0" "$TASK"
printf 'progress %s card(s) · %s landed · %s in PR · %s branch only · %s not started\n' \
    "$(wc -w <<<"$cards" | tr -d ' ')" "$m" "$o" "$b" "$n"
waiting=$(deferred_of "$TMP/body" | wc -l | tr -d ' ')
[[ "$waiting" == 0 ]] || printf 'deferred %s waiting — is one relevant now?\n' "$waiting"
echo

hc=$(grep -oE "^${CARD_RE} " <<<"$here" | tr -d ' ' || true)
if [[ -n "$hc" ]] && awk -F'\t' -v c="$hc" '$1==c && $2=="merged"' "$TMP/prs.tsv" | grep -q . \
   && ! awk -F'\t' -v c="$hc" '$1==c && ($2=="open"||$2=="draft"||$2=="ready")' "$TMP/prs.tsv" | grep -q .; then
    echo "!! $HERE_TAG sits on $hc, whose PRs have all merged — if the card is done in the"
    echo "!! tracker, move the tag to the next slice and save."
    echo
fi

if [[ "$age" -ge "$STALE_DAYS" ]]; then
    cat <<EOF
!! STALE — $age days since the last save, threshold is $STALE_DAYS.
!! Do not act on the plan below as if it were current. Run:
!!     $0 refresh --task $TASK
!! then re-read the code it touches and re-evaluate the Approach against what
!! landed meanwhile. Changing it with 'open' and 'save' is what clears this.

EOF
fi

awk '
    function flush(c,   k) {
        k = 0
        while ((getline line < prs) > 0) {
            split(line, a, "\t")
            if (a[1] == c) {
                if (a[5] == "") printf "    %-7s %s %s  %s ago\n", a[2], a[3], a[4], a[6]
                else            printf "    %-7s %s %s  %s  %s\n", a[2], a[3], a[4], a[5], a[6]
                printf "            %s\n", a[8]; k++ }
        }
        close(prs)
        if (k == 0) {
            while ((getline line < brs) > 0) {
                split(line, a, "\t")
                if (a[1] == c) { printf "    %-7s %s  %s  (no PR yet)\n", "branch", a[2], a[3]; k++ }
            }
            close(brs)
        }
        if (k == 0) printf "    %-7s no branch, no PR\n", "todo"
    }
    /^##/ { sub(/ - YOU-ARE-HERE[[:space:]]*$/, "  ◀ YOU ARE HERE") }
    $0 ~ "^####? " {
        print
        lead = index($0, " ")
        if (match($0, "^####? [A-Z]+-[0-9]+ ")) flush(substr($0, lead + 1, RLENGTH - lead - 1))
        else if (lead == 4) printf "    %-7s no card — this plan is the only record\n", "local"
        next
    }
    { print }
' prs="$TMP/prs.tsv" brs="$TMP/branches.tsv" "$TMP/shown"
[[ -z "$PART" ]] || exit 0

# WHY: orphan scope is only what the session ledger attributes to this plan's sessions — repos
# are shared, so a live worktree would flag every other card in flight in the same repo.
awk -F'\t' -v ss=" $sessions " '$9 != "-" && index(ss, " " $9 " ") { print $1 }' \
    "$TMP/prs.tsv" | sort -u > "$TMP/scope"
orphans=$(grep -vxF -f <(tr ' ' '\n' <<<"$cards" | grep . || echo __none__) "$TMP/scope" 2>/dev/null || true)
if [[ -n "$orphans" ]]; then
    echo
    echo "!! worked on under this plan but declared by no child block —"
    echo "!! add a '### <card> — <slice>' for each, or they are untracked:"
    tr '\n' ' ' <<<"$orphans" | sed 's/^/     /;s/$/\n/'
fi
