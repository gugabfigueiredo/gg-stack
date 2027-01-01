#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF2'
usage: scripts/test-check-names.sh

Puts a made-up private name in every place it could slip through, in a repo of its own, and
expects check-names.sh to refuse it. Prints each miss.
EOF2
  exit 2
}

[[ -z "${1-}" ]] || usage

here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export GG_STACK_PRIVATE_NAMES="$tmp/names"
printf 'acmecorp(-ltd)?\nzyx\n' >"$tmp/names"

misses=0
miss() {
  echo "test-check-names: $1" >&2
  misses=$((misses + 1))
}
gi() { git -C "$tmp/r" -c user.name=t -c user.email=t@example.com -c commit.gpgSign=false -c tag.gpgSign=false -c core.hooksPath=/dev/null "$@"; }

fresh() {
  rm -rf "$tmp/r" "$tmp/o"
  git init -q --bare "$tmp/o"
  git init -q -b main "$tmp/r"
  mkdir -p "$tmp/r/go/scripts"
  cp "$here/check-names.sh" "$tmp/r/go/scripts/"
  gi add . && gi commit -qm first
  gi remote add origin "$tmp/o" && gi push -q origin main
}

expect() {
  local want="$1" what="$2" got=0
  shift 2
  "$tmp/r/go/scripts/check-names.sh" "$@" >"$tmp/out" 2>&1 || got=$?
  [[ "$got" == "$want" ]] || miss "$what: exit $got, not $want: $(head -c 300 "$tmp/out")"
}

holds() {
  printf -- "$2" >"$tmp/r/a.txt"
  expect "$1" "a file with $2"
  rm "$tmp/r/a.txt"
}

fresh
expect 0 "nothing private"
holds 1 'by AcmeCorp\n'
holds 1 'acmecorp-ltd\n'
holds 1 'acmecorp_id\n'
holds 1 'newAcmecorpClient\n'
holds 1 '\\0\\377acmecorp\n'
holds 1 'zyx_id\n'
holds 0 'zyxwvu and wzyx\n'
touch "$tmp/r/acmecorp.txt"; expect 1 "a path"; rm "$tmp/r/acmecorp.txt"

echo "by acmecorp" >"$tmp/message"; expect 1 "a commit message in a file" "$tmp/message"
echo "by somebody" >"$tmp/message"; expect 0 "a clean commit message in a file" "$tmp/message"

gi checkout -qb side
echo acmecorp >"$tmp/r/b.txt"; gi add . && gi commit -qm add
gi rm -q b.txt && gi commit -qm remove
expect 1 "added and taken out again on a branch that no remote has"
side="$(gi rev-parse side)"
gi checkout -q main
expect 0 "the same commits on another branch"
expect 1 "pushing that other branch" --push <<<"refs/heads/side $side refs/heads/side 0000000000000000000000000000000000000000"

fresh
gi commit -q --allow-empty -m "for acmecorp"
expect 1 "the message of a commit"

fresh
gi tag -a v1 -m "for acmecorp"
expect 1 "pushing a tag with it in the message" --push <<<"refs/tags/v1 $(gi rev-parse v1) refs/tags/v1 0000000000000000000000000000000000000000"
expect 0 "deleting a branch" --push <<<"(delete) 0000000000000000000000000000000000000000 refs/heads/x $(gi rev-parse main)"

expect 1 "the name of a branch on the remote" --push <<<"refs/heads/main $(gi rev-parse main) refs/heads/acmecorp 0000000000000000000000000000000000000000"

fresh
gi config color.ui always && gi config log.showRoot false
echo acmecorp >"$tmp/r/b.txt"; gi add . && gi commit -qm add
gi rm -q b.txt && gi commit -qm remove
expect 1 "added and taken out again, with colours on"

fresh
: >"$tmp/r/acmecorp.txt"; gi add . && gi commit -qm add
gi rm -q acmecorp.txt && gi commit -qm remove
expect 1 "the path of an empty file, added and taken out again"

fresh
git init -q --bare "$tmp/p" && gi remote add priv "$tmp/p"
echo acmecorp >"$tmp/r/b.txt"; gi add . && gi commit -qm add
gi rm -q b.txt && gi commit -qm remove
gi push -q priv main
expect 1 "commits another remote already has" --push <<<"refs/heads/main $(gi rev-parse main) refs/heads/main $(gi rev-parse origin/main)"

fresh
gi -c user.name=Acmecorp commit -q --allow-empty -m mine
expect 1 "the author of a commit"

fresh
gi checkout -qb side && printf 'side\0\n' >"$tmp/r/c.txt" && gi add . && gi commit -qm side
gi checkout -q main && printf 'main\n' >"$tmp/r/c.txt" && gi add . && gi commit -qm main
gi merge -q side >/dev/null 2>&1 || true
printf 'z\0acmecorp\n' >"$tmp/r/c.txt" && gi add . && gi commit -qm merge
printf 'clean\n' >"$tmp/r/c.txt" && gi add . && gi commit -qm clean
expect 1 "what only a merge added, in a binary file"

fresh
gi config diff.hide.textconv 'echo hidden #' && echo '*.txt diff=hide' >"$tmp/r/.gitattributes"
echo acmecorp >"$tmp/r/b.txt"; gi add . && gi commit -qm add; gi rm -q b.txt && gi commit -qm remove
expect 1 "behind a filter for diffs"

fresh
printf 'z\0acmecorp\n' >"$tmp/r/b.txt"; gi add .
printf 'clean\n' >"$tmp/r/b.txt"; expect 1 "staged in a binary file, and different on disk"
printf 'z\0acmecorp\n' >"$tmp/r/b.txt"; gi add . && gi commit -qm add; old="$(gi rev-parse HEAD)"
gi rm -q b.txt && gi commit -qm remove
expect 1 "a binary file, added and taken out again"
expect 0 "a push on top of what the remote branch already has" --push <<<"refs/heads/main $(gi rev-parse main) refs/heads/main $old"

fresh
echo acmecorp >"$tmp/r/b.txt"; gi add .; echo clean >"$tmp/r/b.txt"
expect 1 "staged, and different on disk"

fresh
ln -s /srv/acmecorp "$tmp/r/link"; expect 1 "where a link points"; rm "$tmp/r/link"
echo x >"$tmp/r/locked.txt"; chmod 000 "$tmp/r/locked.txt"
[[ -r "$tmp/r/locked.txt" ]] || expect 1 "a file that can't be read"
rm -f "$tmp/r/locked.txt"
long="$(printf 'd%.0s' {1..200})"
mkdir -p "$tmp/r/$long/$long"
for i in {1..1200}; do : >"$tmp/r/$long/$long/$i"; done
echo acmecorp >"$tmp/r/a.txt"; expect 1 "a name, and more files than fit in one search"
rm -rf "$tmp/r/$long" "$tmp/r/a.txt"

printf '#12 for acmecorp\n' >"$tmp/message"; expect 1 "a message line that starts with #" "$tmp/message"
expect 1 "a message file that isn't there" "$tmp/nothing"

fresh
none=0000000000000000000000000000000000000000
gi tag -a inner -m "for acmecorp" && gi -c advice.nestedTag=false tag -a outer -m clean inner
expect 1 "a tag on a tag" --push <<<"refs/tags/outer $(gi rev-parse outer) refs/tags/outer $none"
gi tag blob "$(echo acmecorp | gi hash-object -w --stdin)"
expect 1 "a tag on a file" --push <<<"refs/tags/blob $(gi rev-parse blob) refs/tags/blob $none"
echo gone >"$tmp/r/g.txt"; gi add . && gi commit -qm g && gone="$(gi rev-parse HEAD:g.txt)"
gi rm -q g.txt && gi commit -qm g2 && rm -f "$tmp/r/.git/objects/${gone:0:2}/${gone:2}"
expect 1 "a history that can't be read" --push <<<"refs/heads/main $(gi rev-parse main) refs/heads/main $none"

fresh
printf 'blue otter\nbücherei\n' >"$tmp/names"
holds 1 'by blue\n  otter\n'
LC_ALL=C holds 1 'BÜCHEREI\n'
holds 1 '// by blue\n// otter\n'
holds 1 '> by blue\n> otter\n'
holds 0 'blue and otter\n'
for mark in -- ';' '|' '//!' '#'; do holds 1 "$mark by blue\n$mark otter\n"; done
holds 1 'by blue \\\\\notter\n'
for name in 'blue\ otter' 'blue\s+otter' 'blue[ -]otter' 'blue[ -]?otter' 'blue[[:space:]]otter' 'blue  *otter'; do
  printf '%s\n' "$name" >"$tmp/names"; holds 1 '# by blue\n# otter\n'; holds 1 'blue otter\n'
done
printf 'blue[^ ]*otter\n' >"$tmp/names"; holds 0 'blue met the otter\n'
printf 'blue[ -]*otter\n' >"$tmp/names"; holds 0 'blue                                        x otter\n'
printf 'blue otter\nbücherei\n' >"$tmp/names"
mkdir "$tmp/r/bücherei" && : >"$tmp/r/bücherei/a" && gi add . && gi commit -qm add && gi rm -qr bücherei && gi commit -qm remove
expect 1 "a path with a letter git would quote"
fresh
printf 'by blue\notter\n' >"$tmp/r/b.txt"; gi add . && gi commit -qm add; gi rm -q b.txt && gi commit -qm remove
expect 1 "a name over two lines, added and taken out again"
printf '  acmecorp \r\n' >"$tmp/names"; holds 1 'acmecorp\n'
printf 'xyzabc\nabcde\n' >"$tmp/names"; holds 1 'myxyzabcs\n'; holds 0 'abcdef\n'
printf '(ab|wonderful)\n' >"$tmp/names"; holds 0 'a table\n'
echo '\<acmecorp\>' >"$tmp/names"; expect 1 "a word mark that would find nothing"
: >"$tmp/names"; expect 1 "an empty list of names"
echo '(' >"$tmp/names"; expect 1 "a name that is no regular expression"

[[ "$misses" -eq 0 ]] || exit 1
echo "test-check-names: ok"
