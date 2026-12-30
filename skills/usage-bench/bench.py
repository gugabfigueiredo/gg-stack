#!/usr/bin/env python3
"""usage-bench: mine ~/.claude/projects/ transcripts into a DuckDB+Parquet warehouse.

Step 2 surface: `bench ingest` streams JSONL into raw_records with byte-offset
watermarking. Downstream steps (refresh, report) materialise canonical fact
tables on top of raw_records.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import sys
import urllib.error
import urllib.request
from dataclasses import dataclass
from datetime import date, datetime, timedelta, timezone
from pathlib import Path
from typing import Optional

import duckdb
import yaml

HOME = Path.home()
TRANSCRIPTS = HOME / ".claude" / "projects"
HERE = Path(__file__).parent.resolve()
DATA = Path(os.environ.get("USAGE_BENCH_HOME")
            or Path(os.environ.get("AGENT_STATE_DIR") or HOME / ".agents" / "state") / "usage-bench")
WAREHOUSE = DATA / "warehouse"
STATE_DB = WAREHOUSE / "state.duckdb"
PARQUET = WAREHOUSE / "parquet"
PRICES_YAML = DATA / "prices.yaml"
PRICES_SEED = HERE / "prices.seed.yaml"
PRICES_FRESHNESS_DAYS = 90
# There is no pricing API — /v1/models returns capabilities and context windows
# but no rates. This docs page is the only machine-readable source, and it
# publishes all five lanes as absolute $/MTok, so no multiplier math is needed.
PRICING_URL = "https://platform.claude.com/docs/en/about-claude/pricing.md"
# Header keyword -> prices.yaml rate key. Matched against the table header so a
# column reorder upstream doesn't silently shift values into the wrong lane.
PRICING_COLUMNS = {
    "base input": "input",
    "5m cache": "cache_write_5m",
    "1h cache": "cache_write_1h",
    "cache hits": "cache_read",
    "output": "output",
}
# Models that must appear in a parsed table for it to be trusted.
PRICING_ANCHORS = ("claude-opus-4-8", "claude-sonnet-4-6", "claude-haiku-4-5")
# Every fetched rate table is kept verbatim here and identified by a content
# hash (the "price tag"), so a report's money can always be traced back to the
# exact table that produced it.
PRICE_SNAPSHOTS = DATA / "prices" / "snapshots"
FIXTURES_YAML = DATA / "verify_fixtures.yaml"
SKILLS_DIR = HOME / ".claude" / "skills"
SNAPSHOTS_DIR = DATA / "snapshots"
CHANGES_YAML = Path(os.environ.get("USAGE_BENCH_CHANGES") or HOME / ".config" / "usage-bench" / "changes.yaml")
RETENTION_DAYS = int(os.environ.get("USAGE_BENCH_RETENTION_DAYS") or 30)


def _retention_cutoff() -> float | None:
    """Epoch seconds before which a transcript falls out of the warehouse; None keeps everything."""
    if RETENTION_DAYS <= 0:
        return None
    return (datetime.now(timezone.utc) - timedelta(days=RETENTION_DAYS)).timestamp()


def _in_window(path: Path, cutoff: float | None) -> bool:
    return cutoff is None or path.stat().st_mtime >= cutoff
PROJECT_DIR = Path(os.environ["USAGE_BENCH_PROJECT_DIR"]) if os.environ.get("USAGE_BENCH_PROJECT_DIR") else None

BURN_IN_HOURS = 24
# Divisor for the no-auth snapshot fallback. Rough for English prose+markdown;
# only ever used for snapshot-to-snapshot deltas, never absolute comparison.
CHARS_PER_TOKEN = 3.7

# --- Eras -------------------------------------------------------------------
# The report always evaluates the N most recent eras, so its width stays fixed
# as setup changes accumulate. Older eras stay in the warehouse and stay
# queryable; they just drop off the comparison tables.
REPORT_ERAS = 3
# Eras are declared in changes.yaml: any entry carrying an `era:` key opens a
# new one. Everything before the first boundary is `baseline_era`. Adding a
# setup change there and re-running `refresh` grows the report a column — no
# code edit, no re-ingest.
_ERA_CACHE: Optional[tuple[str, list[tuple[datetime, str]]]] = None


def _era_timeline() -> tuple[str, list[tuple[datetime, str]]]:
    """(baseline_name, [(boundary_ts, era_name), ...]) sorted chronologically."""
    global _ERA_CACHE
    if _ERA_CACHE is not None:
        return _ERA_CACHE
    baseline, boundaries = "before", []
    if CHANGES_YAML.exists():
        cfg = yaml.safe_load(CHANGES_YAML.read_text()) or {}
        baseline = cfg.get("baseline_era") or baseline
        for entry in cfg.get("changes") or []:
            if not entry.get("era"):
                continue                      # annotation-only change
            d = entry["date"]
            if isinstance(d, str):
                d = date.fromisoformat(d)
            t = str(entry.get("time") or "00:00:00Z").replace("Z", "+00:00")
            boundaries.append((
                datetime.fromisoformat(f"{d.isoformat()}T{t}"), str(entry["era"]),
            ))
    boundaries.sort(key=lambda b: b[0])
    _ERA_CACHE = (baseline, boundaries)
    return _ERA_CACHE


def _era_specs() -> dict[str, dict]:
    """era name -> {started, change, spec} describing the setup it ran under.

    Era ids are neutral by design, so this is where the report (and any
    analysis) learns what each column actually WAS.
    """
    if not CHANGES_YAML.exists():
        return {}
    cfg = yaml.safe_load(CHANGES_YAML.read_text()) or {}
    baseline, boundaries = _era_timeline()
    out = {baseline: {
        "started": None,
        "change": "Baseline — configuration before the first recorded change",
        "spec": cfg.get("baseline_spec") or {},
    }}
    starts = {name: ts for ts, name in boundaries}
    for entry in cfg.get("changes") or []:
        name = entry.get("era")
        if not name:
            continue
        out[str(name)] = {
            "started": starts.get(str(name)),
            "change": entry.get("change", ""),
            "spec": entry.get("spec") or {},
        }
    return out


def _open_questions() -> list[str]:
    """Known caveats about the era timeline, for the report's Risks section.

    Top-level `open_questions:` plus any `open_question:` on an era entry. This
    is state, not documentation: it belongs next to the data it qualifies so it
    goes stale when the data does, instead of rotting in a skill file or README
    that nothing re-reads. Only eras being reported on contribute.
    """
    if not CHANGES_YAML.exists():
        return []
    cfg = yaml.safe_load(CHANGES_YAML.read_text()) or {}
    out = [str(q) for q in (cfg.get("open_questions") or [])]
    reported = set(report_eras())
    for entry in cfg.get("changes") or []:
        q = entry.get("open_question")
        if q and str(entry.get("era", "")) in reported:
            out.append(f"`{entry['era']}`: {q}")
    return out


def era_names() -> list[str]:
    """Era column order: baseline first, then each boundary chronologically."""
    baseline, boundaries = _era_timeline()
    return [baseline] + [name for _, name in boundaries]


def report_eras() -> list[str]:
    """The eras the report compares: the REPORT_ERAS most recent, oldest first."""
    return era_names()[-REPORT_ERAS:]


def _era_in_sql(eras: list[str]) -> str:
    """`era IN (...)` over the reported eras, for restricting comparison tables."""
    return "era IN (" + ", ".join(f"'{e}'" for e in eras) + ")"


def _era_for(ts: datetime) -> str:
    """Era a timestamp falls in — the latest boundary at or before it."""
    baseline, boundaries = _era_timeline()
    era = baseline
    for boundary_ts, name in boundaries:
        if ts >= boundary_ts:
            era = name
        else:
            break
    return era


def _era_case_sql(col: str = "ts") -> str:
    """SQL CASE mirroring _era_for, for re-stamping and view definitions."""
    baseline, boundaries = _era_timeline()
    if not boundaries:
        return f"'{baseline}'"
    # Walk newest-first so the first matching WHEN wins.
    whens = " ".join(
        f"WHEN {col} >= TIMESTAMPTZ '{ts.isoformat()}' THEN '{name}'"
        for ts, name in reversed(boundaries)
    )
    return f"CASE {whens} ELSE '{baseline}' END"


def _burnin_exclusion_sql(col: str = "ts") -> str:
    """Exclude the settling window after every boundary, not just the first.

    A config change needs time to land, so the first BURN_IN_HOURS after each
    era boundary is dropped from rate-based metrics.
    """
    _, boundaries = _era_timeline()
    if not boundaries:
        return "TRUE"
    clauses = []
    for ts, _name in boundaries:
        end = ts + timedelta(hours=BURN_IN_HOURS)
        clauses.append(
            f"NOT ({col} >= TIMESTAMPTZ '{ts.isoformat()}'"
            f" AND {col} < TIMESTAMPTZ '{end.isoformat()}')"
        )
    return "(" + " AND ".join(clauses) + ")"

# Parquet path globs used by views. DuckDB resolves these against cwd, so we
# pass absolute paths into the SQL at view-creation time.
TURNS_GLOB = str(PARQUET / "turns" / "**" / "*.parquet")
TOOL_CALLS_GLOB = str(PARQUET / "tool_calls" / "**" / "*.parquet")
USER_PROMPTS_GLOB = str(PARQUET / "user_prompts" / "**" / "*.parquet")

DDL = """
CREATE TABLE IF NOT EXISTS _ingest_state (
    file_path TEXT PRIMARY KEY,
    inode BIGINT,
    size_bytes BIGINT,
    last_byte_offset BIGINT,
    sha256_first_4kb TEXT,
    ingested_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS raw_records (
    pk TEXT PRIMARY KEY,
    uuid TEXT,
    record_type TEXT,
    session_id TEXT,
    ts TIMESTAMPTZ,
    project_dir TEXT,
    file_path TEXT,
    line_offset BIGINT,
    raw JSON,
    era TEXT,
    ingested_at TIMESTAMPTZ
);

-- Daily totals of turns that prune removed from raw_records; daily_usage adds
-- them back so cost and model history outlive the retention window.
CREATE TABLE IF NOT EXISTS pruned_daily (
    date DATE,
    model TEXT,
    era TEXT,
    n_turns BIGINT,
    n_sessions BIGINT,
    in_tokens HUGEINT,
    out_tokens HUGEINT,
    cache_read HUGEINT,
    cache_creation HUGEINT,
    est_cost_usd DOUBLE,
    pruned_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS prices (
    effective_from DATE NOT NULL,
    model TEXT NOT NULL,
    input DOUBLE,
    cache_read DOUBLE,
    cache_write_5m DOUBLE,
    cache_write_1h DOUBLE,
    output DOUBLE,
    PRIMARY KEY (effective_from, model)
);
"""


def connect() -> duckdb.DuckDBPyConnection:
    WAREHOUSE.mkdir(parents=True, exist_ok=True)
    con = duckdb.connect(str(STATE_DB))
    con.execute(DDL)
    return con


def sha256_first_4kb(path: Path) -> str:
    with open(path, "rb") as f:
        return hashlib.sha256(f.read(4096)).hexdigest()


@dataclass
class FileState:
    file_path: str
    inode: int
    size_bytes: int
    last_byte_offset: int
    sha256_first_4kb: str


def get_state(con: duckdb.DuckDBPyConnection, file_path: str) -> Optional[FileState]:
    row = con.execute(
        "SELECT file_path, inode, size_bytes, last_byte_offset, sha256_first_4kb "
        "FROM _ingest_state WHERE file_path = ?",
        [file_path],
    ).fetchone()
    return FileState(*row) if row else None


def parse_ts(value) -> Optional[datetime]:
    if not value or not isinstance(value, str):
        return None
    try:
        return datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None


def era_for(ts: Optional[datetime]) -> Optional[str]:
    if ts is None:
        return None
    return _era_for(ts)


def ingest_file(con: duckdb.DuckDBPyConnection, path: Path) -> tuple[int, int, int]:
    """Stream new JSONL lines into raw_records.
    Returns (scanned, inserted, skipped) — scanned is rows from JSONL, inserted is
    novel rows after uuid dedup (sessions resumed across files share uuids)."""
    file_path = str(path)
    stat = path.stat()
    sha = sha256_first_4kb(path)
    state = get_state(con, file_path)

    # Identity match → resume from last offset. Else full reingest.
    if state and state.sha256_first_4kb == sha and state.inode == stat.st_ino:
        if stat.st_size <= state.last_byte_offset:
            return (0, 0, 0)
        start_offset = state.last_byte_offset
    else:
        start_offset = 0

    project_dir = path.parent.name
    skipped = 0
    now = datetime.now(timezone.utc)

    rows = []
    with open(file_path, "rb") as f:
        f.seek(start_offset)
        offset = start_offset
        for raw_line in f:
            line_offset = offset
            offset += len(raw_line)
            try:
                rec = json.loads(raw_line)
            except json.JSONDecodeError:
                skipped += 1
                continue
            uuid = rec.get("uuid")
            pk = uuid or f"{file_path}:{line_offset}"
            ts = parse_ts(rec.get("timestamp"))
            rows.append((
                pk,
                uuid,
                rec.get("type"),
                rec.get("sessionId"),
                ts,
                project_dir,
                file_path,
                line_offset,
                json.dumps(rec),
                era_for(ts),
                now,
            ))

    scanned = len(rows)
    inserted = 0
    if rows:
        # Batched insert with uuid-stable dedup. Sessions resumed across files
        # share uuids, so scanned > inserted is expected and not a bug.
        before = con.execute("SELECT COUNT(*) FROM raw_records").fetchone()[0]
        con.executemany(
            "INSERT INTO raw_records "
            "(pk, uuid, record_type, session_id, ts, project_dir, file_path, "
            " line_offset, raw, era, ingested_at) "
            "VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) "
            "ON CONFLICT (pk) DO NOTHING",
            rows,
        )
        after = con.execute("SELECT COUNT(*) FROM raw_records").fetchone()[0]
        inserted = after - before

    con.execute(
        "INSERT INTO _ingest_state "
        "(file_path, inode, size_bytes, last_byte_offset, sha256_first_4kb, ingested_at) "
        "VALUES (?, ?, ?, ?, ?, ?) "
        "ON CONFLICT (file_path) DO UPDATE SET "
        "  inode = excluded.inode, "
        "  size_bytes = excluded.size_bytes, "
        "  last_byte_offset = excluded.last_byte_offset, "
        "  sha256_first_4kb = excluded.sha256_first_4kb, "
        "  ingested_at = excluded.ingested_at",
        [file_path, stat.st_ino, stat.st_size, offset, sha, now],
    )
    return (scanned, inserted, skipped)


def cmd_ingest(args) -> None:
    con = connect()
    if not TRANSCRIPTS.exists():
        sys.exit(f"transcripts dir not found: {TRANSCRIPTS}")

    cutoff = _retention_cutoff()
    targets = sorted(p for p in TRANSCRIPTS.glob("*/*.jsonl") if _in_window(p, cutoff))
    if args.project:
        targets = [p for p in targets if args.project in p.parent.name]

    total_scanned = 0
    total_inserted = 0
    total_skipped = 0
    files_touched = 0
    for path in targets:
        scanned, inserted, skipped = ingest_file(con, path)
        total_scanned += scanned
        total_inserted += inserted
        total_skipped += skipped
        if scanned > 0:
            files_touched += 1
            if args.verbose:
                print(
                    f"  + {path.parent.name[-50:]}/{path.name[:8]}…: "
                    f"{scanned:>5} scanned → {inserted:>5} new"
                )

    # Summary stats from the warehouse.
    total_rows = con.execute("SELECT COUNT(*) FROM raw_records").fetchone()[0]
    by_type = con.execute(
        "SELECT record_type, COUNT(*) FROM raw_records GROUP BY 1 ORDER BY 2 DESC"
    ).fetchall()
    by_era = con.execute(
        "SELECT era, COUNT(*) FROM raw_records GROUP BY 1 ORDER BY 1"
    ).fetchall()

    deduped = total_scanned - total_inserted
    print(f"\ningest: scanned {total_scanned:,} across {files_touched} files, "
          f"inserted {total_inserted:,} new "
          f"({deduped:,} dedup'd via uuid across resumed sessions, "
          f"{total_skipped} skipped)")
    print(f"warehouse total: {total_rows:,} records")
    print("by record_type:")
    for rt, n in by_type:
        print(f"  {rt or '<null>':<40} {n:>10,}")
    print("by era:")
    for era, n in by_era:
        print(f"  {era or '<null>':<40} {n:>10,}")


def _rates_tag(rates: dict[str, dict[str, float]]) -> str:
    """Stable content hash of a rate table — the price tag stamped on reports."""
    canonical = json.dumps(rates, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(canonical.encode()).hexdigest()[:12]


def _write_price_snapshot(rates: dict[str, dict[str, float]], tag: str) -> Path:
    """Persist the parsed table verbatim so any report can be reproduced."""
    PRICE_SNAPSHOTS.mkdir(parents=True, exist_ok=True)
    path = PRICE_SNAPSHOTS / f"{date.today().isoformat()}-{tag}.yaml"
    path.write_text(yaml.safe_dump({
        "tag": tag,
        "fetched_at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "source_url": PRICING_URL,
        "rates": dict(sorted(rates.items())),
    }, sort_keys=False, width=100))
    return path


def _latest_price_snapshot() -> Optional[dict]:
    """Most recent snapshot on disk, or None if the fetcher has never run."""
    if not PRICE_SNAPSHOTS.exists():
        return None
    files = sorted(PRICE_SNAPSHOTS.glob("*.yaml"))
    if not files:
        return None
    return yaml.safe_load(files[-1].read_text()) or None


def _model_key(display_name: str) -> str:
    """'Claude Opus 4.8' -> 'claude-opus-4-8'. Strips trailing doc links."""
    name = re.sub(r"\(\[.*?\]\(.*?\)\)", "", display_name)
    return re.sub(r"[ .]+", "-", name.strip().lower()).strip("-")


def _parse_pricing_markdown(text: str) -> dict[str, dict[str, float]]:
    """Extract model -> {input, cache_read, cache_write_5m, cache_write_1h, output}."""
    lines = text.splitlines()
    header_idx = next(
        (i for i, ln in enumerate(lines)
         if ln.lstrip().startswith("|") and "base input" in ln.lower()),
        None,
    )
    if header_idx is None:
        raise ValueError("no pricing table found (no header row matching 'Base input')")

    headers = [c.strip().lower() for c in lines[header_idx].strip().strip("|").split("|")]
    # Column index -> rate key, resolved from the header text.
    col_keys: dict[int, str] = {}
    for i, head in enumerate(headers):
        for needle, key in PRICING_COLUMNS.items():
            if needle in head:
                col_keys[i] = key
                break
    missing = set(PRICING_COLUMNS.values()) - set(col_keys.values())
    if missing:
        raise ValueError(f"pricing table missing columns: {sorted(missing)}")

    rates: dict[str, dict[str, float]] = {}
    for ln in lines[header_idx + 2:]:            # +2 skips the |---| separator
        if not ln.lstrip().startswith("|"):
            break
        cells = [c.strip() for c in ln.strip().strip("|").split("|")]
        if len(cells) < len(headers) or set(cells[0]) <= {"-", " "}:
            continue
        key = _model_key(cells[0])
        rate: dict[str, float] = {}
        for i, rate_key in col_keys.items():
            # Tolerates footnote markers, e.g. "$0.25 / MTok1".
            m = re.search(r"\$\s*([0-9]+(?:\.[0-9]+)?)", cells[i])
            if m:
                rate[rate_key] = float(m.group(1))
        if len(rate) == len(PRICING_COLUMNS):
            rates[key] = rate
    return rates


def _validate_rates(rates: dict[str, dict[str, float]]) -> None:
    """Refuse to write a parse that looks like the page shape changed."""
    if len(rates) < 8:
        raise ValueError(f"only {len(rates)} models parsed; expected the full table")
    for anchor in PRICING_ANCHORS:
        if anchor not in rates:
            raise ValueError(f"anchor model {anchor!r} missing from parsed table")
    for model, rate in rates.items():
        if any(v <= 0 for v in rate.values()):
            raise ValueError(f"{model}: non-positive rate in {rate}")
        if rate["output"] <= rate["input"]:
            raise ValueError(f"{model}: output {rate['output']} <= input {rate['input']}")
        if rate["cache_read"] >= rate["input"]:
            raise ValueError(f"{model}: cache_read {rate['cache_read']} >= input")


def cmd_prices(args: argparse.Namespace) -> None:
    """Refresh prices.yaml from the published pricing page."""
    print(f"fetching {PRICING_URL}")
    # The docs host 403s the default Python-urllib User-Agent.
    req = urllib.request.Request(PRICING_URL, headers={"User-Agent": "usage-bench"})
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            text = resp.read().decode("utf-8")
    except (urllib.error.URLError, TimeoutError, OSError) as e:
        print(f"error: fetch failed ({e}); leaving {PRICES_YAML.name} untouched",
              file=sys.stderr)
        sys.exit(1)

    try:
        fetched = _parse_pricing_markdown(text)
        _validate_rates(fetched)
    except ValueError as e:
        print(f"error: {e}\n"
              f"       the pricing page layout likely changed — "
              f"{PRICES_YAML.name} left untouched, fix the parser",
              file=sys.stderr)
        sys.exit(1)
    tag = _rates_tag(fetched)
    print(f"parsed {len(fetched)} models — price tag {tag}")

    cfg = yaml.safe_load(PRICES_YAML.read_text()) or {}
    windows = cfg.get("windows") or []
    # Effective rates = every window folded in order; later windows carry only
    # the models whose rate moved, so a single window is not the whole picture.
    current: dict[str, dict[str, float]] = {}
    for win in windows:
        current.update(win.get("rates") or {})

    added = {m: r for m, r in fetched.items() if m not in current}
    changed = {m: (current[m], r) for m, r in fetched.items()
               if m in current and current[m] != r}
    dropped = sorted(set(current) - set(fetched))

    for model, rate in sorted(added.items()):
        print(f"  + {model:<24} ${rate['input']}/${rate['output']} per MTok")
    for model, (was, now) in sorted(changed.items()):
        print(f"  ~ {model:<24} ${was['input']}/${was['output']} -> "
              f"${now['input']}/${now['output']} per MTok")
    for model in dropped:
        # Retired models stay: historical turns still need their rate.
        print(f"  = {model:<24} no longer listed upstream — retained for history")

    if args.check:
        print("check mode — not writing")
        sys.exit(1 if (added or changed) else 0)

    today = date.today().isoformat()
    windows[-1]["verified_on"] = today

    # A model we've never priced goes into the base window, not a new one: its
    # turns predate today, and the lookup takes the latest window with
    # effective_from <= turn.date. Dating it today would price nothing.
    if added:
        base = windows[0]
        base["rates"] = dict(sorted({**(base.get("rates") or {}), **added}.items()))
        print(f"backdated {len(added)} new model(s) into the "
              f"{base['effective_from']} window")

    # A rate that actually moved gets its own window from today. We can't date
    # it to when it really changed — the page publishes no effective dates — so
    # historical turns keep the old rate. Only the changed models go in the
    # window; everything else falls through to an earlier one per-model.
    if changed:
        windows.append({
            "effective_from": today,
            "verified_on": today,
            "source_url": PRICING_URL,
            "rates": {m: now for m, (_was, now) in sorted(changed.items())},
        })
        print(f"wrote new window effective_from {today} "
              f"for {len(changed)} changed rate(s)")

    if not (added or changed):
        print(f"no rate changes; bumped verified_on to {today}")

    snapshot_path = _write_price_snapshot(fetched, tag)
    print(f"snapshot {snapshot_path.relative_to(DATA)}")

    cfg["windows"] = windows
    cfg["latest_snapshot"] = {
        "tag": tag,
        "fetched_on": today,
        "path": str(snapshot_path.relative_to(DATA)),
    }
    # Preserve the hand-written header comment; regenerate the data below it.
    original = PRICES_YAML.read_text()
    header = original.split("\nwindows:", 1)[0].rstrip() + "\n\n"
    PRICES_YAML.write_text(header + yaml.safe_dump(cfg, sort_keys=False, width=100))
    print(f"updated {PRICES_YAML.name} — run `bench refresh` to re-cost turns")


def _install_prices(con: duckdb.DuckDBPyConnection) -> None:
    """Replace the prices table from prices.yaml and warn if data is stale."""
    if not PRICES_YAML.exists():
        print(f"warn: {PRICES_YAML} not found — est_cost_usd will be NULL", file=sys.stderr)
        return

    with open(PRICES_YAML) as f:
        cfg = yaml.safe_load(f) or {}

    windows = cfg.get("windows", [])
    aliases = cfg.get("aliases", {})

    rows = []
    # Freshness gate: prefer verified_on (when we re-checked the pricing page)
    # over effective_from (when rates went live). Rates can be old yet correct
    # if we've verified recently.
    latest_freshness: Optional[date] = None
    for win in windows:
        eff = win["effective_from"]
        if isinstance(eff, str):
            eff = date.fromisoformat(eff)
        verified = win.get("verified_on") or eff
        if isinstance(verified, str):
            verified = date.fromisoformat(verified)
        if latest_freshness is None or verified > latest_freshness:
            latest_freshness = verified
        for model, rate in (win.get("rates") or {}).items():
            rows.append((
                eff, model,
                rate.get("input"), rate.get("cache_read"),
                rate.get("cache_write_5m"), rate.get("cache_write_1h"),
                rate.get("output"),
            ))
            # Alias rows reuse the canonical model's rate.
            for alias_model, canonical in aliases.items():
                if canonical == model:
                    rows.append((
                        eff, alias_model,
                        rate.get("input"), rate.get("cache_read"),
                        rate.get("cache_write_5m"), rate.get("cache_write_1h"),
                        rate.get("output"),
                    ))

    con.execute("DELETE FROM prices")
    if rows:
        con.executemany(
            "INSERT INTO prices "
            "(effective_from, model, input, cache_read, cache_write_5m, cache_write_1h, output) "
            "VALUES (?, ?, ?, ?, ?, ?, ?)",
            rows,
        )

    # Freshness warning — pricing changes need a manual re-check.
    if latest_freshness is not None:
        age = (date.today() - latest_freshness).days
        if age > PRICES_FRESHNESS_DAYS:
            print(
                f"warn: prices.yaml last verified {age} days ago "
                f"({latest_freshness.isoformat()}); rates may be stale — "
                f"re-check {PRICES_YAML.name} and bump verified_on",
                file=sys.stderr,
            )


def _rewrite_table(con: duckdb.DuckDBPyConnection, table: str, select_sql: str) -> int:
    """Drop existing partitions, re-write from raw_records, return row count."""
    target = PARQUET / table
    if target.exists():
        shutil.rmtree(target)
    target.parent.mkdir(parents=True, exist_ok=True)
    con.execute(
        f"COPY ({select_sql}) TO '{target}' "
        f"(FORMAT PARQUET, PARTITION_BY (date), OVERWRITE_OR_IGNORE)"
    )
    glob = str(target / "**" / "*.parquet")
    return con.execute(f"SELECT COUNT(*) FROM read_parquet('{glob}')").fetchone()[0]


TURNS_SELECT = """
SELECT
    uuid,
    json_extract_string(raw, '$.parentUuid') AS parent_uuid,
    json_extract_string(raw, '$.requestId') AS request_id,
    session_id,
    project_dir,
    ts,
    json_extract_string(raw, '$.message.model') AS model,
    json_extract_string(raw, '$.message.stop_reason') AS stop_reason,
    CAST(json_extract(raw, '$.message.usage.input_tokens') AS BIGINT) AS input_tokens,
    CAST(json_extract(raw, '$.message.usage.output_tokens') AS BIGINT) AS output_tokens,
    CAST(json_extract(raw, '$.message.usage.cache_read_input_tokens') AS BIGINT) AS cache_read_tokens,
    CAST(json_extract(raw, '$.message.usage.cache_creation.ephemeral_5m_input_tokens') AS BIGINT) AS cache_creation_5m_tokens,
    CAST(json_extract(raw, '$.message.usage.cache_creation.ephemeral_1h_input_tokens') AS BIGINT) AS cache_creation_1h_tokens,
    length(list_filter(
        json_extract(raw, '$.message.content')::JSON[],
        lambda b: json_extract_string(b, '$.type') = 'tool_use'
    )) AS n_tool_uses,
    COALESCE(CAST(json_extract(raw, '$.isSidechain') AS BOOLEAN), false) AS is_sidechain,
    era,
    CAST(ts AS DATE) AS date
FROM raw_records
WHERE record_type = 'assistant' AND ts IS NOT NULL
"""

TOOL_CALLS_SELECT = """
WITH exploded AS (
    SELECT
        uuid AS turn_uuid,
        session_id,
        project_dir,
        ts,
        era,
        UNNEST(json_extract(raw, '$.message.content')::JSON[]) AS block
    FROM raw_records
    WHERE record_type = 'assistant' AND ts IS NOT NULL
)
SELECT
    json_extract_string(block, '$.id') AS tool_use_id,
    turn_uuid,
    session_id,
    project_dir,
    ts,
    json_extract_string(block, '$.name') AS tool_name,
    CASE WHEN json_extract_string(block, '$.name') = 'Skill'
         THEN json_extract_string(block, '$.input.skill')
    END AS skill_name,
    CASE WHEN json_extract_string(block, '$.name') LIKE 'mcp__%'
         THEN split_part(json_extract_string(block, '$.name'), '__', 2)
    END AS mcp_server,
    length(CAST(json_extract(block, '$.input') AS VARCHAR)) AS input_size_chars,
    era,
    CAST(ts AS DATE) AS date
FROM exploded
WHERE json_extract_string(block, '$.type') = 'tool_use'
"""

USER_PROMPTS_SELECT = """
SELECT
    uuid,
    json_extract_string(raw, '$.parentUuid') AS parent_uuid,
    session_id,
    project_dir,
    ts,
    CASE
        WHEN json_extract(raw, '$.message.content[0]') IS NULL THEN 'text'
        WHEN json_extract_string(raw, '$.message.content[0].type') = 'tool_result' THEN 'tool_result'
        ELSE 'other'
    END AS content_kind,
    length(CAST(json_extract(raw, '$.message.content') AS VARCHAR)) AS content_chars,
    era,
    CAST(ts AS DATE) AS date
FROM raw_records
WHERE record_type = 'user' AND ts IS NOT NULL
"""


def _install_views(con: duckdb.DuckDBPyConnection) -> None:
    """Views over the Parquet warehouse — sessions + daily_usage rollups."""
    con.execute(f"""
        CREATE OR REPLACE VIEW turns_v AS
        SELECT * FROM read_parquet('{TURNS_GLOB}', hive_partitioning = true);
    """)
    con.execute(f"""
        CREATE OR REPLACE VIEW tool_calls_v AS
        SELECT * FROM read_parquet('{TOOL_CALLS_GLOB}', hive_partitioning = true);
    """)
    con.execute(f"""
        CREATE OR REPLACE VIEW user_prompts_v AS
        SELECT * FROM read_parquet('{USER_PROMPTS_GLOB}', hive_partitioning = true);
    """)

    con.execute("""
        CREATE OR REPLACE VIEW sessions AS
        WITH all_events AS (
            SELECT session_id, project_dir, ts, era FROM turns_v
            UNION ALL
            SELECT session_id, project_dir, ts, era FROM user_prompts_v
        ),
        session_meta AS (
            SELECT
                session_id,
                MIN(ts) AS started_at,
                MAX(ts) AS ended_at,
                date_diff('second', MIN(ts), MAX(ts)) AS duration_s,
                MIN(project_dir) AS project_dir,
                COUNT(DISTINCT era) > 1 AS spans_cutoff
            FROM all_events
            GROUP BY session_id
        )
        SELECT
            m.session_id,
            m.project_dir,
            m.started_at,
            m.ended_at,
            m.duration_s,
            m.spans_cutoff,
            """ + _era_case_sql("m.started_at") + """ AS era,
            COALESCE(t.n_assistant_turns, 0) AS n_assistant_turns,
            COALESCE(u.n_user_turns, 0)      AS n_user_turns,
            COALESCE(tc.n_tool_calls, 0)     AS n_tool_calls,
            t.primary_model
        FROM session_meta m
        LEFT JOIN (
            SELECT session_id,
                   COUNT(*) AS n_assistant_turns,
                   mode() WITHIN GROUP (ORDER BY model) AS primary_model
            FROM turns_v GROUP BY session_id
        ) t USING (session_id)
        LEFT JOIN (
            SELECT session_id, COUNT(*) AS n_user_turns FROM user_prompts_v GROUP BY session_id
        ) u USING (session_id)
        LEFT JOIN (
            SELECT session_id, COUNT(*) AS n_tool_calls FROM tool_calls_v GROUP BY session_id
        ) tc USING (session_id);
    """)

    # Per-turn cost: pick the latest prices window whose effective_from is
    # on-or-before the turn's date, scoped to the turn's model.
    con.execute("""
        CREATE OR REPLACE VIEW turn_costs AS
        WITH priced AS (
            SELECT
                t.*,
                (SELECT p.input          FROM prices p
                  WHERE p.model = t.model AND p.effective_from <= t.date
                  ORDER BY p.effective_from DESC LIMIT 1) AS price_input,
                (SELECT p.cache_read     FROM prices p
                  WHERE p.model = t.model AND p.effective_from <= t.date
                  ORDER BY p.effective_from DESC LIMIT 1) AS price_cache_read,
                (SELECT p.cache_write_5m FROM prices p
                  WHERE p.model = t.model AND p.effective_from <= t.date
                  ORDER BY p.effective_from DESC LIMIT 1) AS price_cache_write_5m,
                (SELECT p.cache_write_1h FROM prices p
                  WHERE p.model = t.model AND p.effective_from <= t.date
                  ORDER BY p.effective_from DESC LIMIT 1) AS price_cache_write_1h,
                (SELECT p.output         FROM prices p
                  WHERE p.model = t.model AND p.effective_from <= t.date
                  ORDER BY p.effective_from DESC LIMIT 1) AS price_output
            FROM turns_v t
        )
        SELECT
            *,
            (COALESCE(input_tokens, 0)             * price_input          / 1e6
           + COALESCE(cache_read_tokens, 0)        * price_cache_read     / 1e6
           + COALESCE(cache_creation_5m_tokens, 0) * price_cache_write_5m / 1e6
           + COALESCE(cache_creation_1h_tokens, 0) * price_cache_write_1h / 1e6
           + COALESCE(output_tokens, 0)            * price_output         / 1e6
            ) AS est_cost_usd
        FROM priced;
    """)

    con.execute("""
        CREATE OR REPLACE VIEW daily_usage_live AS
        SELECT
            CAST(date AS DATE) AS date,
            model,
            era,
            COUNT(*) AS n_turns,
            COUNT(DISTINCT session_id) AS n_sessions,
            SUM(input_tokens) AS in_tokens,
            SUM(output_tokens) AS out_tokens,
            SUM(cache_read_tokens) AS cache_read,
            SUM(COALESCE(cache_creation_5m_tokens, 0) + COALESCE(cache_creation_1h_tokens, 0)) AS cache_creation,
            SUM(est_cost_usd) AS est_cost_usd
        FROM turn_costs
        GROUP BY ALL;
    """)
    con.execute("""
        CREATE OR REPLACE VIEW daily_usage AS
        SELECT date, model, era,
               SUM(n_turns) AS n_turns,
               SUM(n_sessions) AS n_sessions,
               SUM(in_tokens) AS in_tokens,
               SUM(out_tokens) AS out_tokens,
               SUM(cache_read) AS cache_read,
               SUM(cache_creation) AS cache_creation,
               SUM(est_cost_usd) AS est_cost_usd
        FROM (
            SELECT * FROM daily_usage_live
            UNION ALL
            SELECT * EXCLUDE (pruned_at) FROM pruned_daily
        )
        GROUP BY ALL;
    """)

    # First (main-thread) assistant turn per session. On a fresh session that
    # turn writes the whole fixed prefix to cache, so input + cache_creation ≈
    # the always-on context (system prompt + tool defs + MCP catalog + skills).
    # Trended daily, a connector prune shows up as a step-down. Sidechain
    # (subagent) turns are excluded so this reflects the main session prefix.
    con.execute("""
        CREATE OR REPLACE VIEW session_first_turn AS
        WITH ranked AS (
            SELECT
                session_id, project_dir, ts, era, date, model,
                COALESCE(input_tokens, 0)
                    + COALESCE(cache_creation_5m_tokens, 0)
                    + COALESCE(cache_creation_1h_tokens, 0) AS cold_prefix_tokens,
                row_number() OVER (PARTITION BY session_id ORDER BY ts) AS rn
            FROM turns_v
            WHERE COALESCE(is_sidechain, false) = false
        )
        SELECT session_id, project_dir, ts, era, date, model, cold_prefix_tokens
        FROM ranked WHERE rn = 1;
    """)


def _restamp_eras(con: duckdb.DuckDBPyConnection) -> int:
    """Re-derive raw_records.era from changes.yaml. Returns rows changed.

    Eras are stamped at ingest, so editing changes.yaml would otherwise leave
    historical rows on their old era. Re-stamping here means adding a setup
    change is a one-line edit plus `refresh` — never a re-ingest.
    """
    case = _era_case_sql("ts")
    n = con.execute(
        f"SELECT COUNT(*) FROM raw_records WHERE era IS DISTINCT FROM ({case})"
    ).fetchone()[0]
    if n:
        con.execute(f"UPDATE raw_records SET era = ({case}) "
                    f"WHERE era IS DISTINCT FROM ({case})")
    return n


def cmd_refresh(args) -> None:
    """Materialise turns/tool_calls/user_prompts Parquet partitions and rebuild views."""
    con = connect()

    print(f"eras: {' → '.join(era_names())}  (reporting on {', '.join(report_eras())})")
    changed = _restamp_eras(con)
    print(f"  re-stamped {changed:,} record(s)" if changed else "  eras unchanged")

    print("\nmaterialising Parquet partitions…")
    n_turns = _rewrite_table(con, "turns", TURNS_SELECT)
    print(f"  turns:        {n_turns:>10,}")
    n_tc = _rewrite_table(con, "tool_calls", TOOL_CALLS_SELECT)
    print(f"  tool_calls:   {n_tc:>10,}")
    n_up = _rewrite_table(con, "user_prompts", USER_PROMPTS_SELECT)
    print(f"  user_prompts: {n_up:>10,}")

    print("\ninstalling prices + views…")
    _install_prices(con)
    _install_views(con)

    n_sessions = con.execute("SELECT COUNT(*) FROM sessions").fetchone()[0]
    n_days = con.execute(
        "SELECT COUNT(*) FROM daily_usage WHERE model IS NOT NULL"
    ).fetchone()[0]
    print(f"  sessions:     {n_sessions:>10,}")
    print(f"  daily_usage:  {n_days:>10,} (date×model×era rows)")


class VerifyError(Exception):
    pass


def _scan_source_uuids() -> tuple[int, int, int]:
    """Walk all JSONL files; return (uuid_distinct, uuid_total, null_uuid).
    Used by the line-count round-trip invariant."""
    distinct: set[str] = set()
    uuid_total = 0
    null_uuid = 0
    cutoff = _retention_cutoff()
    for path in TRANSCRIPTS.glob("*/*.jsonl"):
        if not _in_window(path, cutoff):
            continue
        with open(path, "rb") as f:
            for line in f:
                try:
                    rec = json.loads(line)
                except json.JSONDecodeError:
                    continue
                u = rec.get("uuid")
                if u:
                    uuid_total += 1
                    distinct.add(u)
                else:
                    null_uuid += 1
    return (len(distinct), uuid_total, null_uuid)


def _check_record_count_roundtrip(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """Warehouse rows must equal (distinct source uuids) + (null-uuid source rows).
    Live sessions append between ingest and verify, so source > warehouse is a
    re-ingest hint (warn), not corruption. Only warehouse > source is a hard fail."""
    source_distinct, _, source_null = _scan_source_uuids()
    expected = source_distinct + source_null
    actual = con.execute("SELECT COUNT(*) FROM raw_records").fetchone()[0]
    delta = expected - actual
    base = (f"warehouse={actual:,} source={expected:,} "
            f"({source_distinct:,} distinct uuids + {source_null:,} null-uuid rows)")
    if actual > expected:
        return (False, f"{base} — warehouse OVER source by {-delta:,} (corruption?)")
    if actual < expected:
        return (True, f"{base} — source ahead by {delta:,} (run `bench ingest`)")
    return (True, base)


def _check_token_reconciliation(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """Pick 5 deterministic sessions; sum output tokens from raw vs turns_v."""
    sessions = con.execute("""
        SELECT DISTINCT session_id FROM raw_records
        WHERE record_type = 'assistant' AND ts IS NOT NULL
        ORDER BY session_id LIMIT 5
    """).fetchall()
    failures = []
    for (sid,) in sessions:
        raw_sum = con.execute("""
            SELECT COALESCE(SUM(CAST(json_extract(raw, '$.message.usage.output_tokens') AS BIGINT)), 0)
            FROM raw_records
            WHERE session_id = ? AND record_type = 'assistant'
        """, [sid]).fetchone()[0]
        warehouse_sum = con.execute(
            "SELECT COALESCE(SUM(output_tokens), 0) FROM turns_v WHERE session_id = ?",
            [sid],
        ).fetchone()[0]
        if raw_sum != warehouse_sum:
            failures.append(f"session {sid[:8]}…: raw={raw_sum} warehouse={warehouse_sum}")
    ok = not failures
    msg = f"checked {len(sessions)} sessions" + ("" if ok else f"; mismatches: {failures}")
    return (ok, msg)


def _check_era_sanity(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """Every row's stamped era must match what its timestamp implies.

    Catches a changes.yaml edit that never got a `refresh`, and any era name in
    the warehouse that no longer exists in the timeline.
    """
    mismatched = con.execute(
        f"SELECT COUNT(*) FROM turns_v WHERE era IS DISTINCT FROM ({_era_case_sql('ts')})"
    ).fetchone()[0]
    known = set(era_names())
    seen = {r[0] for r in con.execute("SELECT DISTINCT era FROM turns_v").fetchall()}
    orphaned = sorted(seen - known)
    ok = (mismatched == 0 and not orphaned)
    msg = (f"eras={' → '.join(era_names())}; mismatched={mismatched:,}"
           + (f"; orphaned={orphaned} — run `bench refresh`" if orphaned else ""))
    return (ok, msg)


def _check_fixture(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """Pinned-fixture invariants. If verify_fixtures.yaml is missing, hint to bootstrap."""
    if not FIXTURES_YAML.exists():
        return (True, f"no fixture file ({FIXTURES_YAML.name}); skip — bootstrap with `bench verify --bootstrap`")

    with open(FIXTURES_YAML) as f:
        cfg = yaml.safe_load(f) or {}

    sessions = cfg.get("sessions") or []
    if not sessions:
        return (True, "no sessions in fixture file; skip")

    failures = []
    aged_out = 0
    for fx in sessions:
        sid = fx["session_id"]
        actual = con.execute(
            "SELECT n_assistant_turns, n_user_turns, n_tool_calls, primary_model "
            "FROM sessions WHERE session_id = ?",
            [sid],
        ).fetchone()
        if actual is None:
            aged_out += 1
            continue
        n_turns, n_user, n_tools, model = actual
        out_tok = con.execute(
            "SELECT COALESCE(SUM(output_tokens), 0) FROM turns_v WHERE session_id = ?",
            [sid],
        ).fetchone()[0]
        distinct_tools = con.execute(
            "SELECT COUNT(DISTINCT tool_name) FROM tool_calls_v WHERE session_id = ?",
            [sid],
        ).fetchone()[0]

        expected = {
            "n_assistant_turns": fx.get("n_assistant_turns"),
            "n_user_turns": fx.get("n_user_turns"),
            "n_tool_calls": fx.get("n_tool_calls"),
            "primary_model": fx.get("primary_model"),
            "total_output_tokens": fx.get("total_output_tokens"),
            "distinct_tools": fx.get("distinct_tools"),
        }
        got = {
            "n_assistant_turns": n_turns,
            "n_user_turns": n_user,
            "n_tool_calls": n_tools,
            "primary_model": model,
            "total_output_tokens": out_tok,
            "distinct_tools": distinct_tools,
        }
        diffs = [f"{k}: expected={expected[k]} got={got[k]}"
                 for k in expected if expected[k] is not None and expected[k] != got[k]]
        if diffs:
            failures.append(f"{sid[:8]}… {fx.get('note', '')}: " + "; ".join(diffs))

    ok = not failures
    msg = f"checked {len(sessions) - aged_out} pinned sessions" + (
        f" ({aged_out} aged out)" if aged_out else "") + (
        "" if ok else f"; mismatches: {failures}"
    )
    return (ok, msg)


def _discover_skills_on_disk() -> set[str]:
    """Skills resolve from ~/.claude/skills, plugin marketplaces, and repo-scoped
    .claude/skills dirs. Union all of them."""
    found: set[str] = set()
    candidates = [
        SKILLS_DIR,
        HOME / ".claude" / "plugins" / "marketplaces",
    ]
    if PROJECT_DIR:
        candidates.append(PROJECT_DIR / ".claude" / "skills")
    for root in candidates:
        if not root.exists():
            continue
        # SKILL.md is the canonical marker for a skill.
        for skill_md in root.rglob("SKILL.md"):
            found.add(skill_md.parent.name)
    # Plus any direct subdirs under SKILLS_DIR (some skills lack SKILL.md).
    if SKILLS_DIR.exists():
        for p in SKILLS_DIR.iterdir():
            if p.is_dir():
                found.add(p.name)
    return found


def _check_skill_canonicalisation(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """Cross-check skill_name values against on-disk skill installations.
    Soft check: unknown skills warn but don't fail — they may be dynamically
    distributed (marketplace / org-level) and not resolve to a directory."""
    on_disk = _discover_skills_on_disk()
    invoked = {
        r[0] for r in
        con.execute("SELECT DISTINCT skill_name FROM tool_calls_v WHERE skill_name IS NOT NULL").fetchall()
    }
    unknown = invoked - on_disk
    msg = f"on_disk={len(on_disk)} invoked={len(invoked)}"
    if unknown:
        msg += f"; not resolved on disk: {sorted(unknown)} (likely marketplace/org)"
    # Always pass; this is informational.
    return (True, msg)


def _check_token_lanes(con: duckdb.DuckDBPyConnection) -> tuple[bool, str]:
    """The four per-lane costs must sum to SUM(est_cost_usd) — guards the
    Token-lanes section against drift from turn_costs."""
    row = con.execute("""
        SELECT
            SUM(COALESCE(input_tokens,0)             * price_input        / 1e6
              + COALESCE(cache_read_tokens,0)        * price_cache_read   / 1e6
              + COALESCE(cache_creation_5m_tokens,0) * price_cache_write_5m / 1e6
              + COALESCE(cache_creation_1h_tokens,0) * price_cache_write_1h / 1e6
              + COALESCE(output_tokens,0)            * price_output       / 1e6) AS lane_sum,
            SUM(est_cost_usd) AS total
        FROM turn_costs
    """).fetchone()
    lane_sum = row[0] or 0.0
    total = row[1] or 0.0
    diff = abs(lane_sum - total)
    ok = diff < 0.01
    return ok, f"lane_sum=${lane_sum:,.4f} est_cost=${total:,.4f} diff=${diff:.6f}"


def _compact(con: duckdb.DuckDBPyConnection) -> duckdb.DuckDBPyConnection:
    """DuckDB never returns freed blocks to the OS; copying into a fresh file does."""
    con.close()
    tmp = STATE_DB.with_suffix(".compact.duckdb")
    tmp.unlink(missing_ok=True)
    c = duckdb.connect()
    c.execute(f"ATTACH '{STATE_DB}' AS old (READ_ONLY)")
    c.execute(f"ATTACH '{tmp}' AS new")
    c.execute("COPY FROM DATABASE old TO new")
    c.close()
    tmp.replace(STATE_DB)
    return connect()


def cmd_prune(args) -> None:
    """Roll up, then drop, transcripts older than the retention window.

    Reports, context snapshots and the daily rollups are bench results and stay.
    """
    cutoff = _retention_cutoff()
    if cutoff is None:
        print("retention disabled (USAGE_BENCH_RETENTION_DAYS=0)")
        return
    con = connect()
    paths = {r[0] for r in con.execute(
        "SELECT DISTINCT file_path FROM raw_records UNION SELECT file_path FROM _ingest_state"
    ).fetchall() if r[0]}
    stale = [p for p in paths if not Path(p).exists() or not _in_window(Path(p), cutoff)]
    if stale:
        _install_prices(con)
        _install_views(con)
        n = con.execute("SELECT COUNT(*) FROM raw_records WHERE list_contains(?, file_path)",
                        [stale]).fetchone()[0]
        con.execute("BEGIN")
        con.execute("""
            INSERT INTO pruned_daily
            SELECT CAST(date AS DATE), model, era,
                   COUNT(*), COUNT(DISTINCT session_id),
                   SUM(input_tokens), SUM(output_tokens), SUM(cache_read_tokens),
                   SUM(COALESCE(cache_creation_5m_tokens, 0) + COALESCE(cache_creation_1h_tokens, 0)),
                   SUM(est_cost_usd), now()
            FROM turn_costs
            WHERE uuid IN (SELECT uuid FROM raw_records WHERE list_contains(?, file_path))
            GROUP BY ALL
        """, [stale])
        rolled = con.execute(
            "SELECT COUNT(*), COALESCE(SUM(est_cost_usd), 0) FROM pruned_daily "
            "WHERE pruned_at = (SELECT MAX(pruned_at) FROM pruned_daily)"
        ).fetchone()
        con.execute("DELETE FROM raw_records WHERE list_contains(?, file_path)", [stale])
        con.execute("DELETE FROM _ingest_state WHERE list_contains(?, file_path)", [stale])
        con.execute("COMMIT")
        print(f"pruned {n:,} record(s) from {len(stale)} transcript(s) older than {RETENTION_DAYS}d; "
              f"kept {rolled[0]:,} daily rollup row(s) worth ${rolled[1]:,.2f}")
        before = STATE_DB.stat().st_size
        con = _compact(con)
        print(f"compacted {before / 1e9:.2f} GB -> {STATE_DB.stat().st_size / 1e9:.2f} GB")
        con.close()
        cmd_refresh(args)
        con = connect()
    else:
        print(f"nothing older than {RETENTION_DAYS}d in the warehouse")
    con.close()

    removed = 0
    for f in PRICE_SNAPSHOTS.glob("*"):
        if f.is_file() and f.stat().st_mtime < cutoff:
            f.unlink()
            removed += 1
    if removed:
        print(f"removed {removed} price page snapshot(s) older than {RETENTION_DAYS}d")


def cmd_verify(args) -> None:
    con = connect()

    if args.bootstrap:
        # Per-session aggregates computed separately to avoid LEFT-JOIN
        # multiplicity inflating sums.
        rows = con.execute("""
            WITH t_agg AS (
                SELECT session_id, SUM(output_tokens) AS total_output_tokens
                FROM turns_v GROUP BY session_id
            ),
            tc_agg AS (
                SELECT session_id, COUNT(DISTINCT tool_name) AS distinct_tools
                FROM tool_calls_v GROUP BY session_id
            )
            SELECT s.session_id, s.project_dir, s.n_assistant_turns, s.n_user_turns,
                   s.n_tool_calls, s.primary_model, s.started_at,
                   COALESCE(t.total_output_tokens, 0) AS total_output_tokens,
                   COALESCE(tc.distinct_tools, 0) AS distinct_tools
            FROM sessions s
            LEFT JOIN t_agg t USING (session_id)
            LEFT JOIN tc_agg tc USING (session_id)
            WHERE NOT s.spans_cutoff
            ORDER BY s.n_assistant_turns DESC, s.session_id
            LIMIT 3
        """).fetchall()
        fixture = {
            "sessions": [
                {
                    "session_id": r[0],
                    "note": f"{Path(r[1]).name[-40:]} @ {r[6].date().isoformat() if r[6] else 'n/a'}",
                    "n_assistant_turns": r[2],
                    "n_user_turns": r[3],
                    "n_tool_calls": r[4],
                    "primary_model": r[5],
                    "total_output_tokens": r[7],
                    "distinct_tools": r[8],
                }
                for r in rows
            ]
        }
        with open(FIXTURES_YAML, "w") as f:
            yaml.safe_dump(fixture, f, sort_keys=False)
        print(f"wrote {FIXTURES_YAML} with {len(rows)} pinned sessions")
        return

    if FIXTURES_YAML.exists():
        with open(FIXTURES_YAML) as f:
            pinned = [fx["session_id"] for fx in ((yaml.safe_load(f) or {}).get("sessions") or [])]
        present = con.execute(
            "SELECT COUNT(*) FROM sessions WHERE list_contains(?, session_id)", [pinned]
        ).fetchone()[0] if pinned else 0
        if pinned and not present:
            print("every pinned session aged out of the retention window; re-pinning")
            cmd_verify(argparse.Namespace(bootstrap=True))

    checks = [
        ("record_count_roundtrip", _check_record_count_roundtrip),
        ("token_reconciliation",    _check_token_reconciliation),
        ("era_sanity",              _check_era_sanity),
        ("pinned_fixture",          _check_fixture),
        ("skill_canonicalisation",  _check_skill_canonicalisation),
        ("token_lanes",             _check_token_lanes),
    ]
    failed = 0
    for name, fn in checks:
        ok, msg = fn(con)
        marker = "OK  " if ok else "FAIL"
        print(f"  [{marker}] {name:<28} {msg}")
        if not ok:
            failed += 1
    if failed:
        print(f"\n{failed} of {len(checks)} checks failed")
        sys.exit(1)
    print(f"\nall {len(checks)} checks passed")


REPORTS_DIR = DATA / "reports"
PRELIMINARY_DAYS_THRESHOLD = 14


def _era_window(con: duckdb.DuckDBPyConnection) -> tuple[Optional[datetime], Optional[datetime], int, int]:
    """Return (min_ts, max_ts, {era: n_active_days}) over the warehouse."""
    min_ts, max_ts = con.execute("SELECT MIN(ts), MAX(ts) FROM turns_v").fetchone()
    days = _era_map(con, "SELECT era, COUNT(DISTINCT date) FROM turns_v GROUP BY era")
    return min_ts, max_ts, days


def _fmt_pct(num: Optional[float], den: Optional[float]) -> str:
    if not num or not den:
        return "n/a"
    return f"{100 * num / den:.1f}%"


def _era_map(con: duckdb.DuckDBPyConnection, sql: str, params: list = None) -> dict:
    """Run a query returning (era, value) rows into an {era: value} dict."""
    return {r[0]: r[1] for r in con.execute(sql, params or []).fetchall()}


def _fmt_val(v, pct_format: bool = False) -> str:
    if v is None:
        return "n/a"
    if pct_format:
        return f"{100 * v:.1f}%"
    if isinstance(v, float):
        if abs(v) >= 1000:
            return f"{v:,.0f}"
        if abs(v) >= 10:
            return f"{v:,.1f}"
        return f"{v:.3f}"
    return f"{v:,}"


def _fmt_eras(values: dict[str, Optional[float]], pct_format: bool = False) -> list[str]:
    """Format one metric row across the reported eras, plus Δ and % .

    Δ compares the newest era against the one immediately before it — that is
    the question a setup change actually raises ("what did the last change
    do?"), not how today compares to the oldest era still on screen.
    """
    eras = report_eras()
    cells = [_fmt_val(values.get(e), pct_format) for e in eras]
    if len(eras) < 2:
        return cells + ["n/a", "n/a"]
    prev, latest = values.get(eras[-2]), values.get(eras[-1])
    if prev is None or latest is None:
        return cells + ["n/a", "n/a"]
    delta = latest - prev
    delta_str = _fmt_val(delta, pct_format) if delta else "0"
    if not prev:
        return cells + [delta_str, "n/a"]
    pct = delta / prev * 100
    arrow = "↓" if pct < 0 else "↑" if pct > 0 else ""
    return cells + [delta_str, f"{arrow}{abs(pct):.1f}%"]


def _fmt_delta(before: Optional[float], after: Optional[float], pct_format: bool = False) -> tuple[str, str, str, str]:
    """Format a metric row: before, after, Δ, %."""
    def fmt(v):
        return _fmt_val(v, pct_format)
    if before is None or after is None:
        return (fmt(before), fmt(after), "n/a", "n/a")
    delta = after - before
    pct = (delta / before * 100) if before else None
    delta_str = fmt(delta) if delta else "0"
    if pct is None:
        return (fmt(before), fmt(after), delta_str, "n/a")
    arrow = "↓" if pct < 0 else "↑" if pct > 0 else ""
    return (fmt(before), fmt(after), delta_str, f"{arrow}{abs(pct):.1f}%")


def _headline_metrics(con: duckdb.DuckDBPyConnection) -> list[tuple[str, str, str, str, str]]:
    """Return one row per metric: a cell per reported era, then Δ and %."""
    # Burn-in: drop the settling window after every era boundary.
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())

    # Tokens per user turn = (input + cache_creation_5m + cache_creation_1h) per user_prompts.
    tpt = _era_map(con, f"""
        WITH t AS (
            SELECT era,
                   SUM(COALESCE(input_tokens,0)
                       + COALESCE(cache_creation_5m_tokens,0)
                       + COALESCE(cache_creation_1h_tokens,0)) AS tokens_in
            FROM turns_v
            WHERE {burnin_sql} AND {eras_sql}
            GROUP BY era
        ),
        u AS (
            SELECT era, COUNT(*) AS n_user FROM user_prompts_v
            WHERE {burnin_sql} AND {eras_sql}
            GROUP BY era
        )
        SELECT t.era, t.tokens_in * 1.0 / NULLIF(u.n_user, 0)
        FROM t JOIN u USING (era)
    """)

    # Cache hit ratio = cache_read / (cache_read + cache_creation + input).
    chr = _era_map(con, f"""
        SELECT era,
               SUM(COALESCE(cache_read_tokens,0)) * 1.0
                 / NULLIF(SUM(COALESCE(cache_read_tokens,0) + COALESCE(input_tokens,0)
                             + COALESCE(cache_creation_5m_tokens,0)
                             + COALESCE(cache_creation_1h_tokens,0)), 0)
        FROM turns_v
        WHERE {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)

    # USD per active day.
    usd_per_day = _era_map(con, f"""
        SELECT era, SUM(est_cost_usd) * 1.0 / NULLIF(COUNT(DISTINCT date), 0)
        FROM daily_usage WHERE {eras_sql} GROUP BY era
    """)

    # Skill invocations per active day.
    skills_per_day = _era_map(con, f"""
        WITH t AS (
            SELECT era, date, COUNT(*) AS n FROM tool_calls_v
            WHERE skill_name IS NOT NULL AND {burnin_sql} AND {eras_sql}
            GROUP BY era, date
        )
        SELECT era, AVG(n) FROM t GROUP BY era
    """)

    return [
        ("Tokens per user turn",    *_fmt_eras(tpt)),
        ("Cache hit ratio",         *_fmt_eras(chr, pct_format=True)),
        ("Est USD per active day",  *_fmt_eras(usd_per_day)),
        ("Skill invocations/day",   *_fmt_eras(skills_per_day)),
    ]


def _throughput_table(con: duckdb.DuckDBPyConnection) -> list[tuple[str, str, str, str, str]]:
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())
    # Session-level metrics derive era from the session start, not the turn.
    sess_era = _era_case_sql("started_at")
    sess_burnin = _burnin_exclusion_sql("started_at")
    sess_where = (f"NOT spans_cutoff AND {sess_burnin} "
                  f"AND ({sess_era}) IN ({', '.join(repr(e) for e in report_eras())})")

    sess = _era_map(con, f"""
        WITH s AS (
            SELECT ({sess_era}) AS era, CAST(started_at AS DATE) AS d
            FROM sessions WHERE {sess_where}
        )
        SELECT era, COUNT(*) * 1.0 / COUNT(DISTINCT d) FROM s GROUP BY era
    """)

    mts = _era_map(con, f"""
        SELECT ({sess_era}) AS era, AVG(n_assistant_turns)
        FROM sessions WHERE {sess_where}
        GROUP BY 1
    """)

    # Tool-use rate = n_tool_uses / n_turns.
    tur = _era_map(con, f"""
        SELECT era, SUM(n_tool_uses) * 1.0 / NULLIF(COUNT(*), 0)
        FROM turns_v
        WHERE {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)

    # Median secs between user prompts in a session (workload pace).
    pace = _era_map(con, f"""
        WITH gaps AS (
            SELECT era,
                   EXTRACT(EPOCH FROM (ts - LAG(ts) OVER (PARTITION BY session_id ORDER BY ts))) AS gap_s
            FROM user_prompts_v
            WHERE {burnin_sql} AND {eras_sql}
        )
        SELECT era, median(gap_s) FROM gaps WHERE gap_s IS NOT NULL AND gap_s < 3600
        GROUP BY era
    """)

    return [
        ("Sessions per active day",      *_fmt_eras(sess)),
        ("Mean assistant turns/session", *_fmt_eras(mts)),
        ("Tool-use rate (tools/turn)",   *_fmt_eras(tur)),
        ("Median user-prompt gap (s)",   *_fmt_eras(pace)),
    ]


def _model_mix(con: duckdb.DuckDBPyConnection) -> list[tuple]:
    """Share of turns by model, per era.

    The era columns are meant to isolate a configuration change, but the model
    in use drifted across the same boundaries — e1 was ~93% opus-4-8, e2 ~66%
    opus-5. Without this table that confounder is invisible and every era delta
    reads as if the harness caused it.
    """
    eras = report_eras()
    rows = con.execute(f"""
        SELECT model, era, SUM(n_turns) AS n
        FROM daily_usage
        WHERE {_era_in_sql(eras)} AND model <> '<synthetic>'
        GROUP BY 1, 2
    """).fetchall()
    if not rows:
        return []
    totals = {e: 0 for e in eras}
    by_model: dict[str, dict[str, int]] = {}
    for model, era, n in rows:
        by_model.setdefault(model, {})[era] = int(n or 0)
        totals[era] = totals.get(era, 0) + int(n or 0)
    out = []
    for model in sorted(by_model, key=lambda m: -sum(by_model[m].values())):
        cells = []
        for e in eras:
            n = by_model[model].get(e, 0)
            cells.append(f"{100.0 * n / totals[e]:.0f}% ({n:,})" if totals.get(e) else "—")
        out.append((model, *cells))
    return out


def _control_model(con: duckdb.DuckDBPyConnection) -> Optional[str]:
    """The model with the most turns that is present in EVERY reported era.

    Comparing a metric across eras only isolates the config change if the model
    is held fixed; this picks the one model that can do that.
    """
    eras = report_eras()
    rows = con.execute(f"""
        SELECT model, COUNT(DISTINCT era) AS n_eras, SUM(n_turns) AS n
        FROM daily_usage
        WHERE {_era_in_sql(eras)} AND model <> '<synthetic>'
        GROUP BY 1 ORDER BY n DESC
    """).fetchall()
    for model, n_eras, _ in rows:
        if n_eras == len(eras):
            return model
    return None


def _controlled_metrics(con: duckdb.DuckDBPyConnection, model: str) -> list[tuple]:
    """Headline metrics recomputed for a single model, so an era delta reflects
    the configuration change rather than a change of model.

    Per-turn only: a user goal is not attributable to a model (one prompt can be
    answered across several), so tokens-per-goal has no single-model form.
    """
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())
    where = f"{burnin_sql} AND {eras_sql} AND model = ?"

    tin_per_turn = _era_map(con, f"""
        SELECT era,
               SUM(COALESCE(input_tokens,0) + COALESCE(cache_creation_5m_tokens,0)
                   + COALESCE(cache_creation_1h_tokens,0)) * 1.0 / NULLIF(COUNT(*), 0)
        FROM turns_v WHERE {where} GROUP BY era
    """, [model])
    out_per_turn = _era_map(con, f"""
        SELECT era, SUM(COALESCE(output_tokens,0)) * 1.0 / NULLIF(COUNT(*), 0)
        FROM turns_v WHERE {where} GROUP BY era
    """, [model])
    chr_ = _era_map(con, f"""
        SELECT era,
               SUM(COALESCE(cache_read_tokens,0)) * 1.0
                 / NULLIF(SUM(COALESCE(cache_read_tokens,0) + COALESCE(input_tokens,0)
                             + COALESCE(cache_creation_5m_tokens,0)
                             + COALESCE(cache_creation_1h_tokens,0)), 0)
        FROM turns_v WHERE {where} GROUP BY era
    """, [model])
    turns = _era_map(con, f"SELECT era, COUNT(*) FROM turns_v WHERE {where} GROUP BY era", [model])

    return [
        ("Turns (sample size)",       *_fmt_eras(turns)),
        ("Input tokens per turn",     *_fmt_eras(tin_per_turn)),
        ("Output tokens per turn",    *_fmt_eras(out_per_turn)),
        ("Cache hit ratio",           *_fmt_eras(chr_, pct_format=True)),
    ]


def _cost_table(con: duckdb.DuckDBPyConnection) -> list[tuple[str, str, str, str]]:
    """Per-model totals: turns, output tokens, est USD, by era."""
    return con.execute(f"""
        SELECT model, era,
               SUM(n_turns) AS n_turns,
               SUM(out_tokens) AS out_tok,
               SUM(est_cost_usd) AS usd
        FROM daily_usage
        WHERE {_era_in_sql(report_eras())}
        GROUP BY 1, 2 ORDER BY 1, 2
    """).fetchall()


def _quality_table(con: duckdb.DuckDBPyConnection) -> list[tuple[str, str, str, str, str]]:
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())

    # Stop-reason mix.
    sr = con.execute(f"""
        SELECT era,
               SUM(CASE WHEN stop_reason = 'end_turn' THEN 1 ELSE 0 END) * 1.0 / COUNT(*) AS p_end,
               SUM(CASE WHEN stop_reason = 'max_tokens' THEN 1 ELSE 0 END) * 1.0 / COUNT(*) AS p_max
        FROM turns_v
        WHERE {burnin_sql} AND {eras_sql}
        GROUP BY era
    """).fetchall()
    sr_end = {r[0]: r[1] for r in sr}
    sr_max = {r[0]: r[2] for r in sr}

    # Tool retry: same tool, same session, ≤60s apart.
    # Compute per era: (retry_pairs / total_calls).
    rr = _era_map(con, f"""
        WITH pairs AS (
            SELECT era, tool_name, session_id,
                   EXTRACT(EPOCH FROM (ts - LAG(ts) OVER (PARTITION BY session_id, tool_name ORDER BY ts))) AS gap
            FROM tool_calls_v
            WHERE {burnin_sql} AND {eras_sql}
        )
        SELECT era,
               COUNT(*) FILTER (WHERE gap IS NOT NULL AND gap <= 60) * 1.0
               / NULLIF(COUNT(*), 0)
        FROM pairs GROUP BY era
    """)

    # Edit churn: avg(Edit/Write tool calls on same session) / distinct files.
    ec = _era_map(con, f"""
        WITH ew AS (
            SELECT era, session_id,
                   COUNT(*) AS n_edits,
                   COUNT(DISTINCT json_extract_string(
                       (SELECT raw FROM raw_records WHERE uuid = turn_uuid LIMIT 1),
                       '$.message.content[0].input.file_path')) AS n_distinct_paths
            FROM tool_calls_v
            WHERE tool_name IN ('Edit', 'Write') AND {burnin_sql} AND {eras_sql}
            GROUP BY 1, 2
        )
        SELECT era, AVG(n_edits * 1.0 / NULLIF(n_distinct_paths, 0))
        FROM ew GROUP BY era
    """)

    return [
        ("% turns end_turn",        *_fmt_eras(sr_end, pct_format=True)),
        ("% turns max_tokens",      *_fmt_eras(sr_max, pct_format=True)),
        ("Tool retry rate (≤60s)",  *_fmt_eras(rr, pct_format=True)),
        ("Edit churn (edits/path)", *_fmt_eras(ec)),
    ]


def _era_count_columns(alias_prefix: str = "n") -> str:
    """`COUNT(*) FILTER (WHERE era='X') AS n_0, ...` — one column per era."""
    return ", ".join(
        f"COUNT(*) FILTER (WHERE era = '{e}') AS {alias_prefix}_{i}"
        for i, e in enumerate(report_eras())
    )


def _skill_breakdown(con: duckdb.DuckDBPyConnection) -> list[tuple]:
    n_eras = len(report_eras())
    return con.execute(f"""
        SELECT skill_name, {_era_count_columns()}
        FROM tool_calls_v
        WHERE skill_name IS NOT NULL
        GROUP BY 1 ORDER BY {' DESC, '.join(f'n_{i}' for i in reversed(range(n_eras)))} DESC
    """).fetchall()


def _top_cost_days(con: duckdb.DuckDBPyConnection, n: int = 10) -> list[tuple]:
    return con.execute("""
        SELECT date, era, SUM(n_turns), ROUND(SUM(est_cost_usd), 2)
        FROM daily_usage GROUP BY 1, 2 ORDER BY 4 DESC NULLS LAST LIMIT ?
    """, [n]).fetchall()


def _top_tools(con: duckdb.DuckDBPyConnection, n: int = 10) -> list[tuple]:
    return con.execute(f"""
        SELECT tool_name, {_era_count_columns()}, COUNT(*) AS total
        FROM tool_calls_v
        GROUP BY 1 ORDER BY total DESC LIMIT ?
    """, [n]).fetchall()


def _md_table(headers: list[str], rows: list[tuple]) -> str:
    out = ["| " + " | ".join(headers) + " |",
           "|" + "|".join(["---"] * len(headers)) + "|"]
    for r in rows:
        out.append("| " + " | ".join(str(c) if c is not None else "n/a" for c in r) + " |")
    return "\n".join(out)


def _context_composition(con) -> list[tuple]:
    """Cold-prefix per session = fixed context (system prompt + tool defs + MCP
    catalog + skills) sent on the session's first request. This is the metric a
    connector prune (e.g. removing the Miro MCP) moves — the prefix shrinks."""
    rows = con.execute(f"""
        SELECT era, AVG(cold_prefix_tokens), median(cold_prefix_tokens)
        FROM session_first_turn
        WHERE {_burnin_exclusion_sql("ts")} AND {_era_in_sql(report_eras())}
        GROUP BY era
    """).fetchall()
    return [
        ("Mean cold-prefix tokens/session",   *_fmt_eras({r[0]: r[1] for r in rows})),
        ("Median cold-prefix tokens/session", *_fmt_eras({r[0]: r[2] for r in rows})),
    ]


def _cold_prefix_recent(con, n: int = 10) -> list[tuple]:
    """Mean cold-prefix per active day (chronological). A config change — MCP
    prune, skill add — surfaces here as a step in the daily series."""
    rows = con.execute("""
        SELECT date,
               COUNT(*) AS n_sessions,
               CAST(ROUND(AVG(cold_prefix_tokens)) AS BIGINT) AS mean_cold_prefix
        FROM session_first_turn
        GROUP BY date ORDER BY date DESC LIMIT ?
    """, [n]).fetchall()
    return [(r[0].isoformat(), f"{r[1]:,}", f"{r[2]:,}") for r in reversed(rows)]


def _snapshot_component_rows(n: int = 15):
    """Latest context snapshot's components with Δ vs the prior snapshot.
    Returns (snapshot_meta, rows) or (None, None) if no snapshot exists."""
    if not SNAPSHOTS_DIR.exists():
        return None, None
    snaps = sorted(SNAPSHOTS_DIR.glob("context-*.json"))
    if not snaps:
        return None, None
    try:
        latest = json.loads(snaps[-1].read_text())
    except Exception:
        return None, None
    prior_map = {}
    if len(snaps) >= 2:
        try:
            prior = json.loads(snaps[-2].read_text())
            prior_map = {c["name"]: c["tokens"] for c in prior.get("components", [])}
        except Exception:
            prior_map = {}
    have_prior = bool(prior_map)
    rows = []
    for c in latest.get("components", [])[:n]:
        if have_prior:
            delta = c["tokens"] - prior_map.get(c["name"], 0)
            dstr = f"{delta:+,}" if delta else "0"
        else:
            dstr = "—"
        rows.append((c["name"], c["kind"], f"{c['tokens']:,}", dstr))
    return latest, rows


def _token_lanes(con) -> list[tuple]:
    """Cost share by token lane (input / cache_read / cache_write / output).
    Cache-write share is a prefix-churn signal; cache_read share reflects reuse."""
    rows = con.execute(f"""
        SELECT era,
            SUM(COALESCE(input_tokens,0)         * price_input        / 1e6) AS c_input,
            SUM(COALESCE(cache_read_tokens,0)    * price_cache_read   / 1e6) AS c_cread,
            SUM(COALESCE(cache_creation_5m_tokens,0) * price_cache_write_5m / 1e6
              + COALESCE(cache_creation_1h_tokens,0) * price_cache_write_1h / 1e6) AS c_cwrite,
            SUM(COALESCE(output_tokens,0)        * price_output       / 1e6) AS c_output
        FROM turn_costs
        WHERE {_burnin_exclusion_sql("ts")} AND {_era_in_sql(report_eras())}
        GROUP BY era
    """).fetchall()
    by_era = {r[0]: [v or 0.0 for v in r[1:]] for r in rows}
    lanes = [("input", 0), ("cache_read", 1), ("cache_write", 2), ("output", 3)]

    def share(vals, i):
        tot = sum(vals) if vals else 0
        return (vals[i] / tot) if tot else None

    return [
        (name, *_fmt_eras({era: share(vals, i) for era, vals in by_era.items()},
                          pct_format=True))
        for name, i in lanes
    ]


def _mcp_token_attribution(con, n: int = 10) -> list[tuple]:
    """Approx tokens attributed to each MCP server: request args + returned
    result payloads, /4 as a rough tokens proxy. Result payloads (large JSON
    from e.g. Grafana) are usually the real cost, distinct from the always-on
    catalog cost of merely having the server connected."""
    return con.execute("""
        WITH user_blocks AS (
            SELECT UNNEST(json_extract(raw, '$.message.content')::JSON[]) AS block
            FROM raw_records
            WHERE record_type = 'user' AND ts IS NOT NULL
              AND json_type(raw, '$.message.content') = 'ARRAY'
        ),
        results AS (
            SELECT
                json_extract_string(block, '$.tool_use_id') AS tool_use_id,
                length(CAST(json_extract(block, '$.content') AS VARCHAR)) AS result_chars
            FROM user_blocks
            WHERE json_extract_string(block, '$.type') = 'tool_result'
        )
        SELECT tc.mcp_server,
               COUNT(*) AS calls,
               CAST(ROUND((SUM(COALESCE(tc.input_size_chars,0))
                         + SUM(COALESCE(r.result_chars,0))) / 4.0) AS BIGINT) AS approx_tokens
        FROM tool_calls_v tc
        LEFT JOIN results r ON r.tool_use_id = tc.tool_use_id
        WHERE tc.mcp_server IS NOT NULL
        GROUP BY 1 ORDER BY approx_tokens DESC LIMIT ?
    """, [n]).fetchall()


def _efficiency_table(con) -> list[tuple]:
    """SOTA tokenomics: normalize spend by resolved user goal, not raw volume.
    A 'goal' proxy = a human text prompt (excludes tool_result continuations).
    Subagent share tracks how much output is delegated off the main thread."""
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())
    goals = _era_map(con, f"""
        SELECT era, COUNT(*) FROM user_prompts_v
        WHERE content_kind = 'text' AND {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)
    toks = {r[0]: (r[1], r[2]) for r in con.execute(f"""
        SELECT era,
            SUM(COALESCE(input_tokens,0) + COALESCE(cache_creation_5m_tokens,0)
                + COALESCE(cache_creation_1h_tokens,0)) AS tin,
            SUM(est_cost_usd) AS usd
        FROM turn_costs
        WHERE {burnin_sql} AND {eras_sql}
        GROUP BY era
    """).fetchall()}
    sub = _era_map(con, f"""
        SELECT era,
            SUM(COALESCE(output_tokens,0)) FILTER (WHERE is_sidechain) * 1.0
              / NULLIF(SUM(COALESCE(output_tokens,0)), 0)
        FROM turns_v
        WHERE {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)

    def per_goal(idx) -> dict:
        out = {}
        for era in report_eras():
            vals, ng = toks.get(era), goals.get(era)
            out[era] = None if (not vals or not ng or vals[idx] is None) else vals[idx] / ng
        return out

    return [
        ("Tokens per user goal",        *_fmt_eras(per_goal(0))),
        ("Est USD per user goal",       *_fmt_eras(per_goal(1))),
        ("Subagent output-token share", *_fmt_eras(sub, pct_format=True)),
    ]


def _headroom_activity(con) -> list[tuple]:
    """Induced-rework proxy for context compression. `headroom_retrieve` pulls
    evicted content back in (uncompressed) — a rising retrieve-per-goal rate is
    the agent 'fighting' compression, the cost that per-turn savings ignore."""
    burnin_sql = _burnin_exclusion_sql("ts")
    eras_sql = _era_in_sql(report_eras())
    rows = con.execute(f"""
        SELECT
            CASE
                WHEN tool_name LIKE '%headroom_retrieve%' THEN 'retrieve'
                WHEN tool_name LIKE '%headroom_compress%' THEN 'compress'
                WHEN tool_name LIKE '%headroom_stats%'    THEN 'stats'
                ELSE 'other'
            END AS op,
            era, COUNT(*)
        FROM tool_calls_v
        WHERE tool_name LIKE '%headroom%' AND {eras_sql}
        GROUP BY 1, 2 ORDER BY 1
    """).fetchall()
    by_op: dict[str, dict[str, int]] = {}
    for op, era, n in rows:
        by_op.setdefault(op, {})[era] = n
    out = [(f"headroom_{op} calls", *_fmt_eras(counts))
           for op, counts in sorted(by_op.items())]

    goals = _era_map(con, f"""
        SELECT era, COUNT(*) FROM user_prompts_v
        WHERE content_kind = 'text' AND {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)
    retr = _era_map(con, f"""
        SELECT era, COUNT(*) FROM tool_calls_v
        WHERE tool_name LIKE '%headroom_retrieve%' AND {burnin_sql} AND {eras_sql}
        GROUP BY era
    """)

    out.append(("Retrieve calls per user goal", *_fmt_eras({
        era: (retr.get(era, 0) / goals[era]) if goals.get(era) else None
        for era in report_eras()
    })))
    return out


def _load_changes() -> list[dict]:
    """Config-change timeline so trend steps are attributable."""
    if not CHANGES_YAML.exists():
        return []
    try:
        data = yaml.safe_load(CHANGES_YAML.read_text()) or {}
        return data.get("changes", [])
    except Exception:
        return []


def _enumerate_context_components() -> list[tuple[str, str, str]]:
    """(kind, name, text) for each on-disk always-on context contributor.
    Covers what is readable locally: skill SKILL.md files and the CLAUDE.md
    chain. claude.ai MCP connectors have no on-disk schema, so they are not
    counted here — their weight is captured by the measured cold-prefix."""
    comps: list[tuple[str, str, str]] = []
    roots = [
        SKILLS_DIR,
        HOME / ".claude" / "plugins" / "marketplaces",
    ]
    if PROJECT_DIR:
        roots.append(PROJECT_DIR / ".claude" / "skills")
    seen = set()
    for root in roots:
        if not root.exists():
            continue
        for skill_md in sorted(root.rglob("SKILL.md")):
            name = skill_md.parent.name
            if name in seen:
                continue
            seen.add(name)
            try:
                comps.append(("skill", name, skill_md.read_text()))
            except Exception:
                pass
    for md in [HOME / ".claude" / "CLAUDE.md"] + ([PROJECT_DIR / "CLAUDE.md"] if PROJECT_DIR else []):
        if md.exists():
            try:
                comps.append(("claude_md", str(md).replace(str(HOME), "~"), md.read_text()))
            except Exception:
                pass
    return comps


def _snapshot_via_count_tokens(comps: list, model: str) -> list:
    """Exact per-component token counts, or [] if the API isn't reachable.

    count_tokens is free (no generation tokens) but still needs an account —
    an `ant auth login` profile, read from disk by a bare Anthropic().
    """
    try:
        import anthropic
    except ImportError:
        print("warn: anthropic SDK not installed (pip install anthropic in the venv)",
              file=sys.stderr)
        return []
    try:
        client = anthropic.Anthropic()
        return [
            {"kind": k, "name": n,
             "tokens": client.messages.count_tokens(
                 model=model, messages=[{"role": "user", "content": t}]).input_tokens}
            for k, n, t in comps
        ]
    except Exception as e:
        # Note: the SDK raises TypeError (not an auth-specific class) when no
        # credential resolves, so print the message rather than the type.
        msg = str(e).strip('"').split(".")[0]
        print(f"warn: count_tokens unavailable — {msg}", file=sys.stderr)
        return []


def cmd_snapshot(args) -> None:
    """Measure the enumerable always-on context surface (skills + CLAUDE.md chain).

    Prefers exact token counts via count_tokens; falls back to a local character
    estimate when no API account is configured, so a snapshot is always written.
    """
    comps = [(k, n, t) for k, n, t in _enumerate_context_components() if t.strip()]
    if not comps:
        print("warn: no context components found; skipping snapshot", file=sys.stderr)
        return

    results = [] if args.local else _snapshot_via_count_tokens(comps, args.model)
    if results:
        method = "count_tokens"
    else:
        # Estimate locally rather than write nothing. Detecting *when* the
        # context surface stepped needs a measure that is consistent over time,
        # not accurate in absolute terms — and every input is a local file.
        # Absolute values here are NOT comparable to the measured cold-prefix;
        # only snapshot-to-snapshot deltas are meaningful.
        if not args.local:
            print("warn: falling back to local estimate — run `ant auth login` "
                  "for exact counts", file=sys.stderr)
        results = [{"kind": k, "name": n, "tokens": round(len(t) / CHARS_PER_TOKEN)}
                   for k, n, t in comps]
        method = "chars_estimate"

    results.sort(key=lambda r: r["tokens"], reverse=True)
    total = sum(r["tokens"] for r in results)
    today = date.today()
    snapshot = {
        "date": today.isoformat(),
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "model": args.model,
        "method": method,       # count_tokens = exact; chars_estimate = approximate
        "total_tokens": total,
        "components": results,
    }
    SNAPSHOTS_DIR.mkdir(parents=True, exist_ok=True)
    out = SNAPSHOTS_DIR / f"context-{today.isoformat()}.json"
    out.write_text(json.dumps(snapshot, indent=2))
    print(f"wrote {out} ({len(results)} components, {total:,} tokens)")


def cmd_report(args) -> None:
    con = connect()
    REPORTS_DIR.mkdir(parents=True, exist_ok=True)
    today = date.today()

    min_ts, max_ts, era_days = _era_window(con)
    eras = report_eras()
    latest_days = era_days.get(eras[-1], 0) if eras else 0
    preliminary = (latest_days or 0) < PRELIMINARY_DAYS_THRESHOLD
    spans = con.execute("SELECT COUNT(*) FROM sessions WHERE spans_cutoff").fetchone()[0]

    out = []
    out.append(f"# Claude Code Usage Benchmark — {today.isoformat()}\n")
    if preliminary:
        out.append(f"> **RESULTS PRELIMINARY** — only {latest_days} day(s) in the current "
                   f"era `{eras[-1] if eras else '?'}` (threshold "
                   f"{PRELIMINARY_DAYS_THRESHOLD}). Trends are unstable.\n")
    snapshot = _latest_price_snapshot()
    price_stamp = (f" · Prices: `{snapshot['tag']}` "
                   f"(fetched {snapshot['fetched_at'][:10]})") if snapshot else ""
    days_str = " · ".join(f"{e}: {era_days.get(e, 0)}d" for e in eras)
    out.append(f"Eras: {' → '.join(eras)} · Window: {min_ts.date() if min_ts else '?'} → "
               f"{max_ts.date() if max_ts else '?'} · Active days — {days_str} · "
               f"Burn-in: {BURN_IN_HOURS}h after each era boundary excluded from rates."
               f"{price_stamp}\n")
    out.append(f"\n_Δ and % compare the two most recent eras "
               f"({eras[-2]} → {eras[-1]})._\n" if len(eras) >= 2 else "")

    specs = _era_specs()
    if specs:
        out.append("\n## Era specs\n")
        out.append("_Era ids are neutral on purpose — a config change can introduce or "
                   "remove any property, so naming a column after one of them goes stale "
                   "as soon as a later change toggles it back. This is what each column's "
                   "setup actually was; the rows that differ between two columns are what "
                   "that era's change moved._\n")
        out.append(_md_table(
            ["Era", "From", "Change"],
            [(e,
              specs[e]["started"].isoformat() if specs.get(e, {}).get("started")
              else "start of data",
              specs.get(e, {}).get("change") or "—")
             for e in eras],
        ))
        dimensions = sorted({k for e in eras for k in specs.get(e, {}).get("spec", {})})
        if dimensions:
            out.append("")
            out.append(_md_table(
                ["Setup dimension", *eras],
                [(dim, *[specs.get(e, {}).get("spec", {}).get(dim, "—") for e in eras])
                 for dim in dimensions],
            ))

    out.append("\n## Headline\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _headline_metrics(con),
    ))

    out.append("\n## Context composition\n")
    out.append("_Cold-prefix = fixed context (system prompt + tool defs + MCP catalog "
               "+ skills) sent on a session's first request. This is what an MCP/connector "
               "prune moves._\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _context_composition(con),
    ))
    out.append("\n_Recent daily mean (watch for a step after a config change):_\n")
    out.append(_md_table(
        ["Date", "Sessions", "Mean cold-prefix"],
        _cold_prefix_recent(con),
    ))
    snap_meta, snap_rows = _snapshot_component_rows()
    if snap_rows:
        out.append(f"\n_Exact per-component snapshot ({snap_meta['date']}, "
                   f"{snap_meta['total_tokens']:,} tokens counted; on-disk surface only "
                   f"— claude.ai connectors not included):_\n")
        out.append(_md_table(["Component", "Kind", "Tokens", "Δ vs prior"], snap_rows))

    out.append("\n## Throughput\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _throughput_table(con),
    ))

    out.append("\n## Cost (per model, post-burn-in)\n")
    out.append("_**Not a bill.** Every USD figure in this report is the list-price "
               "cost this token volume *would* have incurred on the paid API. Claude "
               "Code runs on a subscription, so actual per-token spend is $0 — treat "
               "these as a relative efficiency yardstick between eras, not money._\n")
    cost_rows = [(r[0], r[1], f"{r[2]:,}", f"{r[3]:,}", f"${r[4]:,.2f}" if r[4] else "n/a")
                 for r in _cost_table(con)]
    out.append(_md_table(["Model", "Era", "Turns", "Output tokens", "Est USD"], cost_rows))

    eras = report_eras()
    mix = _model_mix(con)
    if mix:
        out.append("\n## Model mix (confounder)\n")
        out.append("_Share of turns by model in each era. The era columns are meant to "
                   "isolate a configuration change, but the model in use drifted across "
                   "the same boundaries. Where a row moves sharply between two eras, the "
                   "delta in every other table is a mix of config **and** model — read "
                   "the controlled comparison below instead._\n")
        out.append(_md_table(["Model", *eras], mix))

    ctrl = _control_model(con)
    out.append("\n## Controlled comparison (single model)\n")
    if ctrl:
        out.append(f"_Recomputed over `{ctrl}` only — the model with the most turns "
                   "present in every reported era. Holding the model fixed is what makes "
                   "an era delta attributable to the configuration change. Per-turn only: "
                   "a user goal can be answered across several models, so it has no "
                   "single-model form._\n")
        out.append(_md_table(["Metric", *eras, "Δ", "%"], _controlled_metrics(con, ctrl)))
    else:
        out.append("_No model appears in every reported era, so no controlled comparison "
                   "is possible. Every era delta in this report confounds the "
                   "configuration change with a change of model._\n")

    out.append("\n## Token lanes\n")
    out.append("_Cost share by lane. cache_read = cheap reuse; cache_write = prefix "
               "churn (config edits that bust the cache); output = the expensive lane._\n")
    out.append(_md_table(
        ["Lane", *report_eras(), "Δ", "%"],
        _token_lanes(con),
    ))

    out.append("\n## Quality proxies\n")
    out.append("_Panel-level read: require ≥2 of 4 to move in the same direction "
               "before claiming a quality delta._\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _quality_table(con),
    ))

    out.append("\n## Skills\n")
    skill_rows = _skill_breakdown(con)
    if skill_rows:
        out.append(_md_table(["Skill", *report_eras()], skill_rows))
    else:
        out.append("_No skill invocations recorded._")

    out.append("\n## Top 10 cost days\n")
    out.append(_md_table(
        ["Date", "Era", "Turns", "Est USD"],
        [(r[0], r[1], f"{r[2]:,}", f"${r[3]:,.2f}" if r[3] else "n/a") for r in _top_cost_days(con)],
    ))

    out.append("\n## Top tools (all-time)\n")
    out.append(_md_table(
        ["Tool", *report_eras(), "Total"],
        _top_tools(con),
    ))

    out.append("\n## MCP token attribution (all-time, approx)\n")
    mcp_rows = _mcp_token_attribution(con)
    if mcp_rows:
        out.append("_Approx tokens = (request args + result payloads) / 4. Result "
                   "payloads are usually the real cost, separate from the always-on "
                   "catalog cost of having the server connected._\n")
        out.append(_md_table(
            ["MCP server", "Calls", "Approx tokens"],
            [(r[0], f"{r[1]:,}", f"{r[2]:,}") for r in mcp_rows],
        ))
    else:
        out.append("_No MCP tool calls recorded._")

    out.append("\n## Efficiency\n")
    out.append("_Spend normalized by resolved user goal (a human text prompt), not raw "
               "volume — the SOTA tokenomics framing (cost-of-pass / tokens-per-success)._\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _efficiency_table(con),
    ))

    out.append("\n## Headroom activity (compression cost)\n")
    out.append("_`headroom_retrieve` pulls compression-evicted content back in — the "
               "induced rework the per-turn savings ignore. If retrieve-per-goal is "
               "non-trivial, the per-turn compression 'gains' are being competed away "
               "by extra work._\n")
    out.append(_md_table(
        ["Metric", *report_eras(), "Δ", "%"],
        _headroom_activity(con),
    ))

    changes = _load_changes()
    if changes:
        out.append("\n## Change timeline\n")
        out.append("_Config changes, so trend steps above are attributable._\n")
        out.append(_md_table(
            ["Date", "Change"],
            [(str(c.get("date", "?")), str(c.get("change", ""))) for c in changes],
        ))

    out.append("\n## Risks observed in window\n")
    risks = []
    if spans > 0:
        risks.append(f"- {spans} session(s) span an era boundary; excluded from "
                     f"session-level metrics.")
    if preliminary:
        risks.append(f"- Window asymmetry: {days_str}. Wait for ≥"
                     f"{PRELIMINARY_DAYS_THRESHOLD} days in `{eras[-1]}` before "
                     f"drawing conclusions from its Δ.")
    synth = con.execute("SELECT COUNT(*) FROM turns_v WHERE model = '<synthetic>'").fetchone()[0]
    if synth:
        risks.append(f"- {synth} turn(s) had model='<synthetic>'; excluded from cost.")
    # Caveats that can't be derived from the data — an unverifiable boundary, a
    # known blend inside an era. They live in changes.yaml next to the era they
    # qualify, so they go stale with the data rather than in a doc nobody
    # re-reads.
    for q in _open_questions():
        risks.append(f"- {q}")
    if not risks:
        risks.append("- None automatically detected.")
    out.append("\n".join(risks))

    if snapshot:
        out.append("\n## Prices used\n")
        out.append(f"_Price tag `{snapshot['tag']}`, fetched {snapshot['fetched_at']} "
                   f"from {snapshot['source_url']}. USD per million tokens. These are "
                   f"published **list prices**, used to derive the notional costs above "
                   f"— not a billing record. The tag is a content hash of this table, so "
                   f"any figure in the report can be traced to the rates behind it._\n")
        out.append(_md_table(
            ["Model", "Input", "Cache read", "Cache write 5m", "Cache write 1h", "Output"],
            [[m, f"${r['input']}", f"${r['cache_read']}", f"${r['cache_write_5m']}",
              f"${r['cache_write_1h']}", f"${r['output']}"]
             for m, r in sorted((snapshot.get("rates") or {}).items())],
        ))

    out.append("\n## Methodology\n")
    _, boundaries = _era_timeline()
    out.append(f"- Eras are declared in `changes.yaml`; any entry with an `era:` key "
               f"opens one. Currently: {' → '.join(era_names())}.")
    for b_ts, b_name in boundaries:
        out.append(f"  - `{b_name}` from `{b_ts.isoformat()}`")
    out.append(f"- The report compares the {REPORT_ERAS} most recent eras; Δ and % are "
               f"the newest against the one before it.")
    out.append(f"- Era is stamped at ingest and re-derived on every `refresh`, so "
               f"editing `changes.yaml` needs no re-ingest.")
    out.append(f"- Burn-in: first {BURN_IN_HOURS}h after *each* era boundary dropped "
               f"from rate-based metrics.")
    out.append(f"- Spanning sessions ({spans}) excluded from session-level rates.")
    out.append(f"- Costs computed via `prices.yaml` per turn, applying the latest "
               f"effective_from ≤ turn.date for the matching model.")

    md = "\n".join(out) + "\n"

    report_path = REPORTS_DIR / f"bench-{today.isoformat()}.md"
    report_path.write_text(md)

    # Refresh `latest.md` symlink atomically.
    latest = REPORTS_DIR / "latest.md"
    if latest.is_symlink() or latest.exists():
        latest.unlink()
    latest.symlink_to(report_path.name)

    print(f"wrote {report_path}")
    print(f"      {latest} → {report_path.name}")


def cmd_query(args) -> None:
    """Open the warehouse read-only and run an ad-hoc SQL query."""
    con = connect()
    _install_views(con)
    try:
        result = con.execute(args.sql)
        df = result.fetchdf()
        if df.empty:
            print("(empty result)")
        else:
            print(df.to_string(index=False))
    except Exception as e:
        sys.exit(f"query failed: {e}")


def cmd_stats(args) -> None:
    """Quick sanity-stats command for step-2 verification."""
    con = connect()
    n_files = con.execute("SELECT COUNT(*) FROM _ingest_state").fetchone()[0]
    n_records = con.execute("SELECT COUNT(*) FROM raw_records").fetchone()[0]
    bytes_seen = con.execute(
        "SELECT COALESCE(SUM(last_byte_offset), 0) FROM _ingest_state"
    ).fetchone()[0]
    ts_range = con.execute(
        "SELECT MIN(ts), MAX(ts) FROM raw_records WHERE ts IS NOT NULL"
    ).fetchone()
    print(f"files tracked: {n_files}")
    print(f"records:       {n_records:,}")
    print(f"bytes ingested: {bytes_seen:,}")
    print(f"ts range:      {ts_range[0]} → {ts_range[1]}")


def main() -> None:
    parser = argparse.ArgumentParser(prog="bench", description=__doc__.splitlines()[0])
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_ingest = sub.add_parser("ingest", help="Incremental load from ~/.claude/projects/")
    p_ingest.add_argument("--project", help="Substring filter on project dir name")
    p_ingest.add_argument("-v", "--verbose", action="store_true")
    p_ingest.set_defaults(func=cmd_ingest)

    p_refresh = sub.add_parser(
        "refresh", help="Rebuild Parquet fact tables + sessions/daily_usage views"
    )
    p_refresh.set_defaults(func=cmd_refresh)

    p_prune = sub.add_parser(
        "prune", help="Drop data older than USAGE_BENCH_RETENTION_DAYS (default 30) and compact"
    )
    p_prune.set_defaults(func=cmd_prune)

    p_verify = sub.add_parser("verify", help="Run invariants + pinned-fixture check")
    p_verify.add_argument("--bootstrap", action="store_true",
                          help="Write verify_fixtures.yaml from current warehouse state")
    p_verify.set_defaults(func=cmd_verify)

    p_prices = sub.add_parser(
        "prices", help="Refresh prices.yaml from the published pricing page"
    )
    p_prices.add_argument("--check", action="store_true",
                          help="Report drift without writing; exit 1 if rates changed")
    p_prices.set_defaults(func=cmd_prices)

    p_report = sub.add_parser("report", help="Write reports/bench-YYYY-MM-DD.md")
    p_report.set_defaults(func=cmd_report)

    p_snapshot = sub.add_parser(
        "snapshot",
        help="Token-count the on-disk context surface (skills + CLAUDE.md) via "
             "count_tokens; needs an `ant auth login` profile. Skips gracefully.",
    )
    p_snapshot.add_argument("--model", default="claude-opus-4-8",
                            help="Model to token-count against (default claude-opus-4-8)")
    p_snapshot.add_argument("--local", action="store_true",
                            help="Skip the API and always use the local character "
                                 "estimate (no account needed)")
    p_snapshot.set_defaults(func=cmd_snapshot)

    p_query = sub.add_parser("query", help="Ad-hoc SQL over the warehouse")
    p_query.add_argument("sql", help="SQL string")
    p_query.set_defaults(func=cmd_query)

    p_stats = sub.add_parser("stats", help="Warehouse sanity stats")
    p_stats.set_defaults(func=cmd_stats)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()
