#!/usr/bin/env bash
# Exercises bump detection against a throwaway repo with a real origin.
set -euo pipefail

RV="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/resolve-version.sh"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
FAILED=0

git init -q --bare --template= "$WORK/origin.git"
git init -q --template= -b main "$WORK/repo"
cd "$WORK/repo"
git config user.email test@example.com
git config user.name test
git remote add origin "$WORK/origin.git"

commit() { echo "$RANDOM" >> f.txt; git add -A; git commit -q -m "$1"; git push -q origin main; }

check() { # description, expected substring
  local out
  out=$(bash "$RV" 2>"$WORK/err.log") || true
  if grep -q "$2" <<< "$out"; then
    echo "PASS  $1"
  else
    echo "FAIL  $1 — expected '$2', got '$out'"
    tail -5 "$WORK/err.log"
    FAILED=1
  fi
}

commit "chore: init"
git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
git tag v0.1.0

commit "fix(core): floor the window"
check "fix under v0 proposes a patch" "v0.1.1"

commit "feat(core): add a page size option"
check "feat under v0 proposes a minor" "v0.2.0"

commit "feat(core)!: take instants, not epoch ms"
check "breaking under v0 stays on minor" "v0.2.0"

git tag v1.0.0 && git push -q origin v1.0.0
commit $'fix(core): guard nil\n\nBREAKING CHANGE: callers must pass a window'
check "BREAKING CHANGE footer at v1 proposes a major" "v2.0.0"

git tag v2.0.0 && git push -q origin v2.0.0
commit "[ABC-123] feat(core): add a retry budget"
check "a tracker prefix does not hide the marker" "v2.1.0"

git tag v2.1.0 && git push -q origin v2.1.0

# a PR branch: the range must be the branch's own commits, and the merge
# commit that lands them must never be read as a marker.
git checkout -qb feature
echo x >> f.txt; git add -A; git commit -q -m "feat(core): widen the retry budget"
out=$(bash "$RV" --ref HEAD 2>/dev/null) || true
grep -q "v2.2.0" <<< "$out" && echo "PASS  --ref reads the branch's own commits" \
  || { echo "FAIL  --ref expected v2.2.0, got '$out'"; FAILED=1; }
git checkout -q main
git merge -q --no-ff -m "Merge pull request #7 from feature" feature
git push -q origin main
check "merge commit is not read as a marker" "v2.2.0"

if bash "$RV" --ref HEAD --promote >/dev/null 2>&1; then
  echo "FAIL  --ref with --promote should be refused"; FAILED=1
else
  echo "PASS  --ref with --promote is refused"
fi

git tag v2.2.0 && git push -q origin v2.2.0
commit "plain prose carrying no marker"
err=$(bash "$RV" 2>&1 >/dev/null) || true
grep -q "markers: 0/1" <<< "$err" && echo "PASS  marker coverage reported" || { echo "FAIL  marker coverage"; FAILED=1; }
grep -q "no semver marker in range" <<< "$err" && echo "PASS  unmarked range flagged as a guess" || { echo "FAIL  unmarked range"; FAILED=1; }

exit $FAILED
