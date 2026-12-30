---
name: slack
description: Slack mechanics for messaging a colleague. Runs scripts/slack-opener.sh, which reads the participants, their emails, the channel and your last message out of a Slack thread payload and hands them to the shared `comms` opener. Also covers the traps in drafts and scheduled messages. Use before any Slack DM or channel post that addresses a person. What to say, and the cross-platform greeting ledger, is the `comms` skill.
type: skill
---

# slack

The greeting rules and the ledger are the `comms` skill §0, shared with Linear, GitHub and every other platform. This skill only gets Slack's facts out of Slack.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `SLACK_ME` | none | Your own Slack user id, excluded from the participants and used to find your last message. Required with `--thread`; `--me` overrides it. |
| `SLACK_BOT_IDS` | none | Comma-separated Slack ids of bots (e.g. the agent's own posting bot) whose messages are not people. `--bots` overrides it. |
| `COMMS_LEDGER`, `COMMS_PEOPLE` | see `comms` | Passed through to the `comms` opener. |

The script calls the `comms` skill's `scripts/comms-opener.sh` through the sibling path `../../comms/`, so both skills must be installed side by side.

## Open with the script

```bash
read the thread with the Slack connector (read thread / read channel)
<this skill's dir>/scripts/slack-opener.sh --thread last [--tz <their TZ>]
```

A PostToolUse hook (`slack-opener.sh --capture`) saves each read-thread and read-channel reply for the session, so `--thread last` reads it with no copy step. Without the hook (another agent, another connector), pass the payload as a file or `-` for stdin.

It reads the payload (the raw connector envelope or just the transcript, as a file or `-` for stdin) and works out:

- **participants**: everyone who posted, minus you (`--me` / `SLACK_ME`) and the bots in `SLACK_BOT_IDS`. That isn't everyone in the channel, and it isn't whoever you remember being there.
- **their emails**: the ledger key every platform shares. It falls back to the Slack id when the payload doesn't carry one.
- **the channel**: for group greetings, plus its `#name` as the ref.
- **`--last`**: **your** newest message in the thread. Their messages don't reset it.

Then it calls `comms-opener.sh --platform slack`. Anything passed explicitly (`--name`, `--id`, `--channel`, `--last`, `--ref`) wins over the payload. With no thread to read (a DM you're opening), pass `--name` and `--id <email>` by hand.

Two or more participants means the opener addresses the room (`Good morning all —`) and marks the room *and* everyone in it.

`scripts/test-opener.sh` covers the payload parsing. Run it, and the `comms` skill's test, after changing either script.

## Send at

Every message starts as a Slack draft (`comms` §5); send live only on the user's explicit "send it". Before creating it, run the text through the `comms` skill's `scripts/comms-check.sh`.

When the opener prints `send at: <epoch>`, the recipient is in their quiet hours. Still create a draft for review, and tell the user the time, so they schedule it from Slack's send menu instead of sending it. Once the user approves the final text and asks you to post it, use the connector's schedule tool with `post_at` set to that epoch, not the send tool.

## Slack traps

- **Check for a `draft_id` after creating a draft.** A "created" result without a `draft_id` means the draft never saved, usually because an existing draft in that conversation blocks it. Check before saying it landed.
- **Don't schedule a message you may need to amend.** The Slack API can't edit or delete a scheduled message; only the UI can.
