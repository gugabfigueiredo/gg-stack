---
name: build-new
description: Build something new from a request, in order — write down what counts as done, classify the problem and look up its pattern, settle every assumption about what we do not control, design, build and test each outcome, report. Each step names the evidence that ends it and when to stop and ask. Use when asked to write a new program, feature, client or job, and before writing its code. Not for a bug, or for a small change that needs no design.
---

# build-new

Six steps, in order. A step is done when its evidence is in the record, not when it feels done.

Open the record first: scratch file, outside repo. The report and the next session work from it.

## Division of labor
Each step: own task, worker with clean context. Who leads hands out, checks, writes the record. Small model: a script leads.

| Step | Gets | Delivers | Check before next step |
|---|---|---|---|
| 1 | request, its documents | Wanted, Done when numbered, Harm | every number quotes the request |
| 2 | request, documents, list of problems | pattern per problem, or uncovered | quotes are in the text; choice holds against the pattern's own page |
| 3 | "Ask first", documents | answer + source each, or open | quotes are in their source |
| 4 | patterns, answers, Done when | parts, outcomes | every Done when number has an outcome |
| 5 | one part, its outcomes, pattern's code, exact paths | code + tests of that part | compiles, tests pass, one per outcome |
| 6 | record | report | verdict follows from record |

- Check fails: again with the reason, clean context, 3 times at most. Then stop the chain, record where, go to step 6.
- Hand over the record, never the conversation. Worker's memory had to be shortened: task too big, cut it smaller.
- Say which check failed, never "it isn't right yet".
- Same action 3 times, same result: end the task.
- Step 2 by script: `scripts/step.py classify`.

## 1 Understand
1. Read whole request, documents it names, code it touches.
2. Write what is wanted, for whom, in own words.
3. Write what counts as done, numbered: results somebody can see, also on failure, stop halfway, second run.
4. Write harm that can't be undone: money, messages, lost data.
- Record: Wanted, Done when, Harm.
- STOP, ASK if two readings lead to different programs, or nobody could tell it is done.

## 2 Classify
1. Split into problems. One sentence each, without technology or use: "a second start does harm", not "the payment client".
2. Look each up: `${GG_STACK_DIR:-$HOME/.local/share/gg-stack/current}/go/scripts/find-pattern.sh`. Other language: how the repo already solves it.
3. Compare pattern's Problem, Fits, Constraints with the case; same words aren't enough. Doesn't fit: don't use it.
4. No pattern: uncovered only if it needs a choice of pattern, architecture or failure handling. Ordinary code needs none.
- Record: each problem + pattern or uncovered.
- STOP, ASK per uncovered problem: one proposal + what would show it works.

## 3 Settle the questions
1. Collect: each pattern's "Ask first" + all else taken for granted about systems, data, rules not ours. "Surely", "normally" are questions.
2. Look up: documentation, contract, other side's code.
3. Not settled: try it, only where a trial can do no harm. Shows what happened once, not what is promised.
4. Rest: ask a person, one message, each with what depends on it. Business rules: always a person.
5. Answer rules a pattern out: back to step 2.
- Record: each question + answer + source, or open.
- STOP, ASK if an open question could lead to harm. One way does no harm under every answer: take it, record it.

## 4 Design
1. Name parts + pattern each follows. Use its code or shape, no second way.
2. Work that outlives a run: states it can be in, what is saved before each call to another system.
3. List outcomes: the patterns', each refusal, no answer, stop at any point, second run. Each: what the program does.
4. Hold against Done when and Harm, number by number.
5. Takes something new for granted: back to step 3.
- Record: Design, Outcomes, no empty place.

## 5 Build and test
1. One part at a time, run its tests after each.
2. One test per outcome, from the record, not from the code. Go: load go-test.
3. Stand-in for another system behaves as the recorded answers say, unpleasant ones included.
4. Full module tests.
5. Test fails, what is wrong? Code: fix it. Design: back to step 4. Answer: back to step 3.
6. git diff line by line: experiments out, nothing the record doesn't call for.
- Record: passing test per outcome. Can't be tested: Not checked + why.

## 6 Report
1. First line, `Verdict: ` + one of: Done (each Done when number has a test or run showing it; "all tests pass" isn't that); Partly (something built, not every number shown: name what is missing, the open question first); Not done (nothing usable built: name the open question or the failed check).
2. Design, answers + sources, open, not checked.
3. Uncovered problem solved: stays in this repo, propose as trial pattern once it has worked.
4. Only when asked: pr skill.

## No answer to a STOP
Build only what doesn't depend on it. Verdict Partly or Not done. Don't answer it yourself.

## Never
- write solution code before step 5
- close a step on a guess; mark it guess
- skip a step unrecorded: which + why
- bend the case to fit a pattern
- fill in an open question silently
- weaken a test to get green

## Record
```
Wanted: what, for whom
Done when: results somebody can see, failures included
Harm: what can't be undone
Problems: general sentence, pattern or uncovered + proposal + answer
Questions: question, answer, source (document + place / trial + output / person), or open + what depends on it
Design: parts, pattern each follows
Outcomes: outcome, what the program does, test, verdict
Also ran: tests, verdict
Not checked: assumptions
Verdict: Done / Partly / Not done, what shows it
```
