---
name: bug-fix
description: Fix a bug from evidence, in order — reproduce it, find the cause by ruling out hypotheses, write the failing test, make the smallest fix, run the same reproduction again. Each step names the evidence that ends it and when to stop and ask. Use when something is broken, fails, crashes, hangs, returns the wrong result or regressed, and before editing code to fix it. Not for a new feature, or for a question that only needs an answer.
---

# bug-fix

Six steps, in order. A step is done when its evidence is in the record, not when it feels done.

Open the record first: scratch file, outside repo. The report and the next session work from it.

## 1 Reproduce
1. Run reported command / endpoint / input / workflow.
2. Not seen, try in order: reporter's exact input, version, config; tighten (load, less time, twice at once, empty value); temp log at suspect point, rerun.
3. Still not seen: production records (list below).
- Record: command or query + output, N of M runs if flaky.
- STOP, ASK if records don't show it: what was tried + one thing needed. No answer: Not done.

## 2 Find cause
1. Trace symptom back to first bad value, read that code.
2. Worked before: git log -p, or git bisect in separate worktree (bisect moves the checkout).
3. Write 2+ hypotheses + expected observation, before looking; afterwards any result seems to fit.
4. Test the one ruling out most, one change at a time. Record result.
5. Ruled out: revert its changes, next hypothesis; none left, back to 3.
6. Confirmed only if: explains whole symptom + intermittence; toggles symptom on/off; next why leaves this code or hits a decision. Else back to 3.
- Record: file:line + mechanism.
- STOP, ASK after 3 in a row ruled out, none left: show record. No answer: Not done; fix for one of two causes stays in: Partly.

## 3 Failing test
1. Needs new infra or mostly tests mocks: skip, record why, step 1 command is the check.
2. Test beside existing ones. Go: load go-test. Run before fix.
3. Passes: cause wrong, back to 2; or test wrong, fix it. Fails for other reason: fix test.
- Record: name + failing output.

## 4 Fix
1. STOP, ASK if it changes public contract, stored data, relied-on behaviour, or an existing test asserts the bug. No answer: Not done.
2. Least change, where bad state is made.
3. Search same mistake elsewhere. Same cause: fix here. Else report only.
- Record: files, one clause each.

## 5 Same check again
1. Step 1 command, unchanged. Flaky: enough runs for old rate to show several.
2. Never reproduced: nothing to rerun, do 4 and 5, verdict Partly. Symptom not gone or unclear: revert fix, unless evidence of two causes; back to step 2.
3. Second fix in a row failed: no third yet. Put code back as before the first; print values on the way to the failure, in test or code, run; record what both fixes took for granted (cause, or what the test does) + a different cause + output showing it. Then step 4.
4. Step 3 test + full module tests. Fail: back to step 4.
5. git diff line by line: temp logs, experiments out.
- Record: outputs + not checked.

## 6 Report
1. First line, `Verdict: ` + one of: Done (same check failed before, passes now; "all tests pass" isn't that); Partly (fix in, symptom not shown to be gone: name what is missing); Not done (no fix in: name what was ruled out, or the open question).
2. What was broken, cause, fix, before/after output, not checked.
3. Propose a check that catches this mistake.
4. Only when asked: pr skill. Symptom = Case, before/after = artefact, production Target = query + quiet time.

## Never
- edit suspect code before step 4
- close a step on a guess; mark it guess
- skip a step unrecorded: which + why
- take a nil check / retry / longer timeout at the crash site as cause: that is where it surfaced, not where it began
- weaken or delete a test to get green
- ship "might also help"
- read "no errors in log" as success; first find a line proving it ran
- count a unit test as repro, unless symptom is its return value

## Production evidence, collect all before forming a view
- first + last seen: new? what was released?
- how often, out of how many: everyone or one case?
- shared by failing, absent in working: first split
- one failure end to end: step where data turns bad
- same window before: normal

## Record
```
Symptom: actual, expected, who, where
Reproduce: command, output
Hypotheses: cause, would show, open/ruled out/confirmed, evidence
Cause: file:line, mechanism
Test: name, failing output
Fix: files, clause each
Failed fixes: what they took for granted, different cause, output showing it
Same check: command, output
Also ran: tests, verdict
Not checked: assumptions
Verdict: Done / Partly / Not done, what shows it
```
