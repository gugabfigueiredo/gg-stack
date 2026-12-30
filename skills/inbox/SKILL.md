---
name: inbox
description: One sweep of what is waiting on you across Linear and Slack — unread Linear notifications, assigned Linear issues with recent activity, and Slack messages that mention you — merged into one row per card or thread. Runs scripts/inbox.sh, which opens the sweep, captures the connector replies through a PostToolUse hook, and de-duplicates them with last-run state. Use when the user asks what is waiting on them, for an inbox sweep, or what they need to answer.
type: skill
---

# inbox

Two turns: one to make the three connector calls in parallel, one to read the merged rows. Which rows are actually answerable is your judgement; the script only collects and de-duplicates.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `INBOX_SLACK_ME` | none | Your Slack user id. Your own messages are dropped and a message mentioning it waits on you. `sweep --me` overrides it. |
| `INBOX_LINEAR_TEAM` | none | Linear team key added to the `list_issues` call. Unset lists every team. |
| `INBOX_SLACK_CHANNELS` | none | Comma-separated channels to watch for questions you could answer (`product-questions`). Each adds one `in:#<channel>` search; its messages are `ask` rows. |
| `INBOX_CADENCE_LABELS` | none | Comma-separated Linear labels whose open cards must be updated on a cadence (`Support ticket`). Each adds one `list_issues` call by label. |
| `INBOX_CADENCE_LEVELS` | none | Level label → days between updates (`P1=1,P2=2,P3=7`). A tracked card's level label sets its cadence; with several, the strictest wins. |
| `INBOX_STATE` | `$XDG_STATE_HOME/inbox` (`~/.local/state/inbox`) | Last-run time, the open sweep and its captures. |

Replies reach the sweep through `inbox.sh capture`, which reads one JSON object on stdin: `session_id`, `tool_name`, `tool_use_id` and `tool_response`. Agents with a PostToolUse hook that sends that payload can install it once, so captures happen on their own. Claude Code's form, in `~/.claude/settings.json` under `hooks.PostToolUse` (adjust the matcher to your connector names):

```json
{"matcher": "mcp__claude_ai_Linear__get_notifications|mcp__claude_ai_Linear__list_issues|mcp__claude_ai_Slack__slack_search_public_and_private",
 "hooks": [{"type": "command", "command": "~/.agents/skills/inbox/scripts/inbox.sh capture 2>/dev/null || true"}]}
```

It writes only while a sweep is open (under an hour since `start`), grouped by session, so other sessions and the day's ordinary connector calls never leak into a sweep. Hooks don't inherit your shell env, so a non-default `INBOX_STATE` has to be set in the hook command too.

Without the hook, pipe each reply in yourself after the call, one `tool_use_id` per page:

```bash
jq -n --rawfile r reply.json '{session_id: "manual", tool_name: "<tool>", tool_use_id: "<n>", tool_response: $r}' \
  | scripts/inbox.sh capture
```

## Run it

1. `scripts/inbox.sh start [--since YYYY-MM-DD|<epoch>]`. It opens the window from the last run (24h on the first one) and prints the calls with their arguments filled in: three, plus one per watched channel and one per tracked label.
2. Make the calls in **one** turn. Follow `hasNextPage` / `cursor`; every page is captured.
3. `scripts/inbox.sh sweep`. It prints one markdown bullet per card or thread, waiting first: `- **yes|due|miss|ask|fyi** [item](link) (status) — who · when · source: latest update`. It records the window start as the last run. `--tsv` prints `SOURCE ITEM WHO LAST WAITING STATUS NOTE URL` columns instead.

Every entry you mention keeps its `[item](link)` markdown link, exactly as printed, even when you regroup or shorten the rows. Never write the item without its link, and never print the bare URL. Don't fetch a link the sweep already gave you.

After asking a filer for a missing level, `scripts/inbox.sh asked <card id>...` records it, so that card's `miss` row stops showing; once the label is set, its cadence takes over.

`sweep` refuses when a reply kind is missing (`notifications`, `issues`, `results`) rather than print a partial inbox. Make the missing call and run `sweep` again.

## How rows merge

- **Card id** is the key for Linear notifications (from the issue URL, or the `[ID]` prefix of a review title), assigned issues, and Slack bot messages that link a Linear issue (Linear's own Slack DMs). They become one row, `linear+slack`, which keeps the person behind the Linear notification and the issue's status.
- **Channel + thread** is the key for other Slack messages; the newest message in the thread wins.
- **WAITING** is `yes` for a Linear mention, assignment or new comment, a Slack message mentioning you, and any DM. `ask` is a message in a watched channel that doesn't mention you. Everything else is `fyi`: reviews, status changes, activity on your cards.
- **Tracked cards** come from the per-label calls, whatever their assignee or window. An open one (not completed or canceled) is `due` when its last update is at least its level's cadence old (`P2 · quiet 3d, cadence 2d`), and `miss` when it carries no level label (`ask <filer> for it`). Inside its cadence it is no row. Rows sort `yes`, `due`, `miss`, `ask`, `fyi`; a card with a mention stays `yes`.
- For `ask` rows, read the thread and keep only the questions you can answer and nobody has answered yet. Say which you can answer and from what; drop the rest.

Not covered: Slack threads you're in where nobody mentions you, and Slack's search limit of 20 per page (page it).

`scripts/test-inbox.sh` covers capture, merging and the last-run state with synthetic fixtures. Run it after changing the script.
