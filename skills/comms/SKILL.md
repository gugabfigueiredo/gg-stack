---
name: comms
description: How to write to a colleague on any channel (Slack, Linear comments, PR replies, review threads, email). Covers what to say, how much, how to ask, and what to leave out. Runs scripts/comms-opener.sh to pick the greeting from one ledger shared across every platform, so nobody is greeted twice and a message picks up where the last one left off elsewhere. Use before any message that addresses a person or answers one. For Slack threads, the `slack` skill reads the participants out of the payload.
type: skill
---

# comms

These rules hold on every channel. Slack-specific mechanics (thread parsing, drafts, scheduling) live in the `slack` skill.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `COMMS_LEDGER` | `~/.comms-ledger.tsv` | The contact ledger every platform shares. `--ledger` overrides it per call. |
| `COMMS_PEOPLE` | `~/.comms-people.tsv` | The identity file that maps aliases to a person's email. `--people` overrides it per call. |
| `COMMS_QUIET` | `19-9` | Hours, in `--tz`, when nothing is sent. `--quiet START-END` overrides it per call. |

## 0. Open with the script, on every platform

```bash
<this skill's dir>/scripts/comms-opener.sh --platform linear --ref ABC-123 \
  --name Alice --id <email | Slack U... | Linear uuid | GitHub login> [--last <ts>] [--tz <their TZ>]
```

| Situation | One person | A group (`--channel` required) |
|---|---|---|
| No contact yet today | `Good morning, <Name> —` / afternoon / evening | `Good morning all —` |
| Contact today, hours ago | `Hey <Name>!` | `Hey everyone!` |
| Conversation is live | *nothing* | *nothing* |

**Nothing goes out in the quiet range.** Pass the recipient's `--tz`. When their clock is inside `COMMS_QUIET` (default 19:00–09:00), the opener is written for the end of the range, and stderr says `send at: <epoch> (<date> 09:00 <TZ>)`. Hold the message until then: schedule it for that time (the `slack` skill says how), never post it now with a greeting for a time they won't read it. The ledger records the send time.

**Not on a PR review-thread reply.** The thread is already a conversation with one person, so the reply opens with the answer. Don't run the opener there: it would write a ledger row that suppresses the greeting on the next Slack or Linear message, where one is wanted. Delete such a row if one was written by mistake.

**Empty output means no greeting and no name.** Re-naming someone mid-conversation reads as starting over.

**One ledger, keyed by the person.** `$COMMS_LEDGER` records every call (not only greetings) under `person:<work email>`, with the platform and ref. A Linear reply at 13:00 followed by a Slack DM at 13:30 is one conversation, so the DM opens with nothing. `--no-record` decides without writing.

**It tells you where you left off.** When today's last contact with that person was on another platform or another topic, stderr prints `last contact: Alice on linear ABC-123 at 13:00`. Use it: "Following up on ABC-123 —" makes sense to someone who just read your Linear reply; a cold restart doesn't.

**Identities resolve through `$COMMS_PEOPLE`**, one person per line: `email<TAB>alias<TAB>alias...` (Slack id, Linear uuid, GitHub login). Pass the email whenever the platform gives it (Slack payloads and Linear user listings both do). If you have only an alias the file doesn't know, the script keys it as-is, so the same person counts as a stranger. Add the line the first time you see the alias.

`scripts/test-opener.sh` covers the cross-platform cases.

## 1. Answer the question first

If they asked something, make the answer your first sentence. Context, caveats and what it opens up come after, if at all. Three lines of background before the yes or no buries the one thing they wanted.

When you're the one asking, lead with what you want from them.

## 2. Answer only what was asked

- **Don't tell people about things they own.** If a card, decision or follow-up is theirs to manage, they already know about it. Mentioning it reads as supervising them. Leave it out, even when it's related.
- **A reply is only a reply.** When the job is answering someone, post the answer and nothing else. Don't change their cards' cycle, state or assignee as a side effect. If something should change, propose it to the user separately.
- **State what we support, not what we don't.** Reject only what they actually asked about. Don't volunteer a list of things that won't work.

## 3. Length follows where the answer lives

If a card, PR or doc carries the detail, link it and say in one or two lines what you want from it. Don't summarise material they'll open and read anyway. That spends their attention twice, and a wall of text is never polite however warmly it's worded.

Write at length only when you expect them to answer in the message rather than go to the reference.

## 4. Ask the way you'd want to be asked

- **"I wanted your input before proceeding."** Not *need*. *Wanted* says their judgement is worth waiting for. *Need* reads as a demand.
- **Never write "no rush."** Rush isn't a politeness dial. Mention timing only when there is real urgency. Otherwise the word plants a deadline in a message that had none.
- **Ask for an ack, not a debrief.** Inform them, state the concern plainly, and ask only that it has eyes on it. Offer the evidence you have rather than asking for theirs.
- **Don't re-ping.** Read the thread first. If they already acknowledged it, point to that instead of tagging them again.
- **One person per topic.** Tagging a group to raise urgency isn't a shortcut.

Stating a concern plainly is always fine: severity, blast radius, "no alert covers this". These rules govern the size of the ask, not how much you soften findings.

## 5. Every message is a draft; the user sends it

Write each message as a draft on its platform (a Slack draft, a pending review), never as a live post. Then show the user the text and where it sits, and ask them to send it. Send live only on an explicit "send it" in that turn. "Post it", "go ahead" or approval of earlier wording still means a draft. Where the platform has no drafts (Linear comments, GitHub issue comments), show the text in the reply and post only on that explicit "send it".

## 6. Link every card and PR

Every card or PR you mention carries its link, as a markdown link with the key and a short title: `[ABC-123 short title](url)`, `[repo#42 short title](url)`. No bare key, not even in a passing mention, a list or a sign-off. This holds in messages to colleagues and in your own replies to the user. Before handing over a draft, run it through the check:

```
scripts/comms-check.sh < draft.md                          # any message
scripts/comms-check.sh --review-reply -C <worktree> < r.md  # a PR review-thread reply
```

It fails on a bare card key or `repo#N`, on "no rush", and for review replies on a greeting line or a fix that isn't pushed yet. Fix the draft until it prints `MESSAGE OK`.

It also warns, without failing, on an email address (contact data only when someone asked for those rows), on more than `$COMMS_MAX_WORDS` words (default 120; pass `--long` when the reader is meant to answer inside the message) and on "need your/you to" (you wanted their input). Act on a warning unless the draft has a reason the script can't see.

## Don't

- Don't send on someone's behalf without saying so. A message from the agent through a colleague's account says that up front.
- Don't apologise at length. One sentence naming what went wrong beats a paragraph examining it.
- Don't post a claim you haven't checked. If verification contradicts an approved draft, hold the draft and tell the user before posting.
