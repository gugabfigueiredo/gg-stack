# Set up gg-stack

For people and agents. `bin/gg-stack` does the work; run it and follow its last line.

1. Get a clone, anywhere but in `~/.local/share/gg-stack`. Skip this when you are reading this file in one.

   ```bash
   git clone <address of this repo> gg-stack && cd gg-stack
   ```

2. See what is there and what is next. This changes nothing.

   ```bash
   bin/gg-stack check
   ```

3. Install it for the agents the user wants (`claude`, `codex`, `goose`, `antigravity`).

   ```bash
   bin/gg-stack install --agent <name>
   ```

   In a terminal it asks. An agent has no terminal: it gets a list and exit 3, shows the list to the
   user, and runs the command again with `--confirm` only after a yes.

4. Prove that the guards work here.

   ```bash
   ~/.local/bin/gg-stack verify
   ```

5. Start a new session of the agent; a running one doesn't notice. Codex asks once whether it may
   trust the new hooks, and runs none before that.

Done when `check` says `next: nothing` and `verify` says that every guard meant for the agent holds.

## When something is in the way

It prints what, and installs nothing. **An agent never moves or changes that by itself**: it shows
the user and asks. Usually it is one of these:

| In the way | What to do, after the user's yes |
|---|---|
| A file or folder where a link goes | move it to `~/.agents/before-gg-stack/`, not next to where it was: agents load every skill and plugin they find in those folders |
| An agent's settings start the same guards | take those hooks out of the settings, or each guard runs twice |

## Update

Never by itself, only when the user asks for it.

1. The user's message starts with `update gg-stack`. More may follow. It means the latest release: the highest
   tag such as `v1.2.0`, not what is newest on `main`.
2. `~/.local/bin/gg-stack update` shows what is new and which guards change, and installs it. Tell the user what changed.

Without that message the same command only shows what is new, or asks when a person runs it in a terminal.
For any other version the user names a release or a commit, `update gg-stack <version>`, and the command is
`~/.local/bin/gg-stack update --to <version>`. One from elsewhere is named by the commit that `update --from` shows.

An agent never writes that message, or the approval it leaves, itself. The question stops mistakes; it
can't stop an agent that is set on answering it.

## Take it back

`~/.local/bin/gg-stack uninstall --agent <name>` for one agent, without `--agent` for everything. It asks as
installing does. What the guards remembered stays in `~/.agents/state`.

## Where things are

| Place | What |
|---|---|
| `~/.local/share/gg-stack/current` | the version in use; this one and the one before are kept |
| `~/.agents/hooks`, `~/.agents/skills/<name>`, `~/.agents/env.sh` | links into it |
| `~/.claude/skills/<name>` | the same skills, where Claude Code looks |
| `~/.claude/skills/gg-stack` | what starts the guards in Claude Code; a plugin, so `settings.json` stays as it is |
| `~/.codex/hooks.json` | the same for Codex |
| `~/.agents/plugins/gg-stack` | the same for Goose, 1.64 or newer |
| `~/.gemini/config/plugins/gg-stack` | the same for Antigravity |

A clone is for work on gg-stack. What you change there isn't in use until it is committed, on `main`
of the place `update` looks at (`~/.local/share/gg-stack/source`), part of a release there or named by its commit,
and installed.

Skills and guards share `~/.agents/env.sh`; the `plan` skill doesn't run without the session's id from it. The user adds this to `~/.zshenv` or `~/.bashrc`; `check` says
so when it is missing:

```bash
[ -r "$HOME/.agents/env.sh" ] && . "$HOME/.agents/env.sh"
```

`CLAUDE_CONFIG_DIR` and `CODEX_HOME` are followed when they are set while installing, and remembered
after that. Each agent has one folder: installing with another one moves it there.
