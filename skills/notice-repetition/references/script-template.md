# Canonical script template

For `kind: script` and `kind: script, parameterized: true` proposals. The
shape stays repo-agnostic; helper imports flow in from
`discover-target-host.sh`.

```bash
#!/usr/bin/env bash
# <script-name> — <one-line description>
#
# Usage:
#   <script-name> [--<flag>=<value>] [...]
#
# <Expanded usage notes>
set -euo pipefail

# <!-- notice-repetition: extend here -->
# Future `extend-existing` proposals append parameter handling, helper
# imports, and subcommand dispatch above this marker.

<HELPER_IMPORTS>

usage() {
  cat <<USAGE
<script-name> — <description>

  <script-name> [--help]
  <script-name> <subcommand> [args...]

Subcommands:
<SUBCOMMAND_HELP>
USAGE
}

case "${1:-}" in
  -h|--help|"") usage; exit 0 ;;
esac

<SUBCOMMAND_DISPATCH>
```

## Parameterized variant

When a cluster has high input variance and `merge-clusters.sh` proposes a
parameterized superset, the slot-fill adds a `templates/` or `queries/`
directory next to the script:

```
<repo>/<bin_path>/
├── <script-name>
└── <script-name>.d/
    ├── <variant-1>.sql
    ├── <variant-2>.sql
    └── ...
```

The script takes `--query-name=<variant>` and reads from `<script-name>.d/`.
`apply-proposal.sh` seeds the directory with one starter file per observed
variant.

## Helper imports

`discover-target-host.sh` returns `conventions.entry_helpers` listing
executables in the target repo's `bin/` that are commonly sourced. The
slot-fill renders them as `source "<repo_bin_path>/<helper>"` lines. If none,
the section is empty.

## Anchor marker

`<!-- notice-repetition: extend here -->` is the deterministic anchor for
future `extend-existing` edits. Keep the comment exactly as written —
`apply-proposal.sh` greps for that literal string when extending a script.
