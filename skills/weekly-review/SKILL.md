---
name: weekly-review
description: Build the week's delivery review as two artifacts from one evidence sweep — an in-depth report holding every piece of work delivered, and a demo deck raised from it that shows the cycle's customer-focused features (landed, being built, and POCs) in use, biggest first, each in the capture that shows it best. Reads the previous cycle's memory so projections chain, and saves this cycle's via the `memory-save` skill. Use when the user asks for a weekly review, a delivery summary, or a deck of what shipped.
---

# weekly-review

Review what was **delivered** in a week: what was demanded, what was built,
what it measurably changed, and what that opens up next. The cycles chain —
last review's projections are this review's demands.

The request may name the window (`last week`, `2026-09-21..2026-09-27`) and/or
an audience (`team`, `leadership`, `all-hands`). Default: the seven days ending
today, audience `team`.

## Configuration

Parameters, read from the environment or from a wrapping skill's context:

| Parameter | Default | What |
|---|---|---|
| `WEEKLY_REVIEW_PRODUCT` | `the product` | What the product is called on the artifacts |
| `WEEKLY_REVIEW_AUDIENCES` | `customers, support, sales, onboarding` | Who counts as a customer of the work, external first (§ Mission) |
| `WEEKLY_REVIEW_DECK_AUDIENCE` | the internal teams in `WEEKLY_REVIEW_AUDIENCES`, plus the teams that build on the work | Who the deck is presented to |
| `WEEKLY_REVIEW_ROLES` | `Customer admin, Support, Sales, Onboarding, Engineering` | Roles a slide's who line may name, most external first |

Below, *the product* means `WEEKLY_REVIEW_PRODUCT`, *the audiences*
`WEEKLY_REVIEW_AUDIENCES`, and *the roles* `WEEKLY_REVIEW_ROLES`.

## Mission

**Most of this team's work produces no visible output.** A sync that stops
being killed, a connect that stops being rejected, a credential that stops
being exchanged twice — nobody outside sees any of it happen, and the better
the work, the less there is to see. Surfacing the evidence of that labour is
part of the work, not an afterthought to it.

So the review has two jobs, and they pull in different directions:

- **Hold the whole record**, including what missed, what is in flight, and what
  produced no measurable result. That is the report.
- **Make the delivered part legible to people outside the team**, in terms they
  recognise. That is the deck.

One job cannot be done in one document. Build both.

**The customer is anyone whose use of the product runs through our work** —
every one of the audiences. That covers external customers, who get a broader
and more complete product. It also covers the internal teams that serve them,
whose jobs get less friction when an error explains itself, an account no
longer needs escalating, or an onboarding check takes 90 seconds instead of an
hour. Engineering is the means, not the audience. When it
benefits as well, say so last. The deck is organised by who met the change,
not by what we built.

## The three outputs

Built in this order, each from the one before:

| | For | Holds | Optimised for |
|---|---|---|---|
| **The report** | The team, and whoever runs this review | Everything | Completeness and recall |
| **The deck** | `WEEKLY_REVIEW_DECK_AUDIENCE` | A demo reel selected from the report, by who benefits | Comprehension by someone who wasn't there |
| **The memory file** | The next cycle | Carry-forwards, promises, both URLs | Being read back by a later run |

**Report first, always.** Build the deck first and the report becomes a
transcription of slides — the record ends up shaped by what fit on a slide,
which is exactly backwards. Report first means the deck is a *selection from
known material*, and the selection is auditable.

Report and deck are **separate artifacts with separate URLs**. Neither is a
section of the other.

## 1. Read the last cycle, fix the window, then gather evidence

Start with the `memory-load` skill for `weekly-review` — the most recent cycle's
projections are candidate demands for this one, and its open questions are
things to check whether the week answered. A projection that did not move is
worth a line too.

State the window as explicit dates before you search. Then collect, in this
order — stop as soon as you have enough to judge each candidate:

- **Merged PRs**: `scripts/wr-gather.sh --from <from> --to <to> -C <team repo>`
  takes the team from that repo's CODEOWNERS and prints every PR its members
  merged in the window with its four-line TL;DR, the promises ledger (every `Readable:` line in those bodies) and the card keys to read
  next. Bodies written by the `pr` skill carry CATS — the Case is the demand,
  the Target names the measurement to go and check — so the TL;DRs make the
  merge list a triage list in one pass. Read a `no TL;DR` PR's body in full.
  Treat a TL;DR as a pointer, never as evidence — the whole job of this review
  is to go and read the instrument the `Readable:` line is pointing at.
- **Issue-tracker cards** that moved to Done or a validation-gated equivalent in the
  window. A card alone is not a deliverable; the PR is. A card's Case that
  links a parent card gives you the chain — follow it back, because a case is often
  clearer told from the demand that started it two cards ago.
- **Incident threads** in chat that opened or closed in the window — they
  carry the symptom in the reporter's own words, which is better copy than
  anything you'd write.
- **Measurements**, from the observability stack: metrics for rates and
  counts, logs for error lines, traces for the before/after request. This is the step people skip.
  A claim without a number is not a case.
- **Work sitting in another team's repo** — merged on our side, inert until
  theirs lands. It is invisible by definition and the report is the only place
  it ever shows up.

Do not reconstruct the week from the conversation or from memory alone. Read
the merge list. Work gets reverted, split, and re-scoped, and the record is
what shipped, not what was intended.

## 2. Build the report

One artifact. Dense, navigable, complete. The reader is on the team, so
jargon is fine — framework names, `max_over_time`, `FOR UPDATE`, card ids, raw
queries. No translation pass here; that is the deck's job.

It carries:

- **The week as a strip** — incidents, merges, deploys and card moves on one
  timeline. The shape of the week is itself information: a burst and its fix
  inside the hour reads differently from four PRs landing on one afternoon.
- **Every case in full CATS**, opening with its four-line TL;DR, then Origin
  and both estimates (see `reference/cycle-sections.md`, and the `cats` skill
for the sections themselves). Nothing compressed,
  nothing relabelled. The TL;DR makes a long report skimmable without the
  skimmer having to trust the skim — the sections are right underneath it.
- **The promises ledger** — what the last cycles' Targets projected, when each
  expected to be readable, and what it actually reads now. A table, scannable
  down the column. The ledger is collectable rather than remembered: the PR
  rows are `wr-gather.sh`'s ledger section, and the cards it lists add their
  own `Readable:` lines. Anything whose estimate has
  passed and that you did not read is a row in this table saying so.
- **Everything that did not make the deck**, grouped by *why*: in flight, no
  instrument yet, blocked on another team, measured and disappointing. Dated.
  This is labour that happened and the point of the report is that you can see
  it.
- **Cross-team dependencies** — what of ours is complete and waiting on someone
  else, with the PR ids on both sides.
- **Every measurement with its exact query**, verbatim, so any figure on either
  artifact can be re-run rather than trusted.

**Unflattering material lives here and is not optional.** The report is the
reason the deck is allowed to be selective.

## 3. Apply the bar

The bar decides what is eligible for the deck. Everything else is still in
the report — failing the bar is not failing.

A candidate earns deck space if it has **a clear deliverable** — merged code, a
released tag, a config landed in an environment, a script someone else can run
— and **one of the following three**:

1. **A measured result** — a number, before and after, with the source named
   (trace id, PromQL, dashboard, log query, row count). "Should reduce" is not
   a result. "No recurrence in 6 days" is, if you checked.
2. **A removed failure** — something that was happening is now absent, and you
   can show the series going away. Distinguish this from a measured improvement
   and say which you have.
3. **Proven by construction** — the deliverable makes a class of failure
   *unreachable by design*, so there is no graph to move. A single-use token
   that is consumed by `DELETE … RETURNING` cannot be replayed; a credential
   read `FOR UPDATE` cannot be exchanged twice concurrently. This gate is only
   open when you can **name the failure that is now unreachable and the
   construct that forecloses it**. "The code is cleaner" does not qualify, and
   neither does a convention someone could still break — the point is the
   failure is prevented by construction, not by agreement.

Gate 3 exists because without it, correctness work that prevents an incident
from ever existing scores lower than work that fixes one — which is the exact
incentive this team should not have.

**Work in progress qualifies only when it has already produced a deliverable**
— a merged first phase, a landed migration, a tool now in use. The unfinished
remainder is Story material. An open PR, a branch, or a design still being
argued is not a case however much work went into it.

**Partial counts, in both senses, and must be labelled.**

- *Partial scope* — one account, one connector, one environment, one region.
  Say exactly that. Never let a single-account result read as fleetwide.
- *Partial solution* — it answers one of the demand's three failure modes, or
  ships detection without repair. Say what it does not yet cover.

**A card is not a case; a shipped slice is.** One card often takes several PRs,
chained or parallel. Each can stand as its own case if it cleared the bar alone.
Where several add up to one story, tell it as one case and cite every PR —
judge by what makes the measured result legible, not by where the card boundary
happens to fall.

### The deck is for features

The bar above decides how strong a claim may be. What earns deck space is
**feature work that a customer or an internal team uses**, in one of two states:

- **Landed**: usable now. Examples are a new connect flow, a new destination
  capability, and a tool CS or Solutions now runs.
- **Being built, or a POC**: read it from the Case and Story of the cards and
  PRs handled in the cycle, not only from what merged. A feature whose slices
  are still landing, or a POC that proved its flow, counts when there is
  something real to show, such as a test-org run, a POC flow, or a first phase
  behind a flag. Its chip states the stage.

Bug fixes, toil and internal plumbing are delivered work and stay in the
report in full. On the deck they get one aggregate tile at most. A
week of fixes is not a feature demo, however many there are.

Every feature slide needs a real capture of what the role meets (§4 Demos) and
one chip, stated honestly:

| Chip | Means |
|---|---|
| `measured` | Cleared gate 1 or 2 |
| `one customer` | Measured, single-account scope |
| `not yet read` | Shipped; its `Readable:` date goes next to the chip |
| `proven by tests` | Behaviour pinned in CI; no production reading yet |
| `tooling` | An internal role now runs it; time saved measured on one run |
| `behind flag` | Landed, off by default; nobody outside the team meets it yet |
| `test org` | Proven end to end on a test account, no customer yet |
| `in rollout` | Turned on for some accounts; say how many |
| `POC` | The flow is proven; it is not a product yet |

The chip is the claims discipline made visible. It never upgrades a claim. A
`not yet read` slide says what someone *will* meet, and never that the failure
went away.

## 4. Build the deck from the report

A demo reel for people outside the team, organised by who benefits.
Everything on it is already in the report; nothing on it is new thinking.

An earlier cycle established this shape. A work-led deck ("what we
shipped, with numbers") reads as a status update. A reel that opens each slide
on what a named role now meets reads as a product change. The second is what
other teams can repeat to a customer.

### Rank by feature, biggest first

Group the report's cases under the feature they serve: a parent card, an OKR
line, or a Story that names it. Rank features by how far they moved this cycle
and how many people that reaches. Never rank by the number of PRs. The feature
that moved furthest **leads the deck and may take two or three slides**: the
flow in use, what it unlocks, and the stage it is at with what comes next. A
multi-week feature reaching a usable stage outranks any number of fixes.

### Every slide answers "who met this?"

Under the eyebrow, write one **who line**: the role, then the friction that was
removed. Examples: `Customer admin · reconnects without opening a ticket`, and
`Support · reads the cause off the run, no escalation`. Use the roles, and
name the most external role that actually met it. If you cannot name a role, the slide is a
report line.

### Say it through one of four lenses

The audience does not care about the mechanism and should not have to. Every
headline claim lands in one of these, and if it lands in none of them it is a
report line, not a slide:

1. **Customer experience of the product** — what someone could not do, and can
   now. A connect that failed, data that arrived stale, a page that was dark.
2. **System efficacy** — the product doing its actual job: syncs completing,
   records delivered, backlogs draining.
3. **Operability** — what lets us work better and give better feedback about
   the services we run. Three distinct claims live here: we can *see* what is
   happening, we can *recover* without heroics, and we can *tell* people what
   is going on. Error text a support agent can act on belongs here, and so does
   an alert that finally fires.
4. **Cross-team integration** — work that unblocks another engineering team, or
   that depends on them. Name the dependency in both directions.

Lens 3 is the one that gets scattered into footnotes. Observability,
alerting, honest error messages and recovery signals usually add up to a real
case across a cycle even when no single PR does — group them and tell it as
one.

### Only what is new this delivery

A case already told on an earlier deck stays off this one, however well it
reads — a follow-up PR on last month's story is a report line, not a slide.
Check the previous cycles' memory files for the case before giving it space.
The deck is the week's news; a rehash spends the audience's attention on
something they have already seen.

**A feature that reached a new stage is news, not a rehash.** Test org, then
connectable in the product, then first customer, then rollout: each step is a
fresh slide, even when an earlier deck showed an earlier stage.

A follow-up can reach a role the earlier slide did not, such as more integrations
getting the same error copy. In that case, flag it to the user as a possible
rehash before building the slide, and let them decide. Don't silently drop it
or silently include it.

### One slide per case (the lead feature may take more)

The headline carries the benefit; the slide carries just enough to prove it.
Nothing is lost — the full CATS lives in the report.

- **The headline is the claim, stated as the benefit** — what someone can now
  see, do or rely on. Lift it from the card's TL;DR; change it only to narrow it.
- **The body is the evidence, as numbers or as a demo** — never prose. For a
  plain before/after, two columns: one big figure each, a one-line caption,
  fine print for the mechanism.
- **When the case has a demo, the demo *is* the slide.** Put the headline on
  it and drop the separate Before/After — the before and after are the
  demo's two states.
- **A case with a projection gets one more slide**, split: *what we can see
  now* (measured figures, numbers we did not have before) on the left, *goals*
  on the right with a `projection` chip. Lead with the strongest measured
  number, not with the gap ("2 of 19 integrations report volume" goes in fine print).

- **Pipeline completeness goes on one tiles slide.** This covers new fields,
  new destinations, API version bumps that prevent a break, and a delivered
  backlog. Each is real and none needs a demo. Each tile is a big number or
  name, a one-line caption saying what the customer's pipeline now carries,
  and a chip plus PR id. Six tiles at most.

Shape: cover → demo slides by who benefits (customer-facing first, then the
internal audiences in order) → the tiles slide → close. Six to eight slides. The cover subtitle
states the definition of customer in one line. The cover's stats strip names
only figures from slides on the deck; when a slide is dropped, drop its stat
too.

Order the cases as a story the audience can follow: the thing someone can see
first, then what it unlocks. Where a demo and its claim slide pair up, **show
first, then explain** — the demo, then the slide stating what it means and what
comes next.

### Every slide cites its report section

Fine print on each slide names the section of the report it came from. That is
what keeps a highlight reel from decaying into spin across cycles — the
selection stays checkable, and "what didn't make the cut" has an answer that is
a link rather than a conversation.

### Demos

A demo earns its own slide. A published page usually cannot reach internal
services — no network to them, a content security policy blocks it — so **live means real captured data,
replayed interactively**, which for under-the-hood work is the honest demo
anyway. Every demo slide **leads with a real capture** of the feature in use.
For a fix to something a customer hit, that is a before/after on the real error.

**Pick the showcase that shows the feature best, the way it is meant to be
used.** The shapes below are options, not a checklist. Sometimes a before/after
pair is enough. A flow a person clicks through in the product is not a
before/after; it needs the flow itself. A terminal is the right showcase when
the terminal is how the feature is meant to be used.

- **A recording of the flow**: a GIF of the real flow in the product, recorded
  against staging or a test account (for example with a browser-automation GIF
  recorder). Frame before the first click and after the last screen. This is
  the showcase for a connect flow, a new setting, or a form.
- **A captured agentic cycle**: the agent doing the task, replayed step by
  step from the real transcript. Use it when an agent run is how the
  work is done, such as a triage or a diagnosis.

- **A real before/after pair**: the actual error the customer got, next to the
  response that works now. Use the verbatim text from the window, for example
  the toast that read `undefined` and now names the cause and links the fix.
  For an internal team's tool whose intended use is the terminal, show a
  before/after terminal: the hour of manual steps, then the one command.
- **An interactive chart** — real buckets, with the thing that changed as a
  control the viewer can toggle: the old limit line, the deploy marker, the
  time range.
- **A stepped mechanism** — two actors contending for one resource, run with
  and without the lock, advanced by a button. For a lock or a single-use token,
  the animation *is* the proof, and it pairs with gate 3.
- **A property you can try** — call the thing twice in-slide and watch the
  second call return nothing.
- **Two views of the same data** — when the claim is "we can now see X", draw
  the data once and let a toggle switch between what the old view showed and
  what the new one shows. The old view should be literally derivable from the
  drawing: a status page as the last dot of each row of a swimlane, one row per
  anonymous customer, one dot per run. Add a time scrubber (one button per day,
  keys 1–7) when the point is that a snapshot shows something different
  depending on when you look.

The demo is the slide the audience remembers — spend the effort there. Give
every control a keyboard shortcut and a one-line hint underneath, and write the
legend note so it updates with the state (counts for the selected day or view).

Before publishing, run `scripts/deck-check.sh <deck.html> --shots <dir>`. It
fails on the mechanics below, on a deck outside six to eight slides and on a
slide with no report cite, and renders every slide plus each demo's after state
headless (`--state '<js>'` adds one, e.g. a chart toggle). Open every PNG it
prints: a blank chart, a headline wrapping into the footer or a two-line hint is
invisible from the source.

Mechanics that broke before, and that the check enforces:

- `.slide[hidden]{display:none}` is required, because `.slide{display:flex}`
  overrides `hidden` and headless renders every slide at once. The same goes
  for SVG: toggle it with a CSS class, because `hidden` on an SVG element does
  not hide it.
- Use one generic before/after control. Put `.demo` on the slide and
  `data-ba="b|a"` on the buttons. Elements carrying `data-b`/`data-a` get
  their innerHTML swapped, and `.only-b`/`.only-a` decide visibility via
  `.demo:not(.after) .only-a,.demo.after .only-b{display:none}`. Never
  `display:revert`, because it drops grid and flex layouts.
- Expose every state setter on `window` (`window.setBA`). A local function
  with the same name shadows it, and the headless swap then silently does
  nothing. End the script with a standalone `go(1);` line: that is the call
  the check swaps for each state.

**Prepare the live half.** When the case is visible in the product
(error copy, a status page), write a query that finds the accounts showing it
now, grouped by source and error type. Hand it over as a file for the user to
run. Never print account ids or slugs in the conversation or on the deck.

**A demo shows a real artefact: a real log line, a real response, real numbers
from the window.** Never a mock-up of something that did not happen. A
synthetic demo is worse than no demo, because it is the one thing on the deck
that looks like proof.

### Names

**Names come off the report and the deck by default, and you find them
yourself.** There is no list to check against, and a script can't tell a name
from a word.

1. Run `scripts/deck-text.py <page.html>`. It prints every line of text in the
   page, also from notes, links and scripts, and a `LOOK` line for each picture
   and drawing.
2. Read every line and look at every `LOOK`: open the picture's file; for a
   drawing (`<svg>`, `<canvas>`) open the screenshot of its slide that
   `deck-check.sh --shots` made, or one of the report in the same browser. Look for people, companies, brands
   and products, and for what stands for one: an account slug, an id, an email,
   a domain, a handle. Ordinary words can be names (`Patch`, `Notion`); ask what
   the word does in the sentence. What you know from the evidence counts too.
3. Replace each: `a customer`, `Support`, `the CRM`; in captured output
   `‹account›`, `‹id›`. In a picture: capture it again without the name, or
   cover it and save a new file. An email, a handle or a link that holds a
   name goes; don't invent one in its place. Keep the product and a connector named in the
   slide's headline. Not sure: replace it.
4. Delete the old screenshots and the pictures you replaced: they still show
   the names. Run the
   script again on the result, make new screenshots, and have a reader with a clean context
   do steps 1 and 2 on it and report its own counts of lines read and `LOOK`s
   looked at. Hand over the page, new screenshots and these steps, never the names you found.
   Something new: replace it and repeat, each time with a new reader.
5. Tell the user how sure you are, with the counts behind it:

```
Names: <high | medium | low> certainty. Read <n of n> lines, <n of n> pictures and drawings, <n> readings; the last found <n>.
Replaced: <n> (<kinds, never the names>). Kept: <each name, and why>. Not read: <what, or nothing>.
```

| Certainty | When |
|---|---|
| high | The last reader had a clean context, reported reading every line and looking at every `LOOK`, and found nothing new |
| medium | Everything was read, but by one reader only, or the last reading still found something |
| low | Something wasn't read: a picture, a drawing, a recording, an embedded page |

High is not a promise. On low or medium, say what would raise it, and leave
publishing to the user.

### Deck craft

One point per slide, carrying its own evidence. If a slide needs a second
paragraph to land, the point is too big — cut it, don't expand it. Readable at
projector distance, keyboard navigation between slides.

- Numbers over sentences. A figure with a three-word caption beats a clause
  explaining it; "Once X, then Y" chains belong in the report.
- An eyebrow line carries the source, the lens and the origin, so the headline
  does not have to.
- The close is a ledger with one row per slide, in deck order. Each row reads:
  who (the role), then what they ran into, then the slide's reading-status
  chip, then what they meet now. Work still in review may appear only here,
  labelled `in review`.

## 5. Claims discipline

- **Translate the frame, never the strength.** Relabelling a metric by what the
  customer felt is required; widening what it covers is not. `outages of checkout`
  for `checkout-service panics` is a translation. "customers saw no
  errors" when you measured one service's panics is a different, false claim.
- Match the strength of the claim to the strength of the evidence. When the
  evidence covers one account, the claim covers one account.
- Distinguish *fixed* from *not recurred since*. Six quiet days after a weekly
  failure is not proof.
- **Infrastructure numbers are never the result.** Memory headroom, lines of
  code, PR counts and repo counts describe the work, not what it did. If the
  only number you have is one of those, the case belongs in the report.
- Carry the human-side figure from Before through to the close — the records
  that were stranded, the connects that failed — and keep its wording exact. If
  a backlog was unblocked but never re-read, it was *unblocked*, not
  *delivered*.
- Attribute cause to a mechanism, never to a person or a team.
- Cite the artefact for anything checkable: trace id, PR number, card id, query.

## 6. Publish, then record the cycle

First take the names off both, and tell the user how sure you are (§ Names).

Publish the report and the deck as **two artifacts**. Save a local copy of each
next to the work and confirm the location is gitignored — the published
artifact is the only copy otherwise, and an untracked local file has no git
history to recover from.

Then save the cycle with the `memory-save` skill — type `project`, slug
`weekly-review-<from>-to-<to>`. That skill owns the directory, the filename
convention and the index entry; this one owns the contents. The memory file is
**not** a second copy of the report — it is what the next run needs to read:

- the window, **both artifact URLs**, and both local paths;
- the carry-forward table: each projection, the cycle that made it, when it is
  expected to be readable, and its verdict now;
- one short block per case: the demand, the deliverable with its PR/card ids,
  the measured result **with its scope**, and the Story's three buckets;
- a pointer to the report for everything else, rather than duplicating it;
- `[[weekly-review-<previous window>]]` linking back, and a line naming which
  of the previous cycle's projections this week actually moved;
- any correction made to a previous cycle's claim, with "don't reintroduce
  this" stated plainly.

Keep the measurements and the projections verbatim — they are the part a later
cycle needs to quote, and a paraphrase of a number is how a single-account
result becomes a fleetwide one.

## Don't

- Don't let the deck be the only artifact. The report is where the week is
  actually recorded, and it is built first.
- Don't put on the deck anything that is not in the report.
- Don't give deck space to work you cannot measure, show absent or prove by
  construction, unless it is a shipped behaviour that a named role meets, has
  a real capture, and carries an honest chip (§3). Everything else goes in
  the report.
- Don't lead a slide with the mechanism. Lead with what the role meets now;
  the mechanism goes in the fine print.
- Don't widen a claim to fill a slide. A thin forward line is honest; an
  invented one is the thing that gets quoted back at you a quarter later.
- Don't present a date as a commitment. Estimates are navigation aids for a
  later cycle, and a missed one is information, not a failure.
- Don't name a person as a cause. Mechanisms break, people report them.
- Don't put customer PII on either artifact (§ Names) — an account is `a
  customer` or its connector name. A real account name only where it is already public in the
  incident channel and the point genuinely needs it.
- Call the product by `WEEKLY_REVIEW_PRODUCT`; name a specific feature only
  when the slide is about it.
