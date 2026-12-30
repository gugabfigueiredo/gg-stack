---
name: cats
description: How to write a card or PR body in CATS — Case, Approach, Target, Story, opened by a four-line TL;DR. One structure shared by the issue-tracker card, the PR description, the local plan and the periodic delivery review, so the history chains instead of being reconstructed. Use before writing or rewriting a card body, a PR description or a plan, or when asked what CATS is or how a body should be shaped.
---

# cats

**Case → Approach → Target → Story**, opened by a four-line TL;DR. Cards, PR
bodies, plans and reviews share this one structure, so each can be read back
against the others.

**The spec is `reference/cats.md`. Read it before writing a body**; the shape
below is only the skeleton. Never write from a remembered copy.

## The shape

```
**TL;DR** · <external | internal-product | internal-engineering | mandate> — <the claim, <=10 words, in customer terms>
- **Was → now:** <before> → <after>
- **Shipped:** <what, one clause>
- **Readable:** ~<date>

## Case
<the symptom and what it costs while it stands — observed where, how often, to whom>

Origin: <external | internal-product | internal-engineering | mandate> — <thread, card or notice>

## Approach
<the mechanism, what we decided to do, and why there; the slices, if it splits>

## Target
<the observation that settles it: instrument, threshold, scope — drawn from the Case, never from CI>

Lands: ~<date> · Readable: ~<date>     (only when the reading waits after deploy)

## Story
<what it turned out to be and what it opens — proven / likely / open question>
```

### The TL;DR

- **Write it last**, from the Case and the Target. Written first, it becomes a promise the sections get bent to match.
- **The headline reads as it will once the Target is true.** `Readable:` says it isn't yet: an estimate means not yet, `gated` means no date exists. A reading replaces the estimate.
- **It never covers more than the Target does.** It is the line quoted alone, so it has to survive alone, verbatim, on a slide.
- **Labelled lines, never a packed one-liner.** Density that needs the slot order to parse isn't short, it's encrypted.
- When the Target is unreachability, `Was → now:` names the failure class: `a verifier could be replayed → cannot be`.

### The Readable date

It follows from what the Target measures, never a default week.

- **One-shot** (a single run returns X): readable the day it deploys. Read it then.
- **Absence** (no failure for N days): size N so the old failure rate would have shown 2–3 occurrences. If none came, say the fix wasn't exercised, not that it worked.

## Check

```bash
scripts/cats-check.sh [--body-file <path>]    (default: the body on stdin)
```

Checks the shape, not the claim: the TL;DR headline (origin, a claim of at most
10 words) and its three lines in order; Case, Approach and Target in order;
an `Origin:` matching the headline; when the Target has a `Lands: · Readable:`
line, its format and a Readable matching the TL;DR's; no template placeholder left. Every miss prints on its
own line; exit 1 when any. Tests: `scripts/test-cats-check.sh`.

The `branch` skill writes card bodies against this spec, the `pr` skill writes
PR bodies and verifies them against the diff, and `weekly-review` reads both
back.
