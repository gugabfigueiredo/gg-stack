#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: test/setup.sh

Runs test/setup_test.py in a throwaway Docker container: another system, no network, nothing of
this machine but a read-only copy of the repo. Every case there starts from an empty home.
The first run builds the image, which needs the network.
USAGE
	exit 2
}
[[ "$#" -eq 0 ]] || usage

here="$(cd "$(dirname "$0")" && pwd -P)"
root="$(dirname "$here")"
copy="$(mktemp -d)"
trap 'rm -rf "$copy"' EXIT
git -C "$root" ls-files -z --cached --others --exclude-standard | (cd "$root" && xargs -0 sh -c 'for f; do [ ! -e "$f" ] || printf "%s\0" "$f"; done' _) |
	tar -C "$root" --null -T - -cf - | tar -C "$copy" -xf -
git -C "$copy" init -q
chmod 755 "$copy"

docker build -q -t gg-stack-setup-test - <<'IMAGE' >/dev/null
FROM debian:stable-slim
RUN apt-get update -qq && apt-get install -qqy --no-install-recommends git python3 bash jq ca-certificates >/dev/null
RUN useradd -m someone
USER someone
IMAGE
docker run --rm --network none -v "$copy:/gg-stack:ro" -e HOME=/home/someone gg-stack-setup-test \
	sh -c 'git config --global --add safe.directory "*" && exec python3 /gg-stack/test/all.py setup'
