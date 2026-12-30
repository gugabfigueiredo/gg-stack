---
name: yt-dump
description: >-
  Dump an entire YouTube channel or playlist into structured transcripts, metadata,
  descriptions, extracted URLs, Markdown, JSONL, and a searchable SQLite FTS5 index
  via scripts/yt-dump.sh. Use when the user asks to crawl, scrape, archive, update,
  or search transcripts from a YouTube channel or playlist.
---

# yt-dump

Pure data-dump tool wrapping `yt-dlp` (metadata, chapters, descriptions, extracted URLs, and inline `json3` caption URLs) and `youtube-transcript-api` (manual-first transcripts with shared browser cookies, proxy support, jittered pacing, and adaptive 429 cooldown). Keeps its Python virtualenv outside project workspaces by default (`~/.cache/yt-dump-venv`).

## Commands

```bash
# Crawl or incrementally update a channel or playlist (default output: ./dumps/<Channel>/)
<this skill's dir>/scripts/yt-dump.sh crawl @Channel -o dumps

# Fast mode for large channels (100+ videos): flat metadata + transcripts only
<this skill's dir>/scripts/yt-dump.sh crawl @Channel -o dumps --fast --sleep 2 --jitter 2

# High-volume / strict anti-429 crawl (shared browser cookies + optional proxy)
<this skill's dir>/scripts/yt-dump.sh crawl @Channel -o dumps --cookies-from-browser firefox --proxy http://user:pass@host:port

# Include top/pinned comments (captures creator reference links) or other tabs
<this skill's dir>/scripts/yt-dump.sh crawl @Channel -o dumps --comments 10 --tab videos

# Retry only videos whose transcript previously failed
<this skill's dir>/scripts/yt-dump.sh crawl @Channel -o dumps --retry-missing --sleep 3

# Inspect an existing dump (offline, stdlib-only, compact output)
<this skill's dir>/scripts/yt-dump.sh info dumps/<Channel>

# Full-text search an existing dump with timestamp deep links (offline, SQLite FTS5)
<this skill's dir>/scripts/yt-dump.sh search dumps/<Channel> "term1 OR term2" --limit 10

# Upgrade yt-dlp + youtube-transcript-api when YouTube breaks upstream
<this skill's dir>/scripts/yt-dump.sh update
```

Use `-q` on `crawl` when you only need the final `VERDICT:` line.

## Exit Codes & Deterministic Recovery

Read the final `VERDICT:` line and follow this table directly — do not improvise or debug raw `yt-dlp`:

| Exit | Verdict | Next Action |
|---:|---|---|
| `0` | `OK` | Done. Use `info` / `search` or inspect `aggregated.md`. |
| `2` | `PARTIAL` | Crawl finished; listed `missing_ids` have disabled or unavailable transcripts. Only re-run with `--retry-missing` if a transient failure occurred; otherwise report partial count and proceed. |
| `10` | `NETWORK_UNREACHABLE` | Re-run the exact same command with network access enabled. Note: `info` and `search` run offline and never need network. |
| `20` | `RATE_LIMITED` | Adaptive cooldown + circuit-breaker stopped cleanly and saved partial progress. Resume with `--retry-missing --sleep 3 --cooldown 60` (or add `--cookies-from-browser firefox` / `--proxy`). Do not loop blindly. |
| `30` | `EXTRACTOR_OUTDATED` | Run `<this skill's dir>/scripts/yt-dump.sh update` once, then re-run the crawl command. |
| `40` | `AUTH_OR_AGE_RESTRICTED` | Re-run with `--cookies-from-browser firefox` (or `chrome` / `brave`). If it still fails, report the gate to the user. |
| `1` | `ERROR` | Check target URL/path or FTS5 query syntax; fix and retry once. |

## Output Layout

```text
<output>/<Channel>/
├── channel_meta.json          # Channel stats & per-video index
├── aggregated.md              # Single Markdown file (TOC + all chapters & transcripts)
├── corpus.jsonl               # One structured JSON record per video
├── corpus.sqlite              # SQLite FTS5 index (queried by `search`)
└── videos/
    ├── <YYYYMMDD>_<id>.json   # Full raw record (cache unit for incremental runs)
    └── <YYYYMMDD>_<id>.md     # Per-video Markdown with YAML frontmatter
```

## Don't

- Don't run raw `yt-dlp --write-subs` directly — it dumps massive DASH JSON bloat and triplicated `.vtt` lines.
- Don't read all of `aggregated.md` into context just to locate a topic — run `info` and `search` first, then read specific `videos/<date>_<id>.md` files.
- Don't create a venv inside the user's project tree — `yt-dump.sh` manages `YT_DUMP_VENV` automatically.

## Configuration

| Env var | Default | Effect |
|---|---|---|
| `YT_DUMP_VENV` | `${XDG_CACHE_HOME:-$HOME/.cache}/yt-dump-venv` | Persistent virtualenv holding `yt-dlp` and `youtube-transcript-api`. |
| `YT_DUMP_OUTPUT` | `./dumps` | Default base directory for `crawl` when `-o` is omitted. |
| `YT_DUMP_LANGS` | `en,en-US,en-GB` | Default comma-separated transcript language priority when `--langs` is omitted. |
| `YT_DUMP_COOKIES_BROWSER` | *(unset)* | Default browser for `--cookies-from-browser` (shared across `yt-dlp` and transcript session). |
| `YT_DUMP_PROXY` | *(unset)* | Default HTTP/SOCKS proxy URL for `--proxy` (shared across `yt-dlp` and transcript session). |
| `YT_DUMP_SLEEP` | `1.5` | Base pause in seconds between videos (`--sleep`). |
| `YT_DUMP_JITTER` | `1.5` | Max random extra seconds added to `--sleep` (`--jitter`). |
| `YT_DUMP_COOLDOWN` | `30.0` | Adaptive cooldown seconds after a 429 before retrying & doubling base sleep (`--cooldown`). |
