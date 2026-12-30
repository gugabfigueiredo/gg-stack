# CATS — the spec

One structure, written at authoring time on the card and on the PR body, and
read back later by whoever reviews what shipped.

**Case → Approach → Target → Story.**

The structure names the case being treated and sets explicit expectations for
the work, so that what shipped can be measured and the value delivered can be
tracked.

| # | Section | What it answers |
|---|---|---|
| 1 | **Case** | What was observed, and what it costs while it stands |
| 2 | **Approach** | The mechanism behind it, and what we decided to do |
| 3 | **Target** | The observation that settles whether the Case is answered |
| 4 | **Story** | What the work turned out to be, and what it opens |

Four lines of **TL;DR** sit above the Case, compressing it for whoever is not
going to read the rest. Its headline is what gets lifted verbatim into a
summary, a slide or a review.

## The TL;DR

Four lines above the Case, in the card, the PR body and any review alike — the
same four lines in each, so the card's TL;DR *is* the PR's *is* the review's.
It is **not a fifth section**: it carries nothing of its own, and every line in
it is a compression of something already written below it.

```
**TL;DR** · <origin> — <the claim, <=10 words, in customer terms>
- **Was → now:** <before> → <after>
- **Shipped:** <what, one clause>
- **Readable:** ~<date>
```

Worked, from two real cards:

```
**TL;DR** · internal-engineering — Customer syncs stopped being killed mid-flight.
- **Was → now:** 20.2 kills/day → 0
- **Shipped:** a one-line memory limit raise
- **Readable:** ~2026-10-10
```

```
**TL;DR** · external — An OAuth connect no longer fails the check the provider enforces.
- **Was → now:** rejected before it reached us → the challenge is sent
- **Shipped:** four repos, in a held order
- **Readable:** gated, no date
```

**Write it last.** It is derived from the Case and the Target, never the source
of them. A TL;DR written first becomes a promise the sections are then bent to
match — the same failure as writing the summary before the record.

**The headline is written as it will read once the Target is true. It is not a
claim that it is true yet.** That is what the `Readable:` line is for: an
estimate means not yet, `gated` means there is no date to give. The headline
earns its tense from the line below it, so neither can be quoted without the
other.

**Once someone reads the Target, the reading replaces the estimate** —
`Readable: read 2026-10-12 — 0 over 7.1 days`. From then on the TL;DR is
evidence rather than intent, and `grep '^- \*\*Readable:' ` across the cards and
PR bodies is the promises ledger.

**The headline never covers more than the Target does.** A single-account
result gets a single-account headline. This is the one line most likely to be
lifted out of context — onto a slide, into chat, into someone else's summary —
so it is the one that has to survive being read alone.

**Where the Target is unreachability, `Was → now:` names the failure class, not
a number** — `a verifier could be replayed → cannot be`. Same rule as the
Target itself: do not invent a metric where the point is that a thing is now
impossible.

**`Shipped:` is one clause and it is not a changelog.** "A one-line memory
limit raise" is the right size; the file list is the Approach's job.

## What each section carries

**Case.** State the symptom and what it costs while it stands. Give what was
observed, where, how often, and to whom: the failing account, the error, the
request that keeps returning, the number. Cite the origin — trace id, chat
thread, card id. For a feature, name who wanted it and what not having it
costs. Do not put the mechanism here; investigation is the work, and its result
belongs in Approach. A Case has two possible origins, and both are **linked by
id in both directions**: another card's **Story**, when this work exists
because the earlier work opened it, or a parent card's **Approach**, when this
work is one of the slices that plan named.

**Name where the demand came from — one line, labelled `Origin:`.** Four kinds:

| Origin | Means |
|---|---|
| `external` | A customer, a support thread, a vendor's requirement |
| `internal-product` | Another team asked, or the roadmap did |
| `internal-engineering` | We raised it ourselves — an incident, a risk we saw |
| `mandate` | Compliance, a platform programme, a deadline set elsewhere |

It is one word and it decides how the work is told later. A customer-origin
case and a self-raised case are both legitimate; conflating them at review time
is how self-raised work either gets oversold or disappears. Give the pointer
with it — the thread, the card, the vendor notice.

**Approach.** Give the mechanism behind the symptom, then what we decided to do
about it: what changes, and why there rather than where the symptom surfaced.
Write an overview, not the implementation — the diff is the implementation.
State what was deliberately not done; the Story inherits it.

**The Approach is also what splits the work.** Where it names slices — three
failure modes, detection then repair, a migration then its backfill — each
slice becomes the Case of a child card or of a PR. Name the slices here, so
every child Case traces back to a line in this Approach. A PR whose Case
answers to nothing in the card's Approach is either scope creep or a slice
nobody wrote down.

**Target.** State the observation that settles whether the Case is answered
once the Approach lands. Draw it from the Case's symptom and restate it as
something checkable after deploy. Name the instrument — the query, the
dashboard, the trace, the count — the threshold, and the scope it covers: one
account, one connector, one environment, fleetwide. Give an absence-claim a
window. Never use the test suite as a Target; it is a gate that lets the work
out, not evidence that the Case is answered.

Reviewers judge the PR against its Target, and a card is Done when its Target
reads true. "Should be more reliable" is not a Target. "No `INVALID_SESSION_ID`
on this account's runs for a week, by `<query>`" is.

**Where the Target is unreachability, say that instead of inventing a number.**
Some work removes a failure by construction — a single-use token consumed by
`DELETE ... RETURNING` cannot be replayed, a row read `FOR UPDATE` cannot be
exchanged twice concurrently. Then the Target names **the failure that is now
unreachable and the construct that forecloses it**, and the artefact shows the
second attempt coming back empty. This is not a licence to skip measuring: it
applies when there is no graph to move, never when there is one you did not
check.

**Assume the Target can be read as soon as the work deploys.** Then the
TL;DR's `Readable:` date is the whole estimate and the Target carries no dates.
Add a dates line to the Target only when the reading has to wait — a cooldown,
an absence window, a scheduled run that has not happened yet:

`Lands: ~<date> · Readable: ~<date>`

- `Lands: ~<date>` — when the work is expected to be in production.
- `Readable: ~<date>` — when the instrument is expected to have enough data to
  settle the Case. An absence-claim with a one-week window is not readable the
  day it deploys. It matches the TL;DR's `Readable:`.

**No date is a deadline and neither is a commitment.** They exist so someone
later knows when to come back and look, and so a Target does not sit unread for
a quarter because nobody remembered it was waiting. A date that slips is
information about the estimate, not a failure of the work — move it and say
why. Never treat a missed estimate as something to apologise for or to pad the
next one against; a padded estimate is worse than a wrong one, because it stops
telling you anything.

When the two dates differ, the gap is the point:
work that lands on a Wednesday and needs a week of quiet to prove it is not
reviewable that Friday.

**Story.** Write what the work turned out to be and what it opens: the
development in summary, plus the opportunities it raises. Split honestly —
*proven*, *likely*, *open question*. Write each opening so it can be lifted
verbatim into a new card's Case; where one is worth doing, raise the card and
link it here. A Story may give rise to no Cases, one, several, or an epic. None
of them are owed.

Revise the Story once the Target has been read. It is the only section that
changes after merge.

**This is also where the unanswered remainder of the Case goes.** The part of
the Case still standing is a Story item, named as such — not a failure, and not
a reason to hold the work back.

## Boundaries

| | |
|---|---|
| **Case → Approach** | Explain the mechanism behind the symptom, and fix it at its root rather than where it surfaced |
| **Case → Target** | Restate the Case's symptom as an observation someone can check after deploy |
| **Target → Approach** | Once it lands, the Target validates the Approach |
| **Target → Story** | Carry what the Target left unproven of the Case, plus what it opens |
| **Approach → child Case** | Each slice the Approach names becomes the Case of a child card or a PR |
| **Story → next Case** | Lift it verbatim; link in both directions |

## Cards and PRs carry CATS independently

A card's CATS and a PR's CATS describe different scopes. Do not copy one into
the other, and do not expect them to match.

- **A card is short: about half its PR's length.** Cross-repo asides go in
  chat, not the card.
- **A card states one Case.** Answering it may take several PRs — chained, or
  siblings across repos. Give each PR its own full CATS, scoped to what that PR
  alone ships.
- **Write a PR's Case as the card's symptom narrowed to this slice.** Name the
  card. When PRs are chained, name what the previous PR's Story left — that is
  the local link in the chain.
- **Scope a PR's Approach and Target to that PR's diff.** Do not inherit the
  card's Target: a PR that ships detection states what detection changes, not
  what the eventual repair will change.
- **Show the I/O in a PR's Target.** The card's Target may stay a threshold —
  the PR's carries the artefact it is read off, rendered as it appears, before
  and after, with real values from the account in the Case. That is what lets a
  reviewer who was not in the investigation check the threshold. Put it in
  fenced blocks, labelled **Before** and **After** — the sync report lines, the
  log line, the chat message, the API response, the row count. Where the tests
  assert an exact string, say so and quote the same string, so the reviewer can
  diff prose against assertion. A change with no user-visible output still has
  an artefact: the query and its result, before and after.
- **Write a PR's Story as what is still outstanding on the card**, sibling PRs
  included.

**A single CATS may stand as an umbrella over larger work** — an epic or a
story in agile terms. Write its Case as the demand the whole programme answers,
its Target as the measurement for the programme, and its Story as the Cases it
seeds. Give each child card its own full CATS and link it to the parent.

Judge a PR by whether its own CATS holds, never by whether it closes the card.

## Cardinality

- One Case per card.
- One card, N PRs — each with a full CATS.
- One Story, 0..N Cases.
- One umbrella CATS, N child cards — each with a full CATS.

Story is required on a card at close. On a PR, write it when there is something
real; omit the section rather than pad it.

## Answer a slice, not the whole Case

Two kinds of partial, and both are fine as long as the sections say which:

- **Partial scope** — it answers the Case, but only for one account, one
  connector, one environment, one region. The Target states that scope; the
  rollout is a Story item.
- **Partial answer** — it ships fleetwide but covers part of the Case: one of
  three failure modes, the detection but not the repair, the migration but not
  the backfill. The Approach says what was deliberately left; the Story carries
  the rest.

Either one earns its place. What does not is work with no Target — a slice that
shipped is a case at review time, a slice that shipped without a Target is a
note.

## The chain

A Case is born one of two ways. Cite the parent by id both directions either
way — the link is the chain, and one extra edit is what keeps a quarter of work
navigable.

- **Story → Case**, *forward in time*. The earlier work opened this; nobody
  knew it was coming when that card was written. The new card's Case names the
  parent, and the parent's Story gets the successor's id appended. Followed
  across a quarter it reads as: this was observed → we did that → it moved this
  number → which made this next thing worth doing.
- **Approach → Case**, *downward in scope*. The parent's plan named this slice
  up front. The child card's or PR's Case names the parent and which slice it
  takes; the parent's Approach gets the child's id against that slice. This is
  how an umbrella CATS decomposes, and how one card's several PRs divide the
  work without any of them widening it.

A periodic review (the `weekly-review` skill) reads exactly these links, so
anything not written here has to be reconstructed from traces and merge lists
at review time, badly.

---

**Changed from the previous version of this doc.** Case carries the *symptom*;
the earlier text asked §1 for "the mechanism, not the symptom". That is
reversed on purpose — the mechanism is the product of investigation, so it
belongs in Approach, and a Target drawn from a symptom stays attributable in a
way one drawn from a mechanism does not.
