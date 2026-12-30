# CATS in the review

The cards and PR bodies the review reads are written in CATS. The spec — the
TL;DR, what each section carries, `Origin:`, the two date estimates, the chain —
is the `cats` skill (`reference/cats.md` in it). Read it there; this file holds
only how the review reads CATS back.

## Sections → report parts

| # | Section | What it answers | In the review report |
|---|---|---|---|
| 1 | **Case** | What was observed, and what it costs while it stands | Cause / Demand |
| 2 | **Approach** | The mechanism behind it, and what we decided to do | Fix / Deliverable |
| 3 | **Target** | The observation that settles whether the Case is answered | Delivered |
| 4 | **Story** | What the work turned out to be, and what it opens | Implications / Projection |

Each case in the report keeps all four, opened by its TL;DR, with `Origin:` and
both estimates. Nothing compressed, nothing relabelled.

## The TL;DR on the deck

The four TL;DR lines are the same in the card, the PR body and the review, so
the card's TL;DR *is* the PR's *is* the review's.

- **The headline lifts onto a deck slide verbatim.** Change it only to narrow
  it — never to widen it. It never covers more than the Target does, so a
  single-account result keeps a single-account headline on the slide.
- **It was written last, from the sections below it** — the same discipline as
  building the report before the deck. A headline that reads stronger than its
  Target is a claim the review has to correct, not repeat.
- **Its tense comes from `Readable:`.** An estimate means not yet read; the
  slide carries the `not yet read` chip with that date. `gated` means there is
  no date to give.

## The promises ledger

Once someone reads a Target, the reading replaces the estimate —
`Readable: read 2026-10-12 — 0 over 7.1 days`. So

```
grep -rn '^- \*\*Readable:' <cards and PR bodies for the cycle>
```

is the list of everything that promised a reading. In the report it becomes a
table: each projection, the cycle that made it, when it was expected to be
readable, and what it reads now. An estimate that has passed unread is a row
saying so — a missed date is information about the estimate, never a failure.

## The chain

The review follows the links CATS writes by id: a Case born from an earlier
Story (forward in time), or from a parent's Approach (downward in scope).
Last cycle's Story projections are candidate Cases for this one. Anything not
written as a link has to be reconstructed from traces and merge lists at
review time, badly — so a case is often clearer told from the demand that
started it two cards ago.
