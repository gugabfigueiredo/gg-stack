#!/usr/bin/env python3
"""
yt_crawler.py — Hardened YouTube channel/playlist data dumper & FTS5 search CLI.

Subcommands:
  crawl <target> [options]   Crawl channel/playlist into JSON + Markdown + JSONL + SQLite FTS5
  search <dump> <query>      Full-text search an existing dump with timestamp links
  info <dump>                Print compact manifest summary of an existing dump

Exit codes (always paired with a final `VERDICT: ...` line):
  0   OK                     All discovered videos dumped with transcripts
  2   PARTIAL                Dump completed, but some videos lack/disabled transcripts
  10  NETWORK_UNREACHABLE    DNS / connection failure (e.g. offline or network-restricted sandbox)
  20  RATE_LIMITED           Circuit-breaker tripped on HTTP 429 / IP block (partial progress saved)
  30  EXTRACTOR_OUTDATED     yt-dlp extractor broke upstream (run `yt-dump.sh update`)
  40  AUTH_OR_AGE_RESTRICTED YouTube sign-in / bot check / age gate (try --cookies-from-browser)
  1   ERROR                  Invalid target, missing file, or unexpected error
"""

from __future__ import annotations

import argparse
import glob
import json
import os
import random
import re
import sqlite3
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any
from urllib.parse import urlparse

# Exit codes
EXIT_OK = 0
EXIT_ERROR = 1
EXIT_PARTIAL = 2
EXIT_NETWORK = 10
EXIT_RATE_LIMITED = 20
EXIT_EXTRACTOR = 30
EXIT_AUTH = 40

URL_RE = re.compile(r"https?://[^\s<>()\"'\]]+")

NETWORK_SIGNATURES = (
    "failed to resolve",
    "temporary failure in name resolution",
    "nodename nor servname",
    "name or service not known",
    "network is unreachable",
    "connection refused",
    "max retries exceeded",
    "failed to establish a new connection",
    "transporterror",
)

RATE_LIMIT_SIGNATURES = (
    "429",
    "too many requests",
    "ipblocked",
    "requestblocked",
    "blocking requests from your ip",
    "you have been blocked",
)

AUTH_SIGNATURES = (
    "sign in to confirm you",
    "confirm you’re not a bot",
    "confirm you're not a bot",
    "login required",
    "age-restricted",
    "members-only",
    "cookies",
)

EXTRACTOR_SIGNATURES = (
    "unable to extract",
    "signature extraction failed",
    "nsig extraction failed",
    "player response",
    "unsupported url",
)


def classify_error(err: Exception | str) -> str:
    """Classify an exception/message into network, rate_limit, auth, extractor, or other."""
    name = type(err).__name__.lower() if isinstance(err, Exception) else ""
    msg = f"{name} {err}".lower()
    if any(sig in msg for sig in NETWORK_SIGNATURES):
        return "network"
    if any(sig in msg for sig in RATE_LIMIT_SIGNATURES):
        return "rate_limit"
    if any(sig in msg for sig in AUTH_SIGNATURES):
        return "auth"
    if any(sig in msg for sig in EXTRACTOR_SIGNATURES):
        return "extractor"
    return "other"


def emit_verdict(code: int, label: str, detail: str) -> int:
    print(f"VERDICT: {label} | {detail}")
    return code


def normalize_channel_urls(target: str, tab: str = "videos") -> list[str]:
    """Return one or more crawlable YouTube URLs for a @handle, channel URL, or playlist URL."""
    target = target.strip()
    tabs = ["videos", "shorts", "streams"] if tab == "all" else [tab]

    if target.startswith("@"):
        return [f"https://www.youtube.com/{target}/{t}" for t in tabs]
    if not target.startswith(("http://", "https://")):
        return [f"https://www.youtube.com/@{target}/{t}" for t in tabs]

    parsed = urlparse(target)
    path = parsed.path.rstrip("/")
    is_bare_channel = (
        "playlist" not in path
        and "watch" not in path
        and not path.endswith(("/videos", "/shorts", "/streams"))
        and (
            path.startswith("/@")
            or path.startswith("/channel/")
            or path.startswith("/c/")
            or path.startswith("/user/")
        )
    )
    if is_bare_channel:
        return [f"{parsed.scheme}://{parsed.netloc}{path}/{t}" for t in tabs]
    return [target]


def slugify_channel(name: str) -> str:
    cleaned = re.sub(r"[^A-Za-z0-9._-]+", "_", name.strip()).strip("_")
    return cleaned or "channel"


def fmt_timestamp(seconds: float | int | None) -> str:
    if seconds is None:
        return "00:00"
    total = max(0, int(seconds))
    h, rem = divmod(total, 3600)
    m, s = divmod(rem, 60)
    return f"{h:d}:{m:02d}:{s:02d}" if h else f"{m:02d}:{s:02d}"


def fmt_upload_date(raw: str | None) -> str:
    if raw and len(raw) == 8 and raw.isdigit():
        return f"{raw[:4]}-{raw[4:6]}-{raw[6:8]}"
    return raw or "unknown"


def extract_urls(text: str) -> list[str]:
    if not text:
        return []
    seen: set[str] = set()
    urls: list[str] = []
    for match in URL_RE.findall(text):
        url = match.rstrip(".,;:!?)'\"")
        if url not in seen:
            seen.add(url)
            urls.append(url)
    return urls


def sleep_with_jitter(base: float, jitter: float) -> None:
    delay = max(0.0, base) + (random.uniform(0.0, max(0.0, jitter)) if jitter > 0 else 0.0)
    if delay > 0:
        time.sleep(delay)


def base_ytdlp_opts(
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
) -> dict[str, Any]:
    opts: dict[str, Any] = {
        "quiet": True,
        "no_warnings": True,
    }
    if cookies_from_browser:
        opts["cookiesfrombrowser"] = (cookies_from_browser,)
    if proxy:
        opts["proxy"] = proxy
    return opts


def build_http_session_and_api(
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
    quiet: bool = False,
) -> tuple[Any, Any]:
    """Create a shared requests.Session (with optional browser cookies & proxy) and YouTubeTranscriptApi."""
    import requests
    from youtube_transcript_api import YouTubeTranscriptApi
    from youtube_transcript_api.proxies import GenericProxyConfig

    session = requests.Session()
    session.headers.update({"Accept-Language": "en-US,en;q=0.9"})

    if proxy:
        session.proxies.update({"http": proxy, "https": proxy})

    if cookies_from_browser:
        try:
            from yt_dlp import cookies as ytdlp_cookies

            jar = ytdlp_cookies.extract_cookies_from_browser(cookies_from_browser)
            for cookie in jar:
                session.cookies.set_cookie(cookie)
        except Exception as e:
            if not quiet:
                print(
                    f"  [warn] could not load browser cookies ({cookies_from_browser}) into transcript session: {e}",
                    file=sys.stderr,
                )

    proxy_cfg = GenericProxyConfig(http_url=proxy, https_url=proxy) if proxy else None
    api = YouTubeTranscriptApi(proxy_config=proxy_cfg, http_client=session)
    return session, api


def list_channel_entries(
    urls: list[str],
    max_videos: int | None = None,
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    """Enumerate video entries via yt-dlp flat extraction across requested tab URLs."""
    import yt_dlp

    opts: dict[str, Any] = {
        **base_ytdlp_opts(cookies_from_browser, proxy),
        "extract_flat": "in_playlist",
        "skip_download": True,
        "ignoreerrors": False,
    }
    if max_videos:
        opts["playlistend"] = max_videos

    channel_info: dict[str, Any] = {}
    seen_ids: set[str] = set()
    entries: list[dict[str, Any]] = []

    for url in urls:
        with yt_dlp.YoutubeDL(opts) as ydl:
            info = ydl.extract_info(url, download=False)
        if not info:
            continue

        if not channel_info:
            raw_ch = info.get("channel") or info.get("uploader") or info.get("title") or "unknown"
            raw_ch = re.sub(r"\s+-\s+(Videos|Shorts|Live|Streams)$", "", raw_ch).strip()
            channel_info = {
                "source_url": urls[0],
                "source_urls": urls,
                "channel": raw_ch,
                "channel_id": info.get("channel_id") or info.get("id"),
                "channel_url": info.get("channel_url") or info.get("uploader_url") or url,
                "channel_description": info.get("description") or "",
            }

        raw_entries = info.get("entries") if "entries" in info and info["entries"] is not None else [info]
        for e in raw_entries:
            if not e or not e.get("id"):
                continue
            vid = e["id"]
            if vid not in seen_ids:
                seen_ids.add(vid)
                entries.append(e)
            if max_videos and len(entries) >= max_videos:
                break
        if max_videos and len(entries) >= max_videos:
            break

    if not channel_info:
        raise RuntimeError(f"Unable to extract channel info from {urls[0]}")

    channel_info["video_count_discovered"] = len(entries)
    return channel_info, entries


def build_fast_metadata(entry: dict[str, Any], channel_info: dict[str, Any]) -> dict[str, Any]:
    vid = entry["id"]
    raw_date = entry.get("upload_date") or ""
    desc = entry.get("description") or ""
    return {
        "id": vid,
        "url": f"https://www.youtube.com/watch?v={vid}",
        "short_url": f"https://youtu.be/{vid}",
        "title": entry.get("title") or vid,
        "channel": channel_info.get("channel") or "",
        "channel_id": channel_info.get("channel_id") or "",
        "upload_date": fmt_upload_date(raw_date),
        "upload_date_raw": raw_date,
        "duration_seconds": entry.get("duration"),
        "duration_str": fmt_timestamp(entry.get("duration")),
        "view_count": entry.get("view_count"),
        "like_count": None,
        "categories": [],
        "tags": [],
        "description": desc,
        "extracted_urls": extract_urls(desc),
        "chapters": [],
        "top_comments": [],
        "available_captions": {},
        "metadata_mode": "fast",
    }


def _pick_json3_track(
    caption_map: dict[str, list[dict[str, Any]]] | None,
    languages: list[str],
) -> tuple[str, str] | None:
    """Select the best (lang_code, json3_url) from a yt-dlp subtitles/automatic_captions dict."""
    if not caption_map:
        return None

    expanded = list(languages)
    if any(l.startswith("en") for l in languages) and "en-orig" not in expanded:
        expanded.append("en-orig")

    exact_matches: list[str] = [lang for lang in expanded if lang in caption_map]
    prefix_matches: list[str] = []
    for lang in languages:
        prefix = lang.split("-")[0]
        for avail in caption_map:
            if avail not in exact_matches and avail not in prefix_matches and (
                avail == prefix or avail.startswith(prefix + "-")
            ):
                prefix_matches.append(avail)

    for lang in exact_matches + prefix_matches:
        for fmt in caption_map.get(lang) or []:
            if fmt.get("ext") == "json3" and fmt.get("url"):
                return lang, fmt["url"]
    return None


def parse_json3_payload(video_id: str, raw: dict[str, Any]) -> tuple[list[dict[str, Any]], list[str]]:
    segments: list[dict[str, Any]] = []
    texts: list[str] = []
    for ev in raw.get("events", []):
        if "segs" not in ev:
            continue
        clean = re.sub(
            r"\s+",
            " ",
            "".join(s.get("utf8", "") for s in ev["segs"]),
        ).strip()
        if not clean:
            continue
        start = round(float(ev.get("tStartMs", 0)) / 1000.0, 2)
        dur = round(float(ev.get("dDurationMs", 0)) / 1000.0, 2)
        segments.append(
            {
                "start": start,
                "duration": dur,
                "timestamp": fmt_timestamp(start),
                "timestamp_url": f"https://youtu.be/{video_id}?t={int(start)}",
                "text": clean,
            }
        )
        texts.append(clean)
    return segments, texts


def fetch_video_metadata(
    video_id: str,
    languages: list[str],
    max_comments: int = 0,
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
) -> tuple[dict[str, Any], dict[str, tuple[str, str] | None]]:
    """Fetch full metadata (no video, no subtitles) via yt-dlp, plus inline json3 caption URLs."""
    import yt_dlp

    opts: dict[str, Any] = {
        **base_ytdlp_opts(cookies_from_browser, proxy),
        "skip_download": True,
        "writesubtitles": False,
        "writeautomaticsub": False,
    }
    if max_comments > 0:
        opts["getcomments"] = True
        opts["extractor_args"] = {
            "youtube": {
                "comment_sort": ["top"],
                "max_comments": [str(max_comments), "all", "0", "0"],
            }
        }

    video_url = f"https://www.youtube.com/watch?v={video_id}"
    with yt_dlp.YoutubeDL(opts) as ydl:
        info = ydl.extract_info(video_url, download=False)

    if not info:
        raise RuntimeError(f"No metadata returned for {video_id}")

    description = info.get("description") or ""
    raw_chapters = info.get("chapters") or []
    chapters = [
        {
            "title": ch.get("title", ""),
            "start_time": ch.get("start_time", 0),
            "end_time": ch.get("end_time"),
            "timestamp": fmt_timestamp(ch.get("start_time", 0)),
            "timestamp_url": f"https://youtu.be/{video_id}?t={int(ch.get('start_time', 0))}",
        }
        for ch in raw_chapters
    ]

    comments_out: list[dict[str, Any]] = []
    comment_urls: list[str] = []
    if max_comments > 0 and info.get("comments"):
        for c in info["comments"][:max_comments]:
            text = c.get("text") or ""
            comments_out.append(
                {
                    "author": c.get("author"),
                    "is_pinned": bool(c.get("is_pinned")),
                    "is_uploader": bool(c.get("author_is_uploader")),
                    "like_count": c.get("like_count", 0),
                    "text": text,
                }
            )
            if c.get("is_pinned") or c.get("author_is_uploader"):
                comment_urls.extend(extract_urls(text))

    desc_urls = extract_urls(description)
    all_urls = list(dict.fromkeys(desc_urls + comment_urls))

    manual_map = info.get("subtitles") or {}
    auto_map = info.get("automatic_captions") or {}

    inline_tracks: dict[str, tuple[str, str] | None] = {
        "manual": _pick_json3_track(manual_map, languages),
        "auto": _pick_json3_track(auto_map, languages),
    }

    meta = {
        "id": video_id,
        "url": video_url,
        "short_url": f"https://youtu.be/{video_id}",
        "title": info.get("title") or "",
        "channel": info.get("channel") or info.get("uploader") or "",
        "channel_id": info.get("channel_id") or "",
        "upload_date": fmt_upload_date(info.get("upload_date")),
        "upload_date_raw": info.get("upload_date") or "",
        "duration_seconds": info.get("duration"),
        "duration_str": fmt_timestamp(info.get("duration")),
        "view_count": info.get("view_count"),
        "like_count": info.get("like_count"),
        "categories": info.get("categories") or [],
        "tags": info.get("tags") or [],
        "description": description,
        "extracted_urls": all_urls,
        "chapters": chapters,
        "top_comments": comments_out,
        "available_captions": {
            "manual": sorted(manual_map.keys()),
            "auto_count": len(auto_map),
        },
        "metadata_mode": "full",
    }
    return meta, inline_tracks


def fetch_transcript_from_inline_tracks(
    session: Any,
    video_id: str,
    inline_tracks: dict[str, tuple[str, str] | None],
) -> dict[str, Any] | None:
    """Download single best json3 caption URL already returned by yt-dlp (avoids 2nd watch-page hit)."""
    for source_type in ("manual", "auto"):
        track = inline_tracks.get(source_type)
        if not track:
            continue
        lang_code, url = track
        try:
            resp = session.get(url, timeout=20)
            if resp.status_code == 429:
                return {
                    "status": "error",
                    "error_kind": "rate_limit",
                    "backend": "yt-dlp-inline-json3",
                    "source_type": "missing",
                    "language": None,
                    "language_code": None,
                    "error": "HTTP 429 on inline json3 caption URL",
                    "segment_count": 0,
                    "word_count": 0,
                    "segments": [],
                    "full_text": "",
                }
            if resp.status_code != 200:
                continue
            raw = resp.json()
            segments, texts = parse_json3_payload(video_id, raw)
            if segments:
                return {
                    "status": "ok",
                    "error_kind": None,
                    "backend": "yt-dlp-inline-json3",
                    "source_type": source_type,
                    "language": lang_code,
                    "language_code": lang_code,
                    "error": None,
                    "segment_count": len(segments),
                    "word_count": sum(len(t.split()) for t in texts),
                    "segments": segments,
                    "full_text": " ".join(texts),
                }
        except Exception as e:
            kind = classify_error(e)
            if kind in ("network", "rate_limit"):
                return {
                    "status": "error",
                    "error_kind": kind,
                    "backend": "yt-dlp-inline-json3",
                    "source_type": "missing",
                    "language": None,
                    "language_code": None,
                    "error": str(e),
                    "segment_count": 0,
                    "word_count": 0,
                    "segments": [],
                    "full_text": "",
                }
            continue
    return None


def fetch_transcript_via_ytdlp_fallback(
    video_id: str,
    languages: list[str],
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
) -> dict[str, Any]:
    """Single-video fallback using yt-dlp json3 subtitles if youtube-transcript-api fails."""
    import yt_dlp

    video_url = f"https://www.youtube.com/watch?v={video_id}"
    with tempfile.TemporaryDirectory(prefix="ytdump_fb_") as tmp:
        for mode, write_manual, write_auto in (
            ("manual", True, False),
            ("auto", False, True),
        ):
            opts: dict[str, Any] = {
                **base_ytdlp_opts(cookies_from_browser, proxy),
                "skip_download": True,
                "writesubtitles": write_manual,
                "writeautomaticsub": write_auto,
                "subtitleslangs": languages + (["en-orig"] if "en" in languages else []),
                "subtitlesformat": "json3",
                "outtmpl": os.path.join(tmp, "%(id)s.%(ext)s"),
            }
            try:
                with yt_dlp.YoutubeDL(opts) as ydl:
                    ydl.download([video_url])
            except Exception as e:
                err_kind = classify_error(e)
                if err_kind in ("network", "rate_limit", "auth"):
                    return {
                        "status": "error",
                        "error_kind": err_kind,
                        "backend": "yt-dlp-json3",
                        "source_type": "missing",
                        "language": None,
                        "language_code": None,
                        "error": str(e),
                        "segment_count": 0,
                        "word_count": 0,
                        "segments": [],
                        "full_text": "",
                    }
                continue

            json3_files = sorted(glob.glob(os.path.join(tmp, f"{video_id}.*.json3")))
            if not json3_files:
                continue

            chosen_file = json3_files[0]
            lang_code = Path(chosen_file).name.split(".")[-2]
            raw = json.loads(Path(chosen_file).read_text(encoding="utf-8"))
            segments, texts = parse_json3_payload(video_id, raw)

            if segments:
                return {
                    "status": "ok",
                    "error_kind": None,
                    "backend": "yt-dlp-json3",
                    "source_type": mode,
                    "language": lang_code,
                    "language_code": lang_code,
                    "error": None,
                    "segment_count": len(segments),
                    "word_count": sum(len(t.split()) for t in texts),
                    "segments": segments,
                    "full_text": " ".join(texts),
                }

    return {
        "status": "missing",
        "error_kind": None,
        "backend": "yt-dlp-json3",
        "source_type": "missing",
        "language": None,
        "language_code": None,
        "error": "No subtitles found via yt-dlp fallback",
        "segment_count": 0,
        "word_count": 0,
        "segments": [],
        "full_text": "",
    }


def fetch_transcript(
    session: Any,
    api: Any,
    video_id: str,
    languages: list[str],
    inline_tracks: dict[str, tuple[str, str] | None] | None = None,
    retries: int = 2,
    backoff_base: float = 2.0,
    allow_ytdlp_fallback: bool = True,
    cookies_from_browser: str | None = None,
    proxy: str | None = None,
    quiet: bool = False,
) -> dict[str, Any]:
    """
    Fetch best single transcript (manual-first):
      1. Inline json3 URL already returned by yt-dlp metadata (avoids a 2nd watch-page hit).
      2. youtube-transcript-api (sharing browser cookies & proxy).
      3. Optional single-video yt-dlp json3 fallback.
    """
    from youtube_transcript_api import (
        NoTranscriptFound,
        TranscriptsDisabled,
        VideoUnavailable,
    )

    if inline_tracks and (inline_tracks.get("manual") or inline_tracks.get("auto")):
        inline_res = fetch_transcript_from_inline_tracks(session, video_id, inline_tracks)
        if inline_res is not None:
            if inline_res["status"] == "ok" or inline_res.get("error_kind") == "network":
                return inline_res
            if not quiet and inline_res.get("error_kind") == "rate_limit":
                print(f"    [fallback] inline json3 hit 429 for {video_id}; trying youtube-transcript-api...", file=sys.stderr)

    last_error: str | None = None
    last_kind: str = "other"

    for attempt in range(1, retries + 1):
        try:
            transcript_list = api.list(video_id)
            chosen = None
            source_type = "missing"

            try:
                chosen = transcript_list.find_manually_created_transcript(languages)
                source_type = "manual"
            except NoTranscriptFound:
                try:
                    chosen = transcript_list.find_generated_transcript(languages)
                    source_type = "auto"
                except NoTranscriptFound:
                    available = list(transcript_list)
                    if available:
                        chosen = available[0]
                        source_type = "auto" if chosen.is_generated else "manual"

            if chosen is None:
                return {
                    "status": "missing",
                    "error_kind": None,
                    "backend": "youtube-transcript-api",
                    "source_type": "missing",
                    "language": None,
                    "language_code": None,
                    "error": "No transcript tracks available",
                    "segment_count": 0,
                    "word_count": 0,
                    "segments": [],
                    "full_text": "",
                }

            fetched = chosen.fetch()
            segments: list[dict[str, Any]] = []
            texts: list[str] = []
            for snip in fetched:
                clean = re.sub(r"\s+", " ", (snip.text or "")).strip()
                if not clean:
                    continue
                start = round(float(snip.start), 2)
                dur = round(float(snip.duration), 2)
                segments.append(
                    {
                        "start": start,
                        "duration": dur,
                        "timestamp": fmt_timestamp(start),
                        "timestamp_url": f"https://youtu.be/{video_id}?t={int(start)}",
                        "text": clean,
                    }
                )
                texts.append(clean)

            return {
                "status": "ok",
                "error_kind": None,
                "backend": "youtube-transcript-api",
                "source_type": source_type,
                "language": chosen.language,
                "language_code": chosen.language_code,
                "error": None,
                "segment_count": len(segments),
                "word_count": sum(len(t.split()) for t in texts),
                "segments": segments,
                "full_text": " ".join(texts),
            }

        except (TranscriptsDisabled, VideoUnavailable) as e:
            return {
                "status": "unavailable",
                "error_kind": None,
                "backend": "youtube-transcript-api",
                "source_type": "missing",
                "language": None,
                "language_code": None,
                "error": str(e),
                "segment_count": 0,
                "word_count": 0,
                "segments": [],
                "full_text": "",
            }
        except Exception as e:
            last_error = str(e)
            last_kind = classify_error(e)
            if last_kind in ("network", "rate_limit", "auth"):
                break
            if attempt < retries:
                wait = backoff_base ** attempt
                if not quiet:
                    print(f"    [retry {attempt}/{retries}] transcript error; sleeping {wait:.1f}s...", file=sys.stderr)
                time.sleep(wait)

    if allow_ytdlp_fallback and last_kind not in ("network", "rate_limit") and not inline_tracks:
        if not quiet:
            print(f"    [fallback] trying yt-dlp json3 for {video_id}...", file=sys.stderr)
        fb = fetch_transcript_via_ytdlp_fallback(
            video_id,
            languages,
            cookies_from_browser=cookies_from_browser,
            proxy=proxy,
        )
        if fb["status"] == "ok":
            return fb
        if fb.get("error_kind") in ("rate_limit", "auth", "network"):
            return fb

    return {
        "status": "error",
        "error_kind": last_kind,
        "backend": "youtube-transcript-api",
        "source_type": "missing",
        "language": None,
        "language_code": None,
        "error": last_error,
        "segment_count": 0,
        "word_count": 0,
        "segments": [],
        "full_text": "",
    }


def group_segments_by_chapters(
    segments: list[dict[str, Any]],
    chapters: list[dict[str, Any]],
    chunk_seconds: int = 60,
) -> list[dict[str, Any]]:
    """Group transcript segments into chapters (if present) or fixed time windows."""
    if not segments:
        return []

    if chapters:
        blocks: list[dict[str, Any]] = []
        for idx, ch in enumerate(chapters):
            start = float(ch.get("start_time", 0))
            end = ch.get("end_time")
            if end is None and idx + 1 < len(chapters):
                end = float(chapters[idx + 1].get("start_time", 0))
            ch_segs = [
                s
                for s in segments
                if s["start"] >= start and (end is None or s["start"] < float(end))
            ]
            blocks.append(
                {
                    "heading": ch.get("title") or f"Chapter {idx + 1}",
                    "start": start,
                    "timestamp": ch.get("timestamp") or fmt_timestamp(start),
                    "timestamp_url": ch.get("timestamp_url") or "",
                    "text": " ".join(s["text"] for s in ch_segs),
                }
            )
        return blocks

    blocks = []
    cur_start = segments[0]["start"]
    cur_url = segments[0]["timestamp_url"]
    cur_texts: list[str] = []
    for seg in segments:
        if cur_texts and (seg["start"] - cur_start) >= chunk_seconds:
            blocks.append(
                {
                    "heading": fmt_timestamp(cur_start),
                    "start": cur_start,
                    "timestamp": fmt_timestamp(cur_start),
                    "timestamp_url": cur_url,
                    "text": " ".join(cur_texts),
                }
            )
            cur_start = seg["start"]
            cur_url = seg["timestamp_url"]
            cur_texts = [seg["text"]]
        else:
            cur_texts.append(seg["text"])
    if cur_texts:
        blocks.append(
            {
                "heading": fmt_timestamp(cur_start),
                "start": cur_start,
                "timestamp": fmt_timestamp(cur_start),
                "timestamp_url": cur_url,
                "text": " ".join(cur_texts),
            }
        )
    return blocks


def render_video_markdown(record: dict[str, Any], include_frontmatter: bool = True) -> str:
    tr = record.get("transcript") or {}
    lines: list[str] = []

    if include_frontmatter:
        safe_title = (record.get("title") or "").replace('"', '\\"')
        lines.extend(
            [
                "---",
                f'id: "{record.get("id", "")}"',
                f'title: "{safe_title}"',
                f'channel: "{record.get("channel", "")}"',
                f'upload_date: "{record.get("upload_date", "")}"',
                f'duration: "{record.get("duration_str", "")}"',
                f'url: "{record.get("url", "")}"',
                f'transcript_status: "{tr.get("status", "missing")}"',
                f'transcript_source: "{tr.get("source_type", "missing")}"',
                f'transcript_backend: "{tr.get("backend") or ""}"',
                f'transcript_language: "{tr.get("language_code") or ""}"',
                f'word_count: {tr.get("word_count", 0)}',
                "---",
                "",
            ]
        )

    lines.append(f"# {record.get('title', '')}")
    lines.append("")
    lines.append(
        f"- **URL:** {record.get('url', '')}  \n"
        f"- **Published:** {record.get('upload_date', '')} | "
        f"**Duration:** {record.get('duration_str', '')} | "
        f"**Views:** {record.get('view_count', 'N/A')}  \n"
        f"- **Transcript:** `{tr.get('source_type', 'missing')}` "
        f"(`{tr.get('language_code') or 'none'}`, {tr.get('word_count', 0)} words)"
    )
    lines.append("")

    desc = (record.get("description") or "").strip()
    if desc:
        lines.append("## Description")
        lines.append("")
        lines.append(desc)
        lines.append("")

    urls = record.get("extracted_urls") or []
    if urls:
        lines.append("## Extracted URLs")
        lines.append("")
        for u in urls:
            lines.append(f"- {u}")
        lines.append("")

    chapters = record.get("chapters") or []
    if chapters:
        lines.append("## Chapters")
        lines.append("")
        for ch in chapters:
            lines.append(f"- [{ch['timestamp']}]({ch['timestamp_url']}) {ch['title']}")
        lines.append("")

    lines.append("## Transcript")
    lines.append("")
    blocks = group_segments_by_chapters(tr.get("segments") or [], chapters)
    if not blocks:
        lines.append(f"*(No transcript available: {tr.get('error') or 'missing'})*")
        lines.append("")
    else:
        for b in blocks:
            if chapters:
                lines.append(f"### [{b['timestamp']}]({b['timestamp_url']}) {b['heading']}")
                lines.append("")
                lines.append(b["text"] or "*(no speech in chapter)*")
                lines.append("")
            else:
                lines.append(f"**[{b['timestamp']}]({b['timestamp_url']})** {b['text']}")
                lines.append("")

    return "\n".join(lines).rstrip() + "\n"


def build_sqlite_index(db_path: Path, records: list[dict[str, Any]]) -> None:
    tmp_db = db_path.with_suffix(".sqlite.tmp")
    if tmp_db.exists():
        tmp_db.unlink()
    conn = sqlite3.connect(tmp_db)
    try:
        cur = conn.cursor()
        cur.executescript(
            """
            CREATE TABLE videos (
                id TEXT PRIMARY KEY,
                title TEXT,
                channel TEXT,
                upload_date TEXT,
                duration_seconds INTEGER,
                url TEXT,
                view_count INTEGER,
                description TEXT,
                transcript_status TEXT,
                transcript_source TEXT,
                transcript_language TEXT,
                word_count INTEGER
            );
            CREATE TABLE video_urls (
                video_id TEXT,
                url TEXT
            );
            CREATE TABLE chapters (
                video_id TEXT,
                idx INTEGER,
                title TEXT,
                start_time REAL,
                timestamp_url TEXT
            );
            CREATE VIRTUAL TABLE transcript_fts USING fts5(
                video_id UNINDEXED,
                title,
                upload_date UNINDEXED,
                chapter,
                start_seconds UNINDEXED,
                timestamp_url UNINDEXED,
                text
            );
            """
        )

        for r in records:
            tr = r.get("transcript") or {}
            cur.execute(
                "INSERT INTO videos VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                (
                    r["id"],
                    r.get("title", ""),
                    r.get("channel", ""),
                    r.get("upload_date", ""),
                    r.get("duration_seconds"),
                    r.get("url", ""),
                    r.get("view_count"),
                    r.get("description", ""),
                    tr.get("status", "missing"),
                    tr.get("source_type", "missing"),
                    tr.get("language_code"),
                    tr.get("word_count", 0),
                ),
            )
            for u in r.get("extracted_urls") or []:
                cur.execute("INSERT INTO video_urls VALUES (?, ?)", (r["id"], u))

            chapters = r.get("chapters") or []
            for idx, ch in enumerate(chapters):
                cur.execute(
                    "INSERT INTO chapters VALUES (?, ?, ?, ?, ?)",
                    (r["id"], idx, ch.get("title", ""), ch.get("start_time", 0), ch.get("timestamp_url", "")),
                )

            blocks = group_segments_by_chapters(tr.get("segments") or [], chapters, chunk_seconds=45)
            for b in blocks:
                if b["text"]:
                    cur.execute(
                        "INSERT INTO transcript_fts VALUES (?, ?, ?, ?, ?, ?, ?)",
                        (
                            r["id"],
                            r.get("title", ""),
                            r.get("upload_date", ""),
                            b["heading"] if chapters else "",
                            b["start"],
                            b["timestamp_url"],
                            b["text"],
                        ),
                    )
        conn.commit()
    finally:
        conn.close()
    tmp_db.replace(db_path)


def write_aggregates(
    out_dir: Path,
    channel_info: dict[str, Any],
    records: list[dict[str, Any]],
    order: str = "oldest",
) -> None:
    reverse = order == "newest"
    ordered = sorted(records, key=lambda r: (r.get("upload_date_raw") or "", r.get("id") or ""), reverse=reverse)

    with (out_dir / "corpus.jsonl").open("w", encoding="utf-8") as f:
        for r in ordered:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")

    agg_lines = [
        f"# {channel_info.get('channel', 'Channel')} — Full Transcript Dump",
        "",
        f"- **Source:** {channel_info.get('source_url', '')}",
        f"- **Crawled:** {datetime.now(timezone.utc).strftime('%Y-%m-%d %H:%M UTC')}",
        f"- **Videos:** {len(ordered)} "
        f"(manual: {sum(1 for r in ordered if (r.get('transcript') or {}).get('source_type') == 'manual')}, "
        f"auto: {sum(1 for r in ordered if (r.get('transcript') or {}).get('source_type') == 'auto')}, "
        f"missing: {sum(1 for r in ordered if (r.get('transcript') or {}).get('status') != 'ok')})",
        f"- **Total Words:** {sum((r.get('transcript') or {}).get('word_count', 0) for r in ordered):,}",
        "",
        "## Index",
        "",
        "| # | Date | Duration | Transcript | Words | Title |",
        "|---:|---|---:|---|---:|---|",
    ]
    for idx, r in enumerate(ordered, start=1):
        tr = r.get("transcript") or {}
        agg_lines.append(
            f"| {idx} | {r.get('upload_date', '')} | {r.get('duration_str', '')} | "
            f"{tr.get('source_type', 'missing')} | {tr.get('word_count', 0):,} | "
            f"[{r.get('title', '')}]({r.get('url', '')}) |"
        )
    agg_lines.extend(["", "---", ""])

    for r in ordered:
        agg_lines.append(render_video_markdown(r, include_frontmatter=False))
        agg_lines.append("\n---\n")

    (out_dir / "aggregated.md").write_text("\n".join(agg_lines), encoding="utf-8")

    meta = {
        **channel_info,
        "crawled_at_utc": datetime.now(timezone.utc).isoformat(),
        "videos_dumped": len(ordered),
        "transcripts_ok": sum(1 for r in ordered if (r.get("transcript") or {}).get("status") == "ok"),
        "transcripts_manual": sum(1 for r in ordered if (r.get("transcript") or {}).get("source_type") == "manual"),
        "transcripts_auto": sum(1 for r in ordered if (r.get("transcript") or {}).get("source_type") == "auto"),
        "transcripts_missing": sum(1 for r in ordered if (r.get("transcript") or {}).get("status") != "ok"),
        "total_words": sum((r.get("transcript") or {}).get("word_count", 0) for r in ordered),
        "videos": [
            {
                "id": r["id"],
                "upload_date": r.get("upload_date"),
                "duration_str": r.get("duration_str"),
                "title": r.get("title"),
                "url": r.get("url"),
                "chapters_count": len(r.get("chapters") or []),
                "urls_count": len(r.get("extracted_urls") or []),
                "transcript_status": (r.get("transcript") or {}).get("status"),
                "transcript_source": (r.get("transcript") or {}).get("source_type"),
                "word_count": (r.get("transcript") or {}).get("word_count", 0),
            }
            for r in ordered
        ],
    }
    (out_dir / "channel_meta.json").write_text(json.dumps(meta, ensure_ascii=False, indent=2), encoding="utf-8")

    build_sqlite_index(out_dir / "corpus.sqlite", ordered)


def load_existing_records(videos_dir: Path) -> dict[str, tuple[Path, dict[str, Any]]]:
    existing: dict[str, tuple[Path, dict[str, Any]]] = {}
    if not videos_dir.exists():
        return existing
    for p in videos_dir.glob("*.json"):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
            if data.get("id"):
                existing[data["id"]] = (p, data)
        except Exception:
            continue
    return existing


def cmd_crawl(args: argparse.Namespace) -> int:
    urls = normalize_channel_urls(args.target, tab=args.tab)
    languages = [x.strip() for x in args.langs.split(",") if x.strip()]

    if not args.quiet:
        print(f"[1/3] Discovering videos at: {', '.join(urls)}")

    try:
        channel_info, entries = list_channel_entries(
            urls,
            max_videos=args.max_videos,
            cookies_from_browser=args.cookies_from_browser,
            proxy=args.proxy,
        )
    except Exception as e:
        kind = classify_error(e)
        if kind == "network":
            return emit_verdict(EXIT_NETWORK, "NETWORK_UNREACHABLE", f"Cannot reach YouTube ({e})")
        if kind == "rate_limit":
            return emit_verdict(EXIT_RATE_LIMITED, "RATE_LIMITED", f"YouTube blocked discovery ({e})")
        if kind == "auth":
            return emit_verdict(
                EXIT_AUTH,
                "AUTH_OR_AGE_RESTRICTED",
                f"YouTube requested sign-in/cookies ({e}). Retry with --cookies-from-browser firefox|chrome",
            )
        if kind == "extractor":
            return emit_verdict(
                EXIT_EXTRACTOR,
                "EXTRACTOR_OUTDATED",
                f"yt-dlp failed to parse channel ({e}). Run `yt-dump.sh update`",
            )
        return emit_verdict(EXIT_ERROR, "ERROR", f"Channel discovery failed: {e}")

    channel_slug = slugify_channel(channel_info["channel"])
    out_dir = Path(args.output) / channel_slug
    videos_dir = out_dir / "videos"
    videos_dir.mkdir(parents=True, exist_ok=True)

    existing = load_existing_records(videos_dir)
    session, api = build_http_session_and_api(
        cookies_from_browser=args.cookies_from_browser,
        proxy=args.proxy,
        quiet=args.quiet,
    )
    records: list[dict[str, Any]] = []
    cached_ids: set[str] = set()

    if not args.quiet:
        print(f"      Channel: {channel_info['channel']} ({len(entries)} videos discovered, {len(existing)} cached)")
        print(f"      Output:  {out_dir.resolve()}")
        print("[2/3] Fetching metadata & transcripts...")

    current_sleep = max(0.0, args.sleep)
    consecutive_rate_limits = 0
    consecutive_auth = 0
    aborted_reason: tuple[int, str, str] | None = None

    def fetch_with_adaptive_cooldown(
        vid: str,
        inline_tracks: dict[str, tuple[str, str] | None] | None,
    ) -> dict[str, Any]:
        nonlocal current_sleep, consecutive_rate_limits
        tr = fetch_transcript(
            session,
            api,
            vid,
            languages,
            inline_tracks=inline_tracks,
            allow_ytdlp_fallback=not args.no_fallback,
            cookies_from_browser=args.cookies_from_browser,
            proxy=args.proxy,
            quiet=args.quiet,
        )
        if tr.get("error_kind") == "rate_limit" and args.cooldown > 0:
            consecutive_rate_limits += 1
            if consecutive_rate_limits < args.max_consecutive_blocks:
                cool = args.cooldown * consecutive_rate_limits + random.uniform(0.0, 5.0)
                current_sleep = min(max(current_sleep * 2.0, 2.0), 15.0)
                if not args.quiet:
                    print(
                        f"    [cooldown] rate limit on {vid}; pausing {cool:.1f}s "
                        f"(new base sleep={current_sleep:.1f}s) before single retry...",
                        file=sys.stderr,
                    )
                time.sleep(cool)
                tr = fetch_transcript(
                    session,
                    api,
                    vid,
                    languages,
                    inline_tracks=None,
                    allow_ytdlp_fallback=not args.no_fallback,
                    cookies_from_browser=args.cookies_from_browser,
                    proxy=args.proxy,
                    quiet=args.quiet,
                )
                if tr.get("error_kind") != "rate_limit":
                    consecutive_rate_limits = 0
                    return tr
                consecutive_rate_limits += 1
            return tr

        if tr.get("error_kind") == "rate_limit":
            consecutive_rate_limits += 1
        else:
            consecutive_rate_limits = 0
        return tr

    for idx, entry in enumerate(entries, start=1):
        vid = entry["id"]
        title_hint = entry.get("title") or vid

        if vid in existing and not args.refresh:
            old_path, old_rec = existing[vid]
            if args.since and old_rec.get("upload_date_raw") and old_rec["upload_date_raw"] < args.since:
                continue
            old_status = (old_rec.get("transcript") or {}).get("status")
            if old_status == "ok" or not args.retry_missing:
                if not args.quiet:
                    print(f"  [{idx}/{len(entries)}] CACHED  {vid} | {old_rec.get('title', title_hint)}")
                records.append(old_rec)
                cached_ids.add(vid)
                continue

            if not args.quiet:
                print(f"  [{idx}/{len(entries)}] RETRY   {vid} | {old_rec.get('title', title_hint)}")
            tr = fetch_with_adaptive_cooldown(vid, inline_tracks=None)
            old_rec["transcript"] = tr
            old_path.write_text(json.dumps(old_rec, ensure_ascii=False, indent=2), encoding="utf-8")
            old_path.with_suffix(".md").write_text(render_video_markdown(old_rec), encoding="utf-8")
            records.append(old_rec)
            cached_ids.add(vid)
            if consecutive_rate_limits >= args.max_consecutive_blocks:
                aborted_reason = (
                    EXIT_RATE_LIMITED,
                    "RATE_LIMITED",
                    f"Circuit-breaker tripped after {consecutive_rate_limits} consecutive blocks at item {idx}/{len(entries)}. "
                    f"Partial progress saved to {out_dir}. Resume with: --retry-missing --sleep 3",
                )
                break
            if idx < len(entries):
                sleep_with_jitter(current_sleep, args.jitter)
            continue

        if not args.quiet:
            print(f"  [{idx}/{len(entries)}] FETCH   {vid} | {title_hint}")

        inline_tracks: dict[str, tuple[str, str] | None] | None = None
        if args.fast:
            meta = build_fast_metadata(entry, channel_info)
        else:
            try:
                meta, inline_tracks = fetch_video_metadata(
                    vid,
                    languages=languages,
                    max_comments=args.comments,
                    cookies_from_browser=args.cookies_from_browser,
                    proxy=args.proxy,
                )
                consecutive_auth = 0
            except Exception as e:
                kind = classify_error(e)
                if kind == "network":
                    aborted_reason = (EXIT_NETWORK, "NETWORK_UNREACHABLE", f"Lost network at {vid}: {e}")
                    break
                if kind == "rate_limit":
                    consecutive_rate_limits += 1
                    if consecutive_rate_limits >= args.max_consecutive_blocks:
                        aborted_reason = (
                            EXIT_RATE_LIMITED,
                            "RATE_LIMITED",
                            f"Circuit-breaker tripped on metadata at {idx}/{len(entries)}. Resume with --sleep 3",
                        )
                        break
                    if args.cooldown > 0:
                        cool = args.cooldown * consecutive_rate_limits + random.uniform(0.0, 5.0)
                        current_sleep = min(max(current_sleep * 2.0, 2.0), 15.0)
                        if not args.quiet:
                            print(f"    [cooldown] metadata rate limit on {vid}; pausing {cool:.1f}s...", file=sys.stderr)
                        time.sleep(cool)
                if kind == "auth":
                    consecutive_auth += 1
                    if consecutive_auth >= args.max_consecutive_blocks:
                        aborted_reason = (
                            EXIT_AUTH,
                            "AUTH_OR_AGE_RESTRICTED",
                            f"Repeated auth/bot checks at {idx}/{len(entries)}. Retry with --cookies-from-browser firefox|chrome",
                        )
                        break
                meta = build_fast_metadata(entry, channel_info)
                meta["metadata_error"] = str(e)

        if args.since and meta.get("upload_date_raw") and meta["upload_date_raw"] < args.since:
            if not args.quiet:
                print(f"           -> skipped (older than {args.since}: {meta['upload_date']})")
            continue

        tr = fetch_with_adaptive_cooldown(vid, inline_tracks=inline_tracks)

        if tr.get("error_kind") == "network":
            aborted_reason = (EXIT_NETWORK, "NETWORK_UNREACHABLE", f"Network failed during transcript fetch for {vid}")
            break

        record = {**meta, "transcript": tr}
        date_prefix = record.get("upload_date_raw") or "unknown"
        stem = f"{date_prefix}_{vid}"
        (videos_dir / f"{stem}.json").write_text(json.dumps(record, ensure_ascii=False, indent=2), encoding="utf-8")
        (videos_dir / f"{stem}.md").write_text(render_video_markdown(record), encoding="utf-8")
        records.append(record)
        cached_ids.add(vid)

        if not args.quiet:
            print(
                f"           -> {record['upload_date']} | {record['duration_str']} | "
                f"ch={len(record['chapters'])} | tr={tr['status']}({tr['source_type']}/{tr.get('backend')}, {tr.get('word_count', 0)}w)"
            )

        if consecutive_rate_limits >= args.max_consecutive_blocks:
            aborted_reason = (
                EXIT_RATE_LIMITED,
                "RATE_LIMITED",
                f"Circuit-breaker tripped after {consecutive_rate_limits} consecutive blocks at item {idx}/{len(entries)}. "
                f"Partial progress saved to {out_dir}. Resume with: --retry-missing --sleep 3",
            )
            break

        if idx < len(entries):
            sleep_with_jitter(current_sleep, args.jitter)

    for vid, (_, old_rec) in existing.items():
        if vid not in cached_ids and not args.since:
            records.append(old_rec)

    if records:
        if not args.quiet:
            print("[3/3] Rebuilding aggregates (channel_meta.json, aggregated.md, corpus.jsonl, corpus.sqlite)...")
        write_aggregates(out_dir, channel_info, records, order=args.order)

    if aborted_reason:
        return emit_verdict(*aborted_reason)

    ok_count = sum(1 for r in records if (r.get("transcript") or {}).get("status") == "ok")
    manual_count = sum(1 for r in records if (r.get("transcript") or {}).get("source_type") == "manual")
    auto_count = sum(1 for r in records if (r.get("transcript") or {}).get("source_type") == "auto")
    total_words = sum((r.get("transcript") or {}).get("word_count", 0) for r in records)
    missing_ids = [r["id"] for r in records if (r.get("transcript") or {}).get("status") != "ok"]

    summary = (
        f"videos={len(records)} ok={ok_count} (manual={manual_count}, auto={auto_count}) "
        f"missing={len(missing_ids)} words={total_words:,} dir={out_dir}"
    )
    if missing_ids:
        sample = ",".join(missing_ids[:10])
        return emit_verdict(EXIT_PARTIAL, "PARTIAL", f"{summary} missing_ids=[{sample}]")
    return emit_verdict(EXIT_OK, "OK", summary)


def resolve_dump_file(dump_arg: str, filename: str) -> Path:
    p = Path(dump_arg)
    if p.is_file():
        return p
    candidate = p / filename
    if candidate.exists():
        return candidate
    raise FileNotFoundError(f"Could not find {filename} in {dump_arg}")


def cmd_search(args: argparse.Namespace) -> int:
    try:
        db_path = resolve_dump_file(args.dump, "corpus.sqlite")
    except FileNotFoundError as e:
        return emit_verdict(EXIT_ERROR, "ERROR", str(e))

    conn = sqlite3.connect(db_path)
    try:
        sql = (
            "SELECT video_id, upload_date, title, chapter, timestamp_url, "
            "snippet(transcript_fts, 6, '[', ']', '...', 14) "
            "FROM transcript_fts WHERE transcript_fts MATCH ?"
        )
        params: list[Any] = [args.query]
        if args.video:
            sql += " AND video_id = ?"
            params.append(args.video)
        sql += " ORDER BY bm25(transcript_fts) LIMIT ?"
        params.append(args.limit)

        rows = conn.execute(sql, params).fetchall()
    except sqlite3.OperationalError as e:
        return emit_verdict(EXIT_ERROR, "ERROR", f"Invalid FTS5 query '{args.query}': {e}")
    finally:
        conn.close()

    if args.json:
        payload = [
            {
                "video_id": r[0],
                "upload_date": r[1],
                "title": r[2],
                "chapter": r[3],
                "timestamp_url": r[4],
                "snippet": r[5],
            }
            for r in rows
        ]
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        for r in rows:
            ch = f" | {r[3]}" if r[3] else ""
            print(f"[{r[1]}] {r[2]}{ch} -> {r[4]}")
            print(f"  {r[5]}")

    return emit_verdict(EXIT_OK, "OK", f"matches={len(rows)} query={args.query!r} db={db_path}")


def cmd_info(args: argparse.Namespace) -> int:
    try:
        meta_path = resolve_dump_file(args.dump, "channel_meta.json")
    except FileNotFoundError as e:
        return emit_verdict(EXIT_ERROR, "ERROR", str(e))

    meta = json.loads(meta_path.read_text(encoding="utf-8"))
    vids = meta.get("videos") or []
    dates = [v["upload_date"] for v in vids if v.get("upload_date") and v["upload_date"] != "unknown"]
    span = f"{min(dates)} .. {max(dates)}" if dates else "unknown"
    missing = [v["id"] for v in vids if v.get("transcript_status") != "ok"]

    print(f"Channel:     {meta.get('channel')} ({meta.get('source_url')})")
    print(f"Crawled UTC: {meta.get('crawled_at_utc')}")
    print(f"Date span:   {span}")
    print(
        f"Videos:      {meta.get('videos_dumped')} "
        f"(ok={meta.get('transcripts_ok')}, manual={meta.get('transcripts_manual')}, "
        f"auto={meta.get('transcripts_auto')}, missing={meta.get('transcripts_missing')})"
    )
    print(f"Total words: {meta.get('total_words', 0):,}")
    if missing:
        print(f"Missing IDs: {', '.join(missing[:15])}")
    print("Videos:")
    for v in vids:
        print(
            f"  {v.get('upload_date')} | {v.get('duration_str')} | {v.get('transcript_source'):6s} | "
            f"{v.get('word_count', 0):5d}w | ch={v.get('chapters_count', 0):2d} | {v.get('id')} | {v.get('title')}"
        )
    return emit_verdict(EXIT_OK, "OK", f"channel={meta.get('channel')} videos={meta.get('videos_dumped')}")


def _env_float(name: str, default: float) -> float:
    raw = os.environ.get(name)
    if not raw:
        return default
    try:
        return float(raw)
    except ValueError:
        return default


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="yt-dump", description="YouTube channel transcript dumper & FTS5 search CLI.")
    sub = parser.add_subparsers(dest="command", required=True)

    # crawl
    p_crawl = sub.add_parser("crawl", help="Crawl a YouTube channel or playlist")
    p_crawl.add_argument("target", help="@handle, channel URL, or playlist URL")
    p_crawl.add_argument(
        "-o",
        "--output",
        default=os.environ.get("YT_DUMP_OUTPUT") or "dumps",
        help="Base output directory (default: $YT_DUMP_OUTPUT or ./dumps)",
    )
    p_crawl.add_argument("--tab", choices=["videos", "shorts", "streams", "all"], default="videos", help="Channel tab (default: videos)")
    p_crawl.add_argument(
        "--langs",
        default=os.environ.get("YT_DUMP_LANGS") or "en,en-US,en-GB",
        help="Comma-separated language priority (default: $YT_DUMP_LANGS or en,en-US,en-GB)",
    )
    p_crawl.add_argument("--max-videos", type=int, default=None, help="Limit number of videos")
    p_crawl.add_argument("--since", default=None, help="Only include videos on/after YYYYMMDD")
    p_crawl.add_argument("--fast", action="store_true", help="Skip per-video yt-dlp metadata fetch (5-10x faster; no chapters/descriptions)")
    p_crawl.add_argument("--comments", type=int, default=0, help="Fetch up to N top comments per video")
    p_crawl.add_argument(
        "--cookies-from-browser",
        default=os.environ.get("YT_DUMP_COOKIES_BROWSER") or None,
        help="Browser for cookies shared across yt-dlp & transcripts (default: $YT_DUMP_COOKIES_BROWSER)",
    )
    p_crawl.add_argument(
        "--proxy",
        default=os.environ.get("YT_DUMP_PROXY") or None,
        help="HTTP/SOCKS proxy URL shared across yt-dlp & transcripts (default: $YT_DUMP_PROXY)",
    )
    p_crawl.add_argument(
        "--sleep",
        type=float,
        default=_env_float("YT_DUMP_SLEEP", 1.5),
        help="Base seconds between videos (default: $YT_DUMP_SLEEP or 1.5)",
    )
    p_crawl.add_argument(
        "--jitter",
        type=float,
        default=_env_float("YT_DUMP_JITTER", 1.5),
        help="Random extra seconds added to --sleep (default: $YT_DUMP_JITTER or 1.5)",
    )
    p_crawl.add_argument(
        "--cooldown",
        type=float,
        default=_env_float("YT_DUMP_COOLDOWN", 30.0),
        help="Adaptive cooldown seconds on a 429 before retrying & slowing down (default: $YT_DUMP_COOLDOWN or 30.0)",
    )
    p_crawl.add_argument("--max-consecutive-blocks", type=int, default=2, help="Circuit-breaker limit on consecutive 429/blocks (default: 2)")
    p_crawl.add_argument("--order", choices=["oldest", "newest"], default="oldest", help="Sort order in aggregates (default: oldest)")
    p_crawl.add_argument("--refresh", action="store_true", help="Re-fetch cached videos")
    p_crawl.add_argument("--retry-missing", action="store_true", help="Re-fetch transcripts only for previously missing/failed videos")
    p_crawl.add_argument("--no-fallback", action="store_true", help="Disable yt-dlp json3 single-video fallback")
    p_crawl.add_argument("-q", "--quiet", action="store_true", help="Print only final VERDICT line")
    p_crawl.set_defaults(func=cmd_crawl)

    # search
    p_search = sub.add_parser("search", help="Full-text search an existing channel dump")
    p_search.add_argument("dump", help="Path to channel dump dir or corpus.sqlite")
    p_search.add_argument("query", help="SQLite FTS5 query (e.g. 'capacitor OR refresh')")
    p_search.add_argument("--limit", type=int, default=15, help="Max results (default: 15)")
    p_search.add_argument("--video", default=None, help="Restrict search to a single video ID")
    p_search.add_argument("--json", action="store_true", help="Output JSON instead of compact text")
    p_search.set_defaults(func=cmd_search)

    # info
    p_info = sub.add_parser("info", help="Print compact summary of an existing channel dump")
    p_info.add_argument("dump", help="Path to channel dump dir or channel_meta.json")
    p_info.set_defaults(func=cmd_info)

    return parser


def main(argv: list[str] | None = None) -> int:
    argv = list(sys.argv[1:] if argv is None else argv)
    if argv and argv[0] not in ("crawl", "search", "info", "-h", "--help"):
        argv.insert(0, "crawl")
    parser = build_parser()
    args = parser.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
