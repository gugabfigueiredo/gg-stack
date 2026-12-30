---
name: pr-merged-hook
description: After PRs merge, check whether each one shows its intended effect in production. Runs scripts/pr-merged-hook.sh, which pulls each merged PR's diff, takes the string literals the new code adds, and counts them in production Loki logs since the merge against the same-length window before it, with a crash check per service that emits them. The judgement per PR is yours. Use when the user asks whether a merged PR works, to verify or audit PRs merged in a window, to check PRs in Grafana, or to look for silent regressions after a release.
---

# pr-merged-hook

The post-merge counterpart of reviewing a PR: the code is in, and the question is
whether production behaves the way the PR said it would. The script does the
mechanical half for every PR at once, in one turn. You read its rows and give a
verdict per PR, citing what it found.

## Configuration

| Env var | Required | Controls |
|---|---|---|
| `GRAFANA_URL`, `GRAFANA_API_KEY` | yes | Grafana stack and a token that can query Loki. |
| `PR_MERGED_HOOK_LOKI_UID` | yes | Loki datasource uid. |
| `PR_MERGED_HOOK_SELECTOR` | yes | LogQL stream selector for production, e.g. `{cluster="prod"}`. |
| `PR_MERGED_HOOK_INERT_PATHS` | no | Regex for files that change no production behaviour. Default: docs, tests, testdata, CI config, `*.md`, `go.sum`. |
| `PR_MERGED_HOOK_REPO_ROOT` | no | Directory holding local checkouts. With it, a literal already in the merge's parent commit is dropped as not new. |

A wrapper skill usually sets all of these. `gh` must be authenticated to the repo's org.

## Run

```bash
scripts/pr-merged-hook.sh --repo <owner/repo> --since <YYYY-MM-DD|7d> [--until <YYYY-MM-DD>]
scripts/pr-merged-hook.sh --repo <owner/repo> --pr <n> [<n>...]
```

`--max-candidates` (default 5) caps the strings searched per PR, and `--jobs` (default 4)
sets how many PRs run in parallel. The output is a JSON array sorted by merge time;
`--help` documents every field. Tests: `scripts/test-pr-merged-hook.sh`.

## Judge each row

The `hint` is where the verdict starts, not the verdict.

| hint | Usually becomes | Check before you say so |
|---|---|---|
| `signal` | ✅ works | The candidate is the PR's behaviour, not an incidental string. `crashes.since` is not above `crashes.before` for the services listed. |
| `pre-existing` | ⚠️ inconclusive | The string was logged before the merge too, so its hits prove nothing. Look for a better fingerprint. |
| `no-hits` | ⏳ not yet deployed, or path not run | `windowSeconds` is shorter than a deploy, or the code path is rare. Not "broken": absence is negative evidence. |
| `no-candidates` | needs a fingerprint | The change emits no new string (a refactor, a number, a metric). Find one yourself or call it `no-observable-signal`. |
| `no-observable-signal` | ➖ | Every file is inert. Say so in one line, no fishing. |
| `not-merged` | ― | Drop it, or tell the user the PR is still open. |
| `error` | ― | Read `error`: a wrong number, `gh` auth, or Loki refusing the query. Re-run that PR alone once fixed. |

Go beyond the script only for rows it cannot settle. For a few of them, query Loki
directly (or a Grafana MCP if one is connected). For many, one subagent per row with
the row's JSON as its brief. Reach for Prometheus or Tempo only when the PR changes a
metric or a span: the script reads logs only.

## A good fingerprint

When you replace the script's candidates, pick a string only the new code emits:

- a new error type or sentinel: search for its literal value as it appears in log lines;
- a new constant: bucket, queue or topic name; confirm the old value disappears;
- a new log message or `fmt.Errorf` format;
- a fix: count the old error before vs after the merge; a drop to zero is the evidence.

Avoid common words, identifiers that also live in dependencies, and anything only in
tests.

## Report

```
# Merged-PR check: <repo>, <window>

✅ works N · ⚠️ partial/inconclusive N · ❌ broken N · ➖ no signal N · ⏳ not yet deployed N

### ❌ #X <title>
Merged <ts>. Fingerprint `<text>`: <hits> since, <preHits> before, on <service>.
Evidence: <first seen, crash counts, or quoted log lines>
Caveat: <if any>
```

Broken and partial PRs first. About five lines per PR unless asked for more.

## Anti-patterns

- **"No errors" as success.** A PR works when its expected positive signal shows up.
- **Pinning `service_name` from the repo name.** Shared packages run in many binaries;
  the script searches unscoped and reads the service off the hits. Keep it that way in
  follow-up queries.
- **Skipping the baseline on a fix.** Without the before window you cannot show the bug
  stopped. `preHits` is that baseline.
- **Fixing what you find.** Report and stop; the user decides.
