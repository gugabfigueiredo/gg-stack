---
name: memory-load
description: Load memory files relevant to a topic into context. Replaces auto-memory's auto-inject behavior. Use when the user asks "what do you know about X", before starting work that overlaps with prior decisions, or when the user mentions a past incident.
type: skill
---

# memory-load

Memory is not auto-injected when the agent's built-in memory is off. Use this skill to pull in what's relevant for the current task.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `MEMORY_DIR` | derived, see below | The memory directory. When set, it wins over everything else. |
| `MEMORY_PROJECT` | current directory | The project path the directory is derived from. |
| `MEMORY_PROJECTS_DIR` | `$AGENT_PROJECTS_DIR`, else `~/.agents/projects` | The agent's per-project state directory. |

## Memory location

Resolve it, don't guess it:

```bash
<this skill's dir>/scripts/memory-dir.sh          # prints the directory
<this skill's dir>/scripts/memory-dir.sh --list   # also prints the MEMORY.md index
```

Without `MEMORY_DIR`, the directory is `$MEMORY_PROJECTS_DIR/<project>/memory`, where `<project>` is the project path with every character other than letters and digits (so `/` and `.`) replaced by `-`, the same way the agent names its per-project directories. In a linked git worktree the project path is the main checkout's (plus the same subfolder), so every worktree of a repo shares one memory; `scripts/test-memory-dir.sh` checks it. The script exits 1 when the directory doesn't exist.

`MEMORY.md` is the index (one line per memory file).

## Load procedure

1. **Always start with MEMORY.md** — Read the index. The one-line hooks tell you what each file covers.
2. **Identify relevant entries** for the current topic by matching the topic against filenames and hooks. For example:
   - User mentions a workflow engine → `feedback-<engine>-*.md`, `reference-<engine>-*.md`
   - Working on a given integration → `project-<integration>-*.md`
   - Setting up git work → `feedback-branch-*.md`, `feedback-commit-*.md`
3. **Read the selected files**. Don't load everything — load 3-8 relevant entries, not all 50+.
4. **Verify before recommending**: A memory that names a specific function/file/flag is a claim that it existed when the memory was written. Before acting on it, grep/check the current code.

## When the user asks "what do you remember about X"

1. Read MEMORY.md.
2. Filter index by keyword match against X.
3. Read the matching files.
4. Summarize the entries in plain prose, citing each by file name. Don't quote the full files.

## Stale memory handling

If a memory's specific claims (file paths, function names, status dates) contradict current state of the codebase or current date:

- Trust current state over the memory.
- Mention to the user that the memory looks stale.
- Offer to delete or update it via the `memory-save` skill.
