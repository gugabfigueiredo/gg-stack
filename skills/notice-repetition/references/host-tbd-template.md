# `host-tbd` proposal template

When `discover-target-host.sh` returns no clear host (no repo's `CLAUDE.md` /
`README.md` matches the cluster's tool affinity above threshold), the
proposal becomes `host-tbd`. The user picks a host at approval time and the
orchestrator re-runs with the chosen target.

```markdown
# Proposal: <suggested_name> (target host: TBD)

**Why:** <cluster_count> recent invocations across <cluster_sessions> sessions
match the same pattern.

**Pattern:** `<pattern>`
**Tool:** `<tool>`
**Kind:** `<kind>` (`parameterized: <true|false>`)

**No clear target host.** Discovery scored candidate repos below the affinity
threshold:

| Repo | Affinity | Reason |
|---|---|---|
| `<repo-1>` | <score> | <top matching keywords> |
| `<repo-2>` | <score> | <top matching keywords> |
| ... | ... | ... |

**Choices:**
1. Pick one of the above. Re-runs the orchestrator with `--target=<repo>`.
2. Type a different repo name. Discovery re-reads its `CLAUDE.md` / `README.md`
   and infers conventions.
3. Skip — the cluster is logged but no artifact is created.

**Sample invocations:**
- `<sample-1>`
- `<sample-2>`
- `<sample-3>`
```

## When all repos have low affinity

If the top affinity score is below 0.2, the cluster likely doesn't belong in
any current monorepo sibling. The proposal still surfaces the choices — the
user can either pick the best of a weak bunch or skip.

## When discovery scores are equal

If two or more repos tie within 0.05, list them in pattern-token-overlap
order. The user picks; the skill doesn't guess.
