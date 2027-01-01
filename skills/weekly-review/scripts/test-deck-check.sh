#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
unset WEEKLY_REVIEW_CITE
deck() {
    echo '<style>.slide{display:flex}.slide[hidden]{display:none}</style>'
    for i in 1 2 3 4 5 6; do
        if [ "$i" = 2 ]; then echo '<section class="slide demo">report 2</section>'; else echo "<section class=\"slide\">report $i</section>"; fi
    done
    printf '<script>\nwindow.setBA = () => {};\ngo(1);\n</script>\n'
}
pass=0; failn=0
expect() {
    local want="$1" says="$2" name="$3" change="$4" out rc; shift 4
    deck | sed "$change" >"$tmp/d.html"
    out=$(bash "$here/deck-check.sh" "$tmp/d.html" "$@" 2>&1); rc=$?
    if [ "$rc" = "$want" ] && grep -qF -- "$says" <<<"$out" && ! grep -q 'grep:' <<<"$out"; then pass=$((pass+1)); echo "PASS  $name"
    else failn=$((failn+1)); echo "FAIL  $name (exit $rc, want $want): $out"; fi
}
expect 0 "doesn't look for names" "a good deck, and what wasn't checked" ""
expect 1 "slide 3 cites no report" "a slide without its source" "s/report 3/three/"
expect 1 "overrides hidden" "slides on top of each other" "s/\.slide\[hidden\]{display:none}//"
expect 1 "5 slides" "too few slides" "/report 6/d"
expect 1 "display:revert" "display:revert" "s/<\/style>/.a{display:revert}&/"
expect 1 "no window.setBA" "a control that does nothing" "s/window.setBA = .*//;s/report 4/<i data-ba=1>report 4/"
cat >"$tmp/chrome" <<'EOF'
#!/bin/sh
for a; do case "$a" in file://*) page="${a#file://}" ;; --screenshot=*) png="${a#--screenshot=}" ;; esac; done
[ -z "$NO_SHOT" ] || exit 1
grep -q "<base href=.file://$DECKS/.>" "$page" || exit 1
tail -n 4 "$page" | sed 's/ void 0;//' >"$png"
EOF
chmod +x "$tmp/chrome"
export WEEKLY_REVIEW_CHROME="$tmp/chrome" DECKS="$tmp" NO_SHOT=""
expect 0 "window.setBA(2,true)" "the after state of a demo slide gets its picture" "" --shots "$tmp/shots"
expect 0 "deck-check: ok" "another go(1); before the last one" 's/^window.setBA.*/function home() {\n  go(1);\n}\n&/' --shots "$tmp/shots"
expect 0 "deck-check: ok" "a deck with Windows line ends" 's/$/\r/' --shots "$tmp/shots"
expect 1 "is the same picture as" "a state that changes nothing" "" --shots "$tmp/shots" --state 'go(3); void 0;'
expect 0 "deck-check: ok" "a state that is taken anyway" "" --shots "$tmp/shots" --state 'go(3);'
NO_SHOT=1 expect 1 "chrome failed on state" "a browser that fails" "" --shots "$tmp/shots"
echo "$pass passed, $failn failed"; [ "$failn" = 0 ]
