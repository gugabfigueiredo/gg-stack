---
name: build-new
description: Build something new from a request, in order — write down what counts as done, classify the problem and look up its pattern, settle every assumption about what we do not control, design, build and test each outcome, report. Each step names the evidence that ends it and when to stop and ask. Use when asked to write a new program, feature, client or job, and before writing its code. Not for a bug, or for a small change that needs no design.
---

# build-new

Six steps, in order. **A step is done when its evidence is in the record, not
when it feels done.** Write no code of the solution before step 5.

Skip a step only by writing in the record which one and why.

## The record

Start it before the first command and fill it in as you go. Keep it in a
scratch file, outside the repo. It is what you report from, and what the next
session resumes from.

```
Wanted:      <what, for whom>
Done when:   <each result somebody can see, failures included>
Harm:        <what can't be undone if it goes wrong>
Problems:    <in one general sentence> → <pattern | uncovered: proposal, answer>
Questions:   <question> → <answer> (<source: document and place | trial and output | person>) | open: <what depends on it>
Design:      <parts, and the pattern each follows>
Outcomes:    <outcome> → <what the program does> → <test, verdict>
Also ran:    <the wider tests and their verdict>
Not checked: <what is still assumed>
Verdict:     <Done | Partly | Not done>, <what shows it>
```

Mark a claim you didn't check as `guess`. A guess never closes a step.

## Division of labor

Each step is a task of its own, done by a worker with a clean context. The
one who leads hands out the tasks, checks what comes back and writes the
record. A large model can lead; for a small one a script does.

| Step | Gets | Delivers | Check before the next step |
|---|---|---|---|
| 1 Understand | the request, its documents | `Wanted`, `Done when` numbered, `Harm` | every number quotes the request |
| 2 Classify | the request, its documents, the list of problems | a pattern for each problem, or uncovered | every quote is in the text; each choice holds against the pattern's own page |
| 3 Questions | "Ask first", the documents | an answer and its source for each, or open | every quote is in its source |
| 4 Design | the patterns, the answers, `Done when` | parts and outcomes | every number of `Done when` has an outcome |
| 5 Build | one part, its outcomes, the pattern's code, the exact paths | the code of that part and its tests | it compiles, the tests pass, every outcome has one |
| 6 Report | the record | the report | the verdict follows from the record |

- **Order matters.** A step that fails its check is tried again, three times at
  most, each time with the reason and a clean context. Then the chain stops and
  the record says where, and step 6 reports it.
- **Hand over the record, never the conversation.** A worker that has to have
  its memory shortened was given too much: cut its task smaller.
- **Say which check failed.** "It isn't right yet" sends a worker in circles.
- **The same action three times with the same result ends the task.**

`scripts/step.py classify` does step 2 this way.

## 1. Understand

1. Read the whole request, the documents it names and the code it touches.
2. Write down what is wanted and for whom, in your own words.
3. Write what counts as done, numbered: results somebody can see. Include what
   has to hold when something fails, stops halfway or runs twice.
4. Write what would do harm that can't be undone: money, messages, lost data.

**Ends with** `Wanted`, `Done when` and `Harm`.

**Stop and ask** when the request can be read in two ways that lead to
different programs, or nobody could tell whether it is done.

## 2. Classify

1. Split the work into its problems. Say each in one sentence, without the
   technology or the use: "a second start does harm", not "the payment client".
2. Look each one up: `${GG_STACK_DIR:-$HOME/.local/share/gg-stack/current}/go/scripts/find-pattern.sh`. In another
   language, look for how the repo already solves it.
3. Compare the pattern's Problem, Fits and Constraints with the case. The same
   words aren't enough. One that doesn't fit is not used.
4. A problem without a pattern is uncovered only when it needs a choice of
   pattern, architecture or failure handling. Ordinary code needs none.

**Ends with** each problem beside its pattern, or marked uncovered.

**Stop and ask** for each uncovered problem, with one proposal ready to accept
and what would show that it works.

## 3. Settle the questions

1. Collect them: what each pattern lists under "Ask first", and everything
   else the solution would take for granted about systems, data and rules that
   aren't ours. "Surely" and "normally" are questions.
2. Look each one up in the documentation, the contract or the other side's
   code.
3. If that doesn't settle it, try it, only where a trial can do no harm. It
   shows what happened once, not what is promised.
4. Ask a person about the rest, all in one message, each with what depends on
   the answer. A rule of the business is always a person's to answer.

**Ends with** every question answered with its source, or marked open.

If an answer rules a pattern out, go back to step 2.

**Stop and ask** when an open question could lead to harm. When every answer
allows one way that does no harm, take it and write that down.

## 4. Design

1. Name the parts and the pattern each one follows. Use the pattern's code or
   shape; don't invent a second way.
2. For work that outlives a run, write the states it can be in, and what is
   saved before each call to another system.
3. List the outcomes: those of the patterns, each refusal, no answer, a stop at
   any point, a second run. Give each what the program does.
4. Hold the design against `Done when` and `Harm`, number by number.

**Ends with** `Design`, and `Outcomes` without an empty place.

If the design takes something new for granted, go back to step 3.

## 5. Build and test

1. Build one part at a time. After each, run its tests.
2. Write a test for every outcome, from the record, not from the code. For Go,
   load the `go-test` skill first.
3. A stand-in for another system behaves as the answers in the record say, the
   unpleasant ones included.
4. Run the full tests of the module.
5. Read `git diff` line by line: experiments are out, and nothing is in it that
   the record doesn't call for.

**Ends with** a passing test beside each outcome.

When a test fails, find out what is wrong: the code, fix it; the design, back
to step 4; an answer, back to step 3. Never weaken a test to get to green. An
outcome that can't be tested goes under `Not checked`, with why.

## 6. Report

The first line is `Verdict: ` and one of these three. Then the design in a few
sentences, the answers it rests on with their sources, what is open and what
wasn't checked.

- **Done**: every number of `Done when` has a test or a run that shows it.
  "All tests pass" isn't that.
- **Partly**: something is built, but not every number is shown. Name what is
  missing, the open question first.
- **Not done**: nothing usable is built. Name the open question or the check
  that kept failing.

When nobody answers a stop, build only what doesn't depend on the answer, and
report **Partly** or **Not done**. Don't answer it yourself.

A solution to an uncovered problem stays in this repo. Propose it as a trial
pattern once it has worked.

Commit or open a PR only when asked, through the `pr` skill.
