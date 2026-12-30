#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
CRAWLER="$SCRIPT_DIR/yt_crawler.py"
VENV_DIR="${YT_DUMP_VENV:-${XDG_CACHE_HOME:-$HOME/.cache}/yt-dump-venv}"
VENV_PY="$VENV_DIR/bin/python3"
VENV_PIP="$VENV_DIR/bin/pip"

if ! command -v python3 >/dev/null 2>&1; then
  echo "VERDICT: ERROR | python3 not found in PATH"
  exit 1
fi

# Offline subcommands (search / info / help) use stdlib only — no venv or network required.
case "${1:-}" in
  search|info|-h|--help|"")
    exec python3 "$CRAWLER" "$@"
    ;;
esac

ensure_venv() {
  if [[ ! -x "$VENV_PY" ]]; then
    mkdir -p "$(dirname "$VENV_DIR")"
    python3 -m venv "$VENV_DIR"
  fi
  if ! "$VENV_PY" -c "import yt_dlp, youtube_transcript_api" >/dev/null 2>&1; then
    echo "[yt-dump] Bootstrapping yt-dlp + youtube-transcript-api in $VENV_DIR..." >&2
    if ! "$VENV_PIP" install --quiet --disable-pip-version-check yt-dlp youtube-transcript-api; then
      echo "VERDICT: NETWORK_UNREACHABLE | Failed to install yt-dlp/youtube-transcript-api into $VENV_DIR"
      exit 10
    fi
  fi
}

if [[ "${1:-}" == "update" ]]; then
  if [[ ! -x "$VENV_PY" ]]; then
    mkdir -p "$(dirname "$VENV_DIR")"
    python3 -m venv "$VENV_DIR"
  fi
  if ! "$VENV_PIP" install --upgrade --quiet --disable-pip-version-check yt-dlp youtube-transcript-api; then
    echo "VERDICT: NETWORK_UNREACHABLE | Failed to upgrade dependencies in $VENV_DIR"
    exit 10
  fi
  VERS="$("$VENV_PY" -c 'import yt_dlp, importlib.metadata as m; print(f"yt-dlp={yt_dlp.version.__version__} youtube-transcript-api={m.version(\"youtube-transcript-api\")}")')"
  echo "VERDICT: OK | updated $VERS venv=$VENV_DIR"
  exit 0
fi

ensure_venv
exec "$VENV_PY" "$CRAWLER" "$@"
