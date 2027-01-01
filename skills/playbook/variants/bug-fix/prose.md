---
name: bug-fix
description: Fix a bug from evidence, in order — reproduce it, find the cause by ruling out hypotheses, write the failing test, make the smallest fix, run the same reproduction again. Each step names the evidence that ends it and when to stop and ask. Use when something is broken, fails, crashes, hangs, returns the wrong result or regressed, and before editing code to fix it. Not for a new feature, or for a question that only needs an answer.
---

# bug-fix

Six steps, in order. **A step is done when its evidence is in the record, not
when it feels done.** Don't edit the code under suspicion before step 4.

Skip a step only by writing in the record which one and why.

## The record

Start it before the first command and fill it in as you go. Keep it in a
scratch file, outside the repo. It is what you report from, and what the next
session resumes from.

```
Symptom:     <what happens, what should happen, who saw it and where>
Reproduce:   <exact command or steps> → <output, pasted>
Hypotheses:
  1. <cause> — would show: <observation> — <open | ruled out | confirmed>: <evidence>
Cause:       <file:line, and how it produces the symptom>
Test:        <name> → <failing output, pasted>
Fix:         <files changed, one clause each>
Failed fixes: <what they took for granted> → <different cause>: <output that shows it>
Same check:  <the Reproduce command again> → <output, pasted>
Also ran:    <the wider tests and their verdict>
Not checked: <what is still assumed>
Verdict:     <Done | Partly | Not done>, <what shows it>
```

Mark a claim you didn't observe as `guess`. A guess never closes a step.

## 1. Reproduce

Make the symptom happen yourself, where it was reported: the same command,
endpoint, input or workflow. A failing unit test counts only when the symptom
is what that function returns.

If it doesn't happen at once, try in this order:

1. The reporter's exact input, version and configuration.
2. Tighter conditions: more load, less time, the same thing twice at once, an
   empty or missing value.
3. A temporary log line at the suspected point, then run it again.

**Ends with** a command that shows the symptom, and its output. For one that
comes and goes, how many runs out of how many.

**When it only happens in production**, the evidence is what production
recorded. Look for all of these before forming a view:

| Look for | It tells you |
|---|---|
| First and last time it was seen | Whether it is new, and what was released just before |
| How often, and out of how many | Whether it hits everyone or one case |
| What the failing cases share, and the working ones don't | Where to split first |
| One failing request or run, followed end to end | The step where good data turns bad |
| The same window before it started | What normal looks like |

"No errors in the log" isn't evidence that nothing failed. First find a line
that proves the code ran.

**Stop and ask** when it won't reproduce and the records don't show it either.
Say what you tried and name the one thing you need. Without an answer, report
**Not done**.

## 2. Find the cause

1. Follow the path from the symptom back to where the bad value or state first
   appears. Read that code, not its name.
2. If it used to work, find the change: `git log -p -- <file>`, or
   `git bisect` when the reproduction is one command. Bisect in a separate
   worktree; it moves the checkout.
3. Write at least two hypotheses. For each one, write what you would see if it
   were true **before** you look.
4. Test the one that rules out the most, one change at a time. Write down the
   result, also when it is no.
5. Take back whatever you changed to test a hypothesis that was ruled out.

**Ends with** a cause that passes all three:

- It explains the whole symptom, including why it doesn't always happen.
- You can turn the symptom on and off through it.
- Asking "why" once more leads out of this code, or to a decision somebody made.

A nil check, a retry or a longer timeout at the place where it crashed is
usually the symptom's address, not the cause.

**Stop and ask** after three hypotheses in a row are ruled out with none left.
Show the record instead of trying variations. Without an answer, report
**Not done**, or **Partly** when the fix for one of two causes stays in.

## 3. Write the failing test

Put the cause in a test beside the ones that already cover this code. For Go,
load the `go-test` skill first. Run it **before** the fix.

**Ends with** the test failing for the reason in `Cause`. If it passes, the
cause or the test is wrong: go back. If it fails for another reason, fix the
test.

When a test would need new infrastructure or mostly test its own mocks, don't
write it. Record why; the step 1 command is then the check.

## 4. Fix

- Change the least that removes the cause. Every changed line traces to
  evidence in the record; "might also help" doesn't ship.
- Fix where the bad state is made, not at each place that meets it.
- Never weaken or delete an existing test to get to green. If one asserts the
  bug, say so and ask.
- Search for the same mistake elsewhere. Report what you find; fix it here
  only when it is the same cause.

**Stop and ask** when the fix changes a public contract, stored data or
behaviour somebody may rely on. Without an answer, report **Not done**.

## 5. Run the same check again

1. The command from step 1, unchanged. The symptom is gone.
2. The test from step 3. It passes.
3. The full tests of the module. If any fails, go back to step 4.
4. Temporary logs and experiments are out: read `git diff` line by line.

**Ends with** all four in the record. "Couldn't tell" is not a pass. When the
symptom comes and goes, run it often enough that the old rate would have shown
it several times.

If the symptom was never reproduced, there is nothing to run again: do the
rest, and the verdict is **Partly**.

If the symptom is still there, the cause was wrong or not the only one. Take
the fix back unless the evidence says it is one of two causes, and return to
step 2.

**After two fixes in a row that leave the symptom, don't try a third yet.** What
both took for granted is probably wrong: the cause, or what the test does.

1. Put the code back as it was before the first fix. Patching a patch hides the
   bug under your own changes.
2. Print the values on the way to the failure, in the test or in the code, and
   run it.
3. Write in the record what both fixes took for granted, a different cause, and
   the output that shows it. Then go on with step 4.

## 6. Report

The first line is `Verdict: ` and one of these three. Then what was broken, the
cause, the fix, the failing and passing output, and what wasn't checked.

- **Done**: the same check failed before and passes now. "All tests pass"
  isn't that.
- **Partly**: the fix is in, but nothing shows that the symptom is gone. Name
  what is missing.
- **Not done**: no fix is in. Name what was ruled out, or the open question.

Commit or open a PR only when asked, through the `pr` skill. The `Symptom` is
its Case, the before and after output its artefact. For a production bug, its
Target names the query that showed the symptom and how long it has to stay
quiet.

If a check could have caught this mistake, propose one.
