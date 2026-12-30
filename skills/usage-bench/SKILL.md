---
name: usage-bench
description: Show the Claude Code token-usage benchmark report produced by the daily usage-bench run. Use when the user asks about their Claude token usage, spend, cache hit ratio, cold-prefix size, skill adoption, or says "usage bench", "how much am I burning", "token report".
---

# usage-bench

Reads the report the nightly run already produced. Does **not**
re-derive anything — `bin/daily.sh` owns the pipeline.

Code lives in this skill; data lives apart from it:

```bash
SKILL=~/.agents/skills/usage-bench
DATA=${USAGE_BENCH_HOME:-${AGENT_STATE_DIR:-$HOME/.agents/state}/usage-bench}
```

`$DATA` holds the warehouse, reports, snapshots, the live `prices.yaml` (seeded
from `prices.seed.yaml`), `verify_fixtures.yaml` and the venv. `daily.sh`
builds the venv when it is missing or `requirements.txt` changed.

## Configuration

- `USAGE_BENCH_HOME`: data folder. Default `$AGENT_STATE_DIR/usage-bench`.
- `USAGE_BENCH_CHANGES`: the timeline of your setup. Default
  `~/.config/usage-bench/changes.yaml`; without it there is one era.
- `USAGE_BENCH_RETENTION_DAYS`: default 30; `0` keeps everything. `bench prune`
  (after `refresh` in `daily.sh`) rolls transcripts untouched for longer into
  `pruned_daily`, drops their raw records and compacts the warehouse. Only bench
  results outlive the window: `daily_usage` (live + `pruned_daily`), reports
  and context snapshots (component names and token counts, no text).
- `USAGE_BENCH_PROJECT_DIR`: a project whose `CLAUDE.md` and `.claude/skills`
  count toward the context snapshot. Unset: only the user-level ones count.
  Machine-local; set it in `$DATA/env`, which `daily.sh` sources.

## Default: show the latest report

```bash
ls -l "$DATA"/reports/latest.md   # symlink target names the report date
cat "$DATA"/reports/latest.md
```

`latest.md` symlinks to `bench-YYYY-MM-DD.md`. If that date isn't today, say so
before printing — the nightly run was missed (laptop asleep) or failed. Then offer
the refresh below.

## Refresh on demand

```bash
"$SKILL"/bin/daily.sh
```

Runs ingest → refresh → snapshot → report → verify. It redirects **all** its
output to `reports/cron.log`, so the command prints nothing on success. After it
returns, `cat reports/latest.md` for the report and `tail -40 reports/cron.log`
for the run log (both under `$DATA`).

## Verify results are not in the report

`bench.py verify` output only lands in `cron.log`. Check it when the numbers look
off:

```bash
grep -E "\[(OK|FAIL)" "$DATA"/reports/cron.log | tail -10
```

Known-standing failure: `record_count_roundtrip` (warehouse row count exceeds
source). It has been failing while the rest pass — don't report it as new.

`snapshot` warns `count_tokens unavailable` and falls back to a local character
estimate. That is expected — exact counts need an Anthropic Console account,
which doesn't exist for this machine. Deltas between snapshots are still valid;
absolute totals are not comparable to the measured cold-prefix.

## Eras

Comparison columns come from `$USAGE_BENCH_CHANGES` (default
`~/.config/usage-bench/changes.yaml`; the form is in `changes.example.yaml`): any entry with an `era:` key opens
one, and `refresh` re-stamps history from it (no re-ingest). Ids are neutral
(`e0`, `e1`) with a `spec:` block describing the setup — the report's "Era
specs" matrix shows which dimension each change moved. The report shows the 3
most recent eras; Δ compares the newest against the one before it.

Unresolved caveats about an era — an unverifiable boundary, a sample not to
trust yet — are recorded as `open_question:` in `changes.yaml` and printed under
the report's **Risks observed in window**, ageing out when the era stops being
reported. Read them from the report.

Which eras exist, when they start and what is outstanding about them is *state*.
It lives in `changes.yaml` and the report. Do not restate it here — a copy in
this file goes stale silently and there is nothing to notice it.

## Ad-hoc

The CLI needs the venv — system python has no `duckdb`.

```bash
USAGE_BENCH_HOME="$DATA" "$DATA"/.venv/bin/python "$SKILL"/bench.py stats
USAGE_BENCH_HOME="$DATA" "$DATA"/.venv/bin/python "$SKILL"/bench.py query "<sql>"
USAGE_BENCH_HOME="$DATA" "$DATA"/.venv/bin/python "$SKILL"/bench.py prices --check   # price drift, no write
```

Subcommands: `ingest refresh verify report snapshot prices query stats`.

## Schedule

gg-stack doesn't schedule it. Have the system run `bin/daily.sh` once a day (a LaunchAgent, a systemd
timer or cron) and force a run through that instead of calling the script directly.
