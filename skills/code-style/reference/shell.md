# Shell

Bash, portable across macOS (bash 3.2, BSD tools) and Linux (GNU).

## Skeleton

```bash
#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat >&2 <<'USAGE'
usage: name [--flag value] <arg>

Prints <what stdout carries>.

Env:
  NAME_SOMETHING   what it controls (default: x)

Exit 0 = ok. Exit 1 = the check failed; every miss is printed. Exit 2 = usage.
USAGE
	exit 2
}

repo=""
while [ "$#" -gt 0 ]; do
	case "$1" in
	--repo) repo="${2:-}"; shift 2 ;;
	-h | --help) usage ;;
	*) usage ;;
	esac
done
[ -n "$repo" ] || usage
```

- **Tabs** for indentation.
- `set -euo pipefail` always. Drop `-u` only for a bash 3.2 empty-array case,
  with a `# WHY:` line.
- `usage()` is the documentation: every argument, env var, output shape and
  exit code.

## Conventions

- **Exit codes:** 0 ok, 1 check failed or runtime error, 2 usage or missing
  env/tool.
- **stdout is for machines**: JSON via `jq -n --arg/--argjson`, TSV, or one
  verdict line (`CATS OK`). Hints, progress and next steps go to stderr.
- **Errors are prefixed with the script name** and go to stderr:
  `echo "prs: gh not authenticated" >&2; exit 2`.
- **Collect failures, then report all of them**:
  `misses=(); miss() { misses+=("$1"); }` … `printf 'x: %s\n' "${misses[@]}"`.
- Functions are `name() {`, never `function name`. Variables are `local` and
  lowercase; env config is UPPERCASE, prefixed with the script/skill name,
  with a default: `"${PR_TEST_CMD:-go test ./...}"`.
- Quote every expansion. `printf` for data, `echo` only for fixed text.
  `"${2:-}"` wherever `-u` could trip.
- Check dependencies up front and name the missing one.

## Portability

No `mapfile`, `declare -A`, `${var^^}`, `readarray`, GNU-only flags.
`sed -i.bak` then remove the backup. `tr` for case changes.

## Tests

A sibling `test-<name>.sh`:

- `T=$(mktemp -d); trap 'rm -rf "$T"' EXIT`.
- Stub external commands (`gh`, `curl`, `psql`) as executables in `$T/bin`,
  put first on `PATH`.
- A `check "<behaviour sentence>" '<regex>' "$(command)"` helper printing
  `ok` / `FAIL`, ending in `exit "$fail"`.
- Check names are full behaviour sentences: `"--update of a missing file is
  refused"`.
