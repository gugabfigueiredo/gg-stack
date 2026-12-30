# Canonical install.sh shape

Every skill that mutates state outside its own directory (`~/.claude/settings.json`,
a repo `CLAUDE.md`, a launchd job, etc.) ships an `install.sh` following this
shape. Idempotent. Backed up. Reversible.

```bash
#!/usr/bin/env bash
# install.sh — <skill-name> self-installer
#
# Idempotent. Re-runs are no-ops. `--uninstall` reverses everything using the
# `.installed` marker as reference.
set -euo pipefail

SKILL_DIR="$(cd "$(dirname "$0")/.." && pwd)"
SKILL_NAME="$(basename "$SKILL_DIR")"
MARKER="$SKILL_DIR/.installed"
SETTINGS="$HOME/.claude/settings.json"

usage() {
  cat <<USAGE
install.sh — $SKILL_NAME self-installer

  install.sh             # install (idempotent)
  install.sh --uninstall # reverse using .installed marker
  install.sh --status    # report install state
USAGE
}

ts() { date -u +%Y%m%dT%H%M%SZ; }

backup_settings() {
  [ -f "$SETTINGS" ] || return 0
  cp "$SETTINGS" "${SETTINGS}.bak-$(ts)"
}

# --- install ---

do_install() {
  if [ -f "$MARKER" ]; then
    echo "$SKILL_NAME: already installed ($(cat "$MARKER"))"
    return 0
  fi

  backup_settings

  # 1. Patch settings.json via jq merge (idempotent — does not clobber other hooks).
  if [ -f "$SETTINGS" ]; then
    tmp=$(mktemp)
    jq '. * <PATCH_JSON>' "$SETTINGS" > "$tmp" && mv "$tmp" "$SETTINGS"
  else
    mkdir -p "$(dirname "$SETTINGS")"
    echo '<PATCH_JSON>' > "$SETTINGS"
  fi

  # 2. Append ambient directives to repo CLAUDE.md only if not present.
  <AMBIENT_DIRECTIVE_APPEND>

  # 3. Mark installed.
  printf 'installed_at=%s\nversion=%s\n' "$(ts)" "<VERSION>" > "$MARKER"
  echo "$SKILL_NAME: installed."
}

# --- uninstall ---

do_uninstall() {
  if [ ! -f "$MARKER" ]; then
    echo "$SKILL_NAME: not installed (no marker)"
    return 0
  fi

  backup_settings

  # 1. Remove hook entries from settings.json.
  if [ -f "$SETTINGS" ]; then
    tmp=$(mktemp)
    jq '<UNINSTALL_JQ>' "$SETTINGS" > "$tmp" && mv "$tmp" "$SETTINGS"
  fi

  # 2. Remove ambient directive line.
  <AMBIENT_DIRECTIVE_REMOVE>

  rm -f "$MARKER"
  echo "$SKILL_NAME: uninstalled."
}

# --- status ---

do_status() {
  if [ -f "$MARKER" ]; then
    echo "$SKILL_NAME: installed"
    cat "$MARKER"
  else
    echo "$SKILL_NAME: not installed"
  fi
}

case "${1:-}" in
  --uninstall) do_uninstall ;;
  --status)    do_status ;;
  -h|--help)   usage ;;
  "")          do_install ;;
  *)           usage; exit 2 ;;
esac
```

## Slot variables

| Token | Meaning |
|---|---|
| `<PATCH_JSON>` | jq merge object — the settings.json patch this skill needs. |
| `<UNINSTALL_JQ>` | jq filter that removes the same hooks on uninstall. |
| `<AMBIENT_DIRECTIVE_APPEND>` | shell block appending the ambient directive (idempotent). |
| `<AMBIENT_DIRECTIVE_REMOVE>` | shell block removing the directive on uninstall. |
| `<VERSION>` | skill version, e.g. `1.0.0`. |

## Idempotency rules

1. **Detect prior install via `.installed` marker.** Re-runs are no-op.
2. **Back up `settings.json` to `.settings.json.bak-<ts>`** before patching.
3. **Append ambient directive only if not already present** — grep for the
   exact line first.
4. **Uninstall must be exact reverse.** Same line, same hook entries, removed.
