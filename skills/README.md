# gg skillset

Skills that keep working when the job, repo or organization changes. They name no agent as the only
one that can use them. `gg-stack install` links them to `~/.agents/skills`, which Codex, Goose and
Antigravity read, and to `~/.claude/skills`.

Rules for a skill here:

- Repos, services, people, ids and paths come from configuration or the user.
- A skill states its own rules in its own terms: what it does by default, and
  what each setting turns on. It names no company.
- Configuration through env vars prefixed by the skill name (`PR_TEST_CMD`,
  `BRANCH_LINEAR_TEAM`, …), each listed in the skill's `## Configuration`.
- Portable shell: macOS (BSD) and Linux (GNU).
- Skills refer to each other by name, or to a sibling's script by relative path.
- What it keeps goes somewhere in the home folder that a variable can change, never next to the
  skill: that folder is replaced at every update.

Tests: `test/all.py skills`. How a change gets into use: [SETUP.md](../SETUP.md#update).
