#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/check-guide.sh

Fails when a snippet in STYLE.md or guide/ no longer matches the code it quotes, or when
a link points at a missing path, or when a rule (a line that starts in bold)
shows no code and names no check in scripts/. A snippet is a fenced block directly under a
line that links path:N to line N of path; its lines must match the file from
line N on, ignoring indentation.

Also fails when the Problems table in README.md leaves out a pattern of guide/,
names it differently, doesn't mark a trial as "(trial)", has a row of another
form, or uses a tag that isn't under Tags; when a tag there is unused; when a
pattern has no status or a file name that isn't its title; and when STYLE.md
holds a pattern itself.

A pattern's contract is its sections Outcomes, Yours to decide and In use. Fails
when one of them is there without the others, when a row under Outcomes doesn't
have the form | `Name` | means | do |, when the code the pattern quotes doesn't
have that name, and when In use quotes no example_test.go.

A pattern that says Specializes [Another](another.md) under its title has to be
linked from that one's Constraints. One that is composed lists at least two
patterns under Made of. Neither relation may lead back to where it started.

Every row under What goes wrong has the form | failure | rule | `test`, `test` |. A
test is a Test function, or the part of a case's name before " - should" that only one
case has, on one line with name:, in the packages of code the pattern quotes. A failure that can't occur has
the rule "Can't happen: why" and - for a test. A pattern that specializes another names every failure
that one names.

Every row under Ask first is a question with what depends on it:
| Question? | why it matters |.
EOF
  exit 2
}

[[ -z "${1-}" ]] || usage

cd "$(dirname "$0")/.."

quotes() {
  awk -v H="$(printf '\043')" -v file="$1" -v dir="$(dirname "$1")/" '
  function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
  function fail(msg) { printf "check-guide: %s:%d: %s\n", file, start, msg > "/dev/stderr"; bad = 1 }
  function settle() { if (rule != "") { start = at; fail("rule without code or check: " rule) } rule = "" }
  function target(link) { sub(/^.*\]\(/, "", link); sub(/\).*$/, "", link); split(link, part, H); return part[1] ~ /^https?:/ || part[1] == "" ? part[1] : dir part[1] }

  !fenced && (/^\*\*/ || $0 ~ "^" H H) { settle(); if (/^\*\*/) { rule = $0; at = NR } }
  /^```/ || /\]\(scripts\// { rule = "" }
  /^```/ { fenced = !fenced }
  !fenced {
    line = $0
    while (match(line, /\]\([^)]+\)/)) {
      path = target(substr(line, RSTART, RLENGTH))
      if (path != "" && path !~ /^https?:/ && system("test -e \"" path "\"") != 0) { start = NR; fail("links missing " path) }
      line = substr(line, RSTART + RLENGTH)
    }
  }

  $0 ~ "^\\[[^]]+\\]\\([^)" H "]+" H "L[0-9]+\\)$" {
    path = target($0); first = substr($0, index($0, H "L") + 2) + 0
    armed = NR; next
  }
  armed && NR == armed + 1 && /^```/ { inblock = 1; n = 0; start = NR; armed = 0; next }
  { armed = 0 }
  inblock && /^```/ {
    inblock = 0
    k = 0
    while ((getline src < path) > 0) lines[++k] = src
    close(path)
    for (i = 1; i <= n; i++) {
      if (trim(lines[first + i - 1]) != trim(snip[i])) {
        fail(sprintf("%s:%d reads \"%s\", snippet has \"%s\"", path, first + i - 1, trim(lines[first + i - 1]), trim(snip[i])))
        break
      }
    }
    delete lines
    next
  }
  inblock { snip[++n] = $0 }
  END { settle(); exit bad }
' "$1"
}

bad=0
for file in STYLE.md README.md EXAMPLES.md guide/*.md; do
  quotes "$file" || bad=1
done
[[ "$bad" -eq 0 ]] || exit 1

patterns() {
  awk -v H="$(printf '\043')" '
    function slug(s) { s = tolower(s); gsub(/[^a-z0-9 -]/, "", s); gsub(/ /, "-", s); return s }
    FNR == 1 { name = substr($0, 3); if (FILENAME != "guide/" slug(name) ".md") print "title and file name differ: " FILENAME }
    FNR == 3 && !/^\*(Valid|Trial)/ { print "no status: " FILENAME }
    FNR == 3 { print "[" name "](" FILENAME ")" (/^\*Trial/ ? " (trial)" : "") }
  ' guide/*.md | sort
}

listed() {
  awk -v H="$(printf '\043')" '
    $0 ~ "^" H H " " { on = ($0 == H H " Problems"); next }
    on && /\|/ && ++rows > 2 {
      if ($0 !~ /^\| [^|]*[^| ] \| [a-z -]+ \| \[[^]|]+\]\(guide\/[^)|]+\.md\)( \(trial\))? \|$/) { print "another form: " $0; next }
      sub(/^\| [^|]* \| [^|]* \| /, ""); sub(/ \|$/, ""); print
    }
  ' README.md | sort
}

tags() {
  awk -F ' *[|] *' -v H="$(printf '\043')" -v section="$1" -v column="$2" '
    $0 ~ "^" H H " " { on = ($0 == H H " " section); next }
    on && NF > 3 && ++n > 2 { count = split($column, tag, " "); for (i = 1; i <= count; i++) print tag[i] }
  ' README.md | sort -u
}

if ! differ=$(diff <(patterns) <(listed)); then
  echo "check-guide: README.md, Problems (< in guide/, > in the table):" >&2
  grep '^[<>]' <<<"$differ" >&2
  bad=1
fi
if ! differ=$(diff <(tags Tags 2) <(tags Problems 3)); then
  echo "check-guide: README.md, tags (< under Tags, > under Problems):" >&2
  grep '^[<>]' <<<"$differ" >&2
  bad=1
fi
contracts() {
  awk -v H="$(printf '\043')" '
    function fail(msg) { print "check-guide: " file ": " msg > "/dev/stderr"; bad = 1 }
    function has(name,   i, line, found) {
      for (i = 1; i <= codes; i++) {
        while ((getline line < code[i]) > 0) if (line ~ "(^|[^A-Za-z0-9_])" name "([^A-Za-z0-9_]|$)") found = 1
        close(code[i])
      }
      return found
    }
    function settle() {
      if (file == "" || !(o || y || u)) return
      if (!(o && y && u)) fail("a contract has Outcomes, Yours to decide and In use")
      if (o && rows < 3) fail("no outcomes")
      if (u && !example) fail("In use quotes no example_test.go")
    }
    FNR == 1 { settle(); file = FILENAME; o = y = u = rows = example = codes = 0; section = "" }
    $0 ~ "^" H H " " { section = substr($0, 4); o += section == "Outcomes"; y += section == "Yours to decide"; u += section == "In use" }
    /^\[[^]]+\]\(\.\.\// { path = $0; sub(/^.*\(\.\.\//, "", path); sub(H ".*$", "", path)
                              if (path !~ /_test\.go$/) code[++codes] = path
                              if (section == "In use" && path ~ /example_test\.go$/) example = 1 }
    section == "Ask first" && /^\|/ && ++asked[file] > 2 && !/^\| [^|]+[?] \| [^|]+ \|$/ { fail("not a question: " $0) }
    section == "Outcomes" && /^\|/ && ++rows > 2 {
      if ($0 !~ /^\| `[A-Za-z]+` \| [^|]+ \| [^|]+ \|$/) { fail("another form: " $0); next }
      split($0, cell, "`")
      if (!has(cell[2])) fail("the code it quotes has no " cell[2])
    }
    END { settle(); exit bad }
  ' guide/*.md
}
contracts || bad=1

relations() {
  awk -v H="$(printf '\043')" '
    function fail(msg) { print "check-guide: " msg > "/dev/stderr"; bad = 1 }
    function settle() { if (made && parts < 2) fail(file ": Made of lists fewer than two patterns") }
    FNR == 1 { settle(); file = FILENAME; sub(/^guide\//, "", file); section = ""; made = parts = 0 }
    $0 ~ "^" H H " " { section = substr($0, 4); if (section == "Made of") made = 1 }
    {
      line = $0
      while (match(line, /\]\([a-z0-9-]+\.md\)/)) {
        link = substr(line, RSTART + 2, RLENGTH - 3); line = substr(line, RSTART + RLENGTH)
        if (FNR == 3 && $0 ~ /Specializes \[/) { general[file] = link; print file, link }
        if (section == "Constraints") offers[file, link] = 1
        if (section == "Made of") { parts++; print file, link }
      }
    }
    END {
      settle()
      for (file in general) if (!offers[general[file], file]) fail(file " specializes " general[file] ", whose Constraints don\047t name it")
      exit bad
    }
  ' guide/*.md
}
if ! pairs=$(relations); then
  bad=1
elif ! tsort <<<"$pairs" >/dev/null 2>&1; then
  echo "check-guide: patterns that specialize or contain each other in a circle" >&2
  bad=1
fi

failures() {
  awk -v H="$(printf '\043')" '
    function fail(msg) { print "check-guide: " msg > "/dev/stderr"; bad = 1 }
    function settle() { if (rows && rows < 4) fail(file ": What goes wrong names no failure") }
    FNR == 1 { settle(); file = FILENAME; sub(/^guide\//, "", file); section = ""; rows = 0; files[++n] = file }
    $0 ~ "^" H H " " { section = substr($0, 4); if (section == "What goes wrong") rows = 1 }
    tolower($0) ~ "^ *" H "+ *what goes wrong" && $0 != H H " What goes wrong" { fail(file ": write the heading as " H H " What goes wrong") }
    /^```/ { fenced = !fenced }
    section == "What goes wrong" && !fenced && /[|]/ && !/^[|]/ { fail(file ": another form: " $0) }
    {
      count = gsub(/[Ss]pecializes \[/, "&")
      if (count > 1 || (count && (FNR != 3 || !/^\*(Valid|Trial)[^*]*\* Specializes \[[^]]+\]\([a-z0-9-]+\.md\)/))) fail(file ": Specializes one pattern, right after the status")
    }
    FNR == 3 && match($0, /Specializes \[[^]]+\]\([a-z0-9-]+\.md\)/) {
      link = substr($0, RSTART, RLENGTH); sub(/^.*\(/, "", link); sub(/\)$/, "", link); general[file] = link
    }
    /^\[[^]]+\]\(\.\.\/[^)]+\.go/ {
      dir = $0; sub(/^.*\(\.\.\//, "", dir); sub(/\/[^\/]*$/, "", dir)
      if (!index(" " dirs[file] " ", " " dir " ")) dirs[file] = dirs[file] " " dir
    }
    section == "What goes wrong" && /^\|/ && ++rows > 3 {
      split($0, cell, / *\| */)
      if ($0 !~ /^\| [a-z][^|]* \| [^|]+ \| (`[^`|]+`(, `[^`|]+`)*|-) \|$/ || (cell[4] == "-") != (cell[3] ~ /^Can\047t happen: ./)) {
        fail(file ": another form: " $0); next
      }
      if (named[file, cell[2]]++) fail(file ": names \"" cell[2] "\" twice")
      names[file] = names[file] "|" cell[2]
      count = split(cell[4], one, "`")
      for (i = 2; i <= count; i += 2) tests[++t] = file "|" one[i]
    }
    END {
      settle()
      for (i = 1; i <= n; i++) {
        file = files[i]
        if (!(file in general)) continue
        count = split(substr(names[general[file]], 2), name, "|")
        for (k = 1; k <= count; k++)
          if (!named[file, name[k]]) fail(file " specializes " general[file] " and doesn\047t say what it does about \"" name[k] "\"")
      }
      for (i = 1; i <= t; i++) { split(tests[i], part, "|"); print tests[i] "|" dirs[part[1]] }
      exit bad
    }
  ' guide/*.md
}
shown() {
  local file name dirs dir found ok=0
  while IFS='|' read -r file name dirs; do
    found=0
    for dir in $dirs; do
      found=$((found + $(cat "$dir"/*_test.go 2>/dev/null | grep -v '^[[:space:]]*//' | awk -v name="$name" '
        index($0, "name:") && index($0, "\"" name " - should ") { n++ }
        name ~ /^Test/ && index($0, "func " name "(") == 1 { n++ }
        END { print n + 0 }')))
    done
    [[ "$found" -ne 1 ]] || continue
    if [[ "$found" -eq 0 ]]; then
      echo "check-guide: $file: no test \"$name\" beside the code it quotes" >&2
    else
      echo "check-guide: $file: $found tests are called \"$name\"; give the one meant a name of its own" >&2
    fi
    ok=1
  done
  return "$ok"
}
if ! named=$(failures); then
  bad=1
elif [[ -n "$named" ]] && ! shown <<<"$named"; then
  bad=1
fi

if grep -n '^\*\(Valid\|Trial\)' STYLE.md >&2; then
  echo "check-guide: STYLE.md holds a pattern; give it a file in guide/" >&2
  bad=1
fi
[[ "$bad" -eq 0 ]] || exit 1

echo "check-guide: ok"
