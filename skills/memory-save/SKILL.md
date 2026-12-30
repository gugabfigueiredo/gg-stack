---
name: memory-save
description: Save a memory file for cross-session persistence. Replaces the auto-memory framework when it is disabled. Use when the user says "remember this" or when you've learned something durable about their preferences/setup.
type: skill
---

# memory-save

The replacement save path for when the agent's built-in memory is off.

## Configuration

Same as the `memory-load` skill: `MEMORY_DIR`, `MEMORY_PROJECT`, `MEMORY_PROJECTS_DIR`.

## Memory directory

The script resolves it with the `memory-load` skill's `scripts/memory-dir.sh` (honours `MEMORY_DIR`). Contains `MEMORY.md` (index) and one `.md` file per memory entry. If the directory doesn't exist the script exits 1: confirm the path with the user before creating it.

## Memory types

| Type | Filename prefix | When to use |
|---|---|---|
| `feedback` | `feedback*.md` | User correction or confirmation of an approach. Rule + Why + How to apply. |
| `project` | `project*.md` | Time-sensitive fact about ongoing work (incidents, status, decisions). Include absolute dates. |
| `reference` | `reference*.md` | Pointer to where info lives (tracker project, dashboard URL, etc.). |
| `user` | `user*.md` | Durable fact about the user (role, expertise, working style). |

The script joins type and slug the way the directory already does (`feedback-some-slug.md` or `feedback_some_slug.md`; `-` in an empty one).

## Save format

Each memory file has frontmatter + body:

```markdown
---
name: {{short-kebab-case-slug}}
description: {{one-line summary used to decide relevance later}}
metadata:
  type: feedback|project|reference|user
---

{{Body. For feedback/project, structure as: rule/fact, then **Why:** and **How to apply:** lines. Link related memories with [[their-slug]].}}
```

## Save procedure

0. **A rule that can be checked mechanically is not a note.** Notes stay on one machine and are recalled or not; a check runs everywhere gg-stack goes. Before saving a feedback rule, ask whether a command pattern, tool input or file content would show it broken. If so, propose the hook, gate or skill-script step instead, and save a note only for the reasoning the check can't carry. Organisation-specific rules go in that organisation's wrapper layer, not the base skill.
1. **Check for duplicates first**:
   ```bash
   <this skill's dir>/scripts/memory-save.sh --topic <word>...
   ```
   It ranks the memories mentioning any word (name and description count double). If one covers the fact, update it instead of creating a new one.
2. **Write it** — the file, its frontmatter and its MEMORY.md index line in one call, body on stdin:
   ```bash
   <this skill's dir>/scripts/memory-save.sh --type feedback --slug <kebab-slug> \
       --description "<one line used to decide relevance>" --title "<index title>" --hook "<~150 char hook>" <<'BODY'
   <rule or fact>
   **Why:** …
   **How to apply:** …
   BODY
   ```
   It names the file after the directory's existing separator, refuses to overwrite an existing file (pass `--update`, which also replaces its index line when `--title` or `--hook` is given) and refuses `--update` on a missing one.
3. Confirm to the user with the line it prints: "Saved as `<filename>`".

`scripts/test-memory-save.sh` covers it; run it after changing the script.

## What NOT to save

- Code patterns derivable from `git log` or `git blame`.
- Project structure (the agent can re-derive it by reading files).
- Ephemeral task state (use the agent's in-session task list).
- Anything already in the agent's project instruction files.

Don't save unless there's a non-obvious WHY worth preserving.
