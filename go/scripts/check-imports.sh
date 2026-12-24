#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat >&2 <<'EOF2'
usage: scripts/check-imports.sh

Fails when a package in any module imports a gg-stack package its role does not allow:

  concept   one concept's rules             nothing
  contract  wire types and client in pkg/   nothing
  service   rules over several packages     concepts, contracts
  adapter   one IO frontier                 concepts, contracts, services
  library   one outside API                 patterns
  pattern   a problem solved for any API    nothing
  assembly  what is built on patterns       libraries, patterns, other assemblies

Contracts are the packages under a module's pkg/; the other roles are listed
below. A package in no list is an adapter, except the binaries under cmd/, which
wire everything. Any package may import what is nested under it.
EOF2
  exit 2
}

[[ -z "${1-}" ]] || usage

concepts="api/internal/bookmark"
services="worker/internal/titles"
libraries="library/titlefetch httpclient/remoteapi"
patterns="patterns/progress patterns/lastknown patterns/memorybudget patterns/setup httpclient/sessionresolver httpclient/sharedpacer httpclient/pages httpclient/apierror
  httpclient/retrypolicy httpclient/remotejob httpclient/timewindow httpclient/splitting httpclient/bulk
  temporal/fanout temporal/stopping temporal/cleanup temporal/outcome temporal/resume temporal/turns temporal/reconcile
  worker/internal/delivery"
assemblies="httpclient/internal/remoteclients temporal/longrun temporal/internal/copying"

cd "$(dirname "$0")/.."
root="github.com/gugabfigueiredo/gg-stack/go"
packages=""
while read -r mod; do
  packages+="$(go list -C "$(dirname "$mod")" -f '{{.ImportPath}} {{join .Imports " "}}' ./...)"$'\n'
done < <(find . -name go.mod | sort)

has() { [[ " ${1//$'\n'/ } " == *" $2 "* ]]; }

bad=0
while read -r path imports; do
  [[ -n "$path" ]] || continue
  pkg="${path#"$root/"}"
  case "$pkg" in */cmd/*) continue ;; esac

  if has "$concepts" "$pkg"; then
    role=concept permit=""
  elif [[ "$pkg" == */pkg/* ]]; then
    role=contract permit=""
  elif has "$services" "$pkg"; then
    role=service permit="$concepts"
  elif has "$libraries" "$pkg"; then
    role=library permit="$patterns"
  elif has "$patterns" "$pkg"; then
    role=pattern permit=""
  elif has "$assemblies" "$pkg"; then
    role=assembly permit="$libraries $patterns $assemblies"
  else
    role=adapter permit="$concepts $services"
  fi

  for imp in $imports; do
    case "$imp" in
      "$path"/*) continue ;;
      "$root"/*) imp="${imp#"$root/"}" ;;
      *) continue ;;
    esac
    has "$permit" "$imp" && continue
    [[ "$imp" == */pkg/* && "$role" =~ ^(service|adapter)$ ]] && continue
    echo "check-imports: $role $pkg imports $imp" >&2
    bad=1
  done
done <<<"$packages"

[[ $bad -eq 0 ]] || exit 1
echo "check-imports: ok"
