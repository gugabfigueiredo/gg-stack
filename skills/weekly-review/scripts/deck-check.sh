#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
deck-check.sh — the deck's pre-publish checks, and a screenshot of every state.

Usage:
  deck-check.sh <deck.html> [--shots <dir>] [--state '<js>']...

Source checks (each failure printed; exit 1 if any):
  - a flex or grid `.slide` has `.slide[hidden]{display:none}` (else headless
    renders every slide at once)
  - no `display:revert` (it drops grid and flex layouts)
  - a deck with `data-ba` controls exposes `window.setBA`
  - six to eight slides
  - every slide cites the report (WEEKLY_REVIEW_CITE, default `report`, any case)
It can't tell a name from a word. Names are found by reading: deck-text.py.
--shots renders each slide headless at 1440x900, plus the after state of every
`.demo` slide and each --state (e.g. 'go(3);window.setBA(3,true);'), by
swapping the script's closing `go(1);` call. It prints the PNG paths: open
each one and look — a blank chart, a wrapped headline or a two-line hint is
invisible from the source. Chrome is WEEKLY_REVIEW_CHROME, else found on PATH
or in /Applications.
EOF
}

deck="" shots="" states=()
while [[ "$#" -gt 0 ]]; do
    case "$1" in
        --shots) shots="$2"; shift 2 ;;
        --state) states+=("$2"); shift 2 ;;
        -h|--help) usage; exit 0 ;;
        -*) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
        *) deck="$1"; shift ;;
    esac
done
[[ -f "$deck" ]] || { echo "no deck file: ${deck:-<none>}" >&2; usage >&2; exit 2; }

fail=0
bad() { printf 'FAIL  %s\n' "$1"; fail=1; }

grep -Eq '\.slide[[:space:]]*\{[^}]*display:[[:space:]]*(flex|grid)' "$deck" \
    && ! grep -Eq '\.slide\[hidden\][[:space:]]*\{[[:space:]]*display:[[:space:]]*none' "$deck" \
    && bad '.slide[hidden]{display:none} missing: .slide{display:flex} overrides hidden'
grep -q 'display:[[:space:]]*revert' "$deck" \
    && bad 'display:revert found: toggle .only-b/.only-a with display:none instead'
if grep -q 'data-ba=' "$deck" && ! grep -q 'window\.setBA[[:space:]]*=' "$deck"; then
    bad 'data-ba controls but no window.setBA: the headless state swap would do nothing'
fi

cite="${WEEKLY_REVIEW_CITE:-report}"
slide_per_line=$(perl -0777 -ne 's/\n/ /g; my @s = split /(?=<[a-z]+[^>]*class="slide[ "])/; shift @s; print "$_\n" for @s' "$deck")
n=$(printf '%s' "$slide_per_line" | grep -c . || true)
(( n >= 6 && n <= 8 )) || bad "$n slides; the deck is six to eight"
i=0
while IFS= read -r s; do
    i=$((i + 1))
    printf '%s' "$s" | grep -qi -- "$cite" || bad "slide $i cites no report section (no \"$cite\")"
done <<<"$slide_per_line"
demos=$(printf '%s\n' "$slide_per_line" | grep -n -E 'class="slide ([^"]* )?demo[ "]' | cut -d: -f1 || true)

if [[ -n "$shots" ]]; then
    chrome="${WEEKLY_REVIEW_CHROME:-}"
    for c in google-chrome chromium chromium-browser brave "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"; do
        [[ -n "$chrome" ]] && break
        command -v "$c" >/dev/null 2>&1 && chrome="$c"
    done
    [[ -n "$chrome" ]] || { echo "no Chrome found: set WEEKLY_REVIEW_CHROME" >&2; exit 2; }
    grep -Eq '^[[:space:]]*go\(1\);[[:space:]]*$' "$deck" \
        || { echo "no closing go(1); line to swap, so no state can be rendered" >&2; exit 2; }
    mkdir -p "$shots"
    # WHY: the copy that is rendered lies in another folder, where the deck's pictures aren't. https://html.spec.whatwg.org/multipage/semantics.html#the-base-element
    home=$(cd "$(dirname "$deck")" && pwd | perl -pe 'chomp; s{([^A-Za-z0-9/._~-])}{sprintf "%%%02X", ord $1}ge')
    shots=$(cd "$shots" && pwd)
    for ((j = 1; j <= n; j++)); do states+=("go($j);"); done
    for j in $demos; do states+=("go($j);window.setBA($j,true);"); done
    taken=() done_states=$'\n'
    for st in "${states[@]}"; do
        [[ "$done_states" != *$'\n'"$st"$'\n'* ]] || continue
        done_states+="$st"$'\n'
        name=$(printf '%s' "$st" | tr -c 'A-Za-z0-9' '_' | sed 's/__*/_/g; s/_$//')
        ST="$st" BASE="<base href=\"file://$home/\">" perl -0777 -pe 's/\A(.*^[ \t]*)go\(1\);[ \t\r]*$/$1$ENV{ST}/ms; s/(<head[^>]*>)/$1$ENV{BASE}/i or s/^(\s*<!doctype[^>]*>)?/($1 \/\/ "") . $ENV{BASE}/ie' "$deck" >"$shots/$name.html"
        rm -f "$shots/$name.png"
        "$chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1440,900 \
            --virtual-time-budget=3000 --screenshot="$shots/$name.png" "file://$shots/$name.html" \
            >/dev/null 2>&1 || bad "chrome failed on state $st"
        rm -f "$shots/$name.html"
        [[ -s "$shots/$name.png" ]] || continue
        printf 'shot  %s  %s\n' "$shots/$name.png" "$st"
        for other in ${taken[@]+"${taken[@]}"}; do
            ! cmp -s "$shots/$name.png" "$other" || bad "$name.png is the same picture as $(basename "$other"): $st changed nothing"
        done
        taken+=("$shots/$name.png")
    done
fi

(( fail == 0 )) && echo "deck-check: ok ($n slides); it doesn't look for names, see Names in SKILL.md"
exit "$fail"
