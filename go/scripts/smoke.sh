#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF'
usage: scripts/smoke.sh [-p port]

Builds every binary, migrates a scratch database, starts the API on it, adds a
dead page and one that is only missing for now with the CLI, waits for the
worker, one bookmark at a time, to get past the dead one, exports them all, and
stops both services. Checks the exit codes of every binary on the way.
Exits non-zero on the first mismatch.

  -p port   port to listen on (default 18080)
EOF
  exit 2
}

die() {
  echo "smoke: $*" >&2
  exit 1
}

port=18080
while getopts ":p:h" opt; do
  case "$opt" in
    p) port="$OPTARG" ;;
    *) usage ;;
  esac
done

command -v curl >/dev/null || die "curl is required"

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT

for m in api worker cli; do
  go build -C "$root/$m" -o "$work/" ./cmd/... || die "build of $m failed"
done

exits() {
  local want=$1 got=0
  shift
  "$@" >/dev/null 2>&1 || got=$?
  [[ "$got" == "$want" ]] || die "$(basename "$1") ${*:2} exited $got, want $want"
}

unset BOOKMARKS_DB
exits 1 "$work/server"
exits 1 "$work/migrate" up
exits 1 env BOOKMARKS_REFRESH_BATCH=0 "$work/worker"
exits 2 "$work/migrate"
exits 2 "$work/bookmarks"

export BOOKMARKS_DB="$work/bookmarks.db"
exits 1 "$work/server"
"$work/migrate" up >/dev/null || die "migrate up failed"

base="http://127.0.0.1:$port"
export BOOKMARKS_API_URL="$base"

BOOKMARKS_ADDR="127.0.0.1:$port" "$work/server" >"$work/server.json" 2>&1 &
pids+=($!)
for _ in $(seq 50); do
  curl -fs "$base/ready" >/dev/null && break
  sleep 0.1
done
curl -fs "$base/ready" >/dev/null || die "server never got ready; log: $(cat "$work/server.json")"

"$work/bookmarks" add "http://127.0.0.1:1/" >/dev/null || die "add of a dead page failed"

page="$base/bookmarks/2"
want="$(printf '2\t127.0.0.1:%s\t%s' "$port" "$page")"

got=$("$work/bookmarks" add "$page") || die "add failed; log: $(cat "$work/server.json")"
[[ "$got" == "$want" ]] || die "unexpected add output: $got"
got=$("$work/bookmarks" list -limit 1) || die "list failed"
[[ "$got" == "$want" ]] || die "unexpected list output: $got"

exits 1 "$work/bookmarks" add "ftp://x"
exits 1 "$work/bookmarks" add "$page"

untitled=$(curl -fs "$base/bookmarks/untitled")
[[ "$untitled" == *'"id":1,'*'"id":2,'* ]] || die "bookmarks 1 and 2 are not waiting for a title: $untitled"

env -u BOOKMARKS_DB BOOKMARKS_REFRESH_BATCH=1 BOOKMARKS_REFRESH_INTERVAL=100ms BOOKMARKS_FIRST_RETRY=1h "$work/worker" >"$work/worker.json" 2>&1 &
pids+=($!)
for _ in $(seq 50); do
  untitled=$(curl -fs "$base/bookmarks/untitled")
  [[ "$untitled" != *'"id":2,'* ]] && break
  sleep 0.1
done
[[ "$untitled" == "[]" ]] || die "worker left $untitled; log: $(cat "$work/worker.json")"
dead=$(curl -fs "$base/bookmarks/1")
[[ "$dead" == *'"titleTries":1'* ]] || die "the dead page was not deferred once: $dead"
served=$(curl -fs "$base/bookmarks/2")
[[ "$served" != *'"titleTries":1'* ]] || die "the page that answers was deferred: $served"

"$work/bookmarks" export "$work/all.tsv" || die "export failed"
[[ $(cut -f1 "$work/all.tsv" | tr '\n' ' ') == "2 1 " ]] || die "unexpected export: $(cat "$work/all.tsv")"
exits 1 "$work/bookmarks" export "$work/all.tsv"

for p in "${pids[@]}"; do
  kill -TERM "$p"
  wait "$p" || die "a service exited $? after SIGTERM, want 0"
done
pids=()

echo "smoke: ok"
