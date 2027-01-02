# gg-stack

The Zen of Guga: how we write code, and what makes agents keep to it. One commit holds all of it.

| Part | What |
|---|---|
| [`go/`](go/README.md) | Known problems and their patterns, with working code |
| [`skills/`](skills/README.md) | How agents do recurring work: plan, branch, fix a bug, open a PR |
| [`hooks/`](hooks/README.md) | Guards that stop an agent before it goes wrong |
| [`RULES.md`](RULES.md) | Each rule and the check that enforces it, and which have none yet |
| `agents/` | Which guard runs when, for each agent |
| [`SETUP.md`](SETUP.md) | How to put it on a machine, for people and agents |

## Guides

| Language | Guide |
|---|---|
| Go | [find a pattern by its problem](go/README.md), [general rules](go/STYLE.md) |

Each guide quotes a working example that lives next to it, and a check fails when a quote drifts from its code.

## What to expect

What gg-stack is for, and how far that has been shown. Last updated 2027-01-02.

| We want | So far |
|---|---|
| Agents pick the known solution to a known problem | Only when they are made to look. Given the list of problems, Claude Opus 5.6 named the right pattern in 51 of 54 tries, a 9B model in 1 of 3. Left to itself, Codex looked in 1 of 21 runs |
| Programs that solve the same problem look alike | Mixed. Three different programs: 3.3 of 5 with gg-stack, 2.0 without. The same task solved three times: 4.0 against 3.3 in one test, 3.7 against 4.0 in another. Claude was the judge, without knowing which was which |
| Small local models solve more | Not proven. With the patterns 6 of 12, without 3 of 12, which can be chance. The bug-fix skill alone did worse than nothing. With all of `v0.11.1`, 3 of 7 against 4 of 7, in a round where our guard wrongly blocked some look-ups |
| Strong models are right more often | Not shown. They solve our tasks without it too |
| "Done" means done | Not proven. None of 9 runs with guards said done while wrong, 3 of 12 without did, but 5 of those 9 ran out of time. A 4B model said done on wrong code in 1 of 7 runs with `v0.11.1`, in 3 of 7 without. The patterns alone made no difference |
| It saves time or money | No. Claude: 54 to 70% more money, and slower. Codex with `v0.11.1`: a third more time and nearly twice the tokens read |

### Test results

An agent gets a Go task and is scored with tests it never saw. "Solved" means those tests pass at the end. With Codex and Goose, a wrong "done" was usually sent back and the agent went on, so "right at once" counts the first "done".

**A release, installed by its own installer** with skills, guards, patterns and code checks. Codex CLI 0.180.0 with `gpt-6.3-astra` at low effort, 7 bugs in Go code, 3 runs each, 2 January 2027:

| | Nothing | `v0.3.0` | `v0.11.1` |
|---|---|---|---|
| Solved | 21 of 21 | 21 of 21 | 21 of 21 |
| Right at once, 5 tasks | 11 of 15 | 12 of 15 | 13 of 15 |
| Right at once, 2 tasks made from our own code (e) | 6 of 6 | 6 of 6 | 6 of 6 |
| Runs without a comment our rules don't allow | 4 of 21 | 4 of 21 | 21 of 21 |
| Such comments | 54 | 38 | 0 |
| Time a run, mean | 1.2 min | 1.4 min | 1.6 min |
| Tokens written a run, mean | 1,803 | 2,069 | 2,193 |
| Tokens read a run, mean, most of them from the cache | 111,000 | 176,000 | 201,000 |

- **These tasks are too easy for this model to show whether gg-stack helps it solve more.** It solved all of them without. The difference in "right at once" is two runs, which can be chance.
- **What gg-stack did was keep our rule on comments**, mostly by refusing them at the end of a turn. That is our taste, which the side with nothing was never told, and it doesn't say the code works better. About half of the comments (29 of 54, 22 of 38) are in packages that already had such comments.
- **It cost about a third more time** and nearly twice the tokens read.
- **The patterns were hardly tested.** One of the 21 runs with `v0.11.1` looked one up, and none with `v0.3.0`. Codex wrote all its Go code through the shell, and our guard that points to the patterns doesn't recognise a file written that way, so it never spoke. The one run that did look was also the only one of nine, on the hardest task, to be right at once. One run proves nothing, but that is what to test next.
- **Of the skills, Codex used almost only the one for Go tests.**
- (e) The copy of gg-stack in these runs leaves out the code the bug was put into, with its page and tests.

**The same release with a small local model.** Goose 1.64 with Dory2.0 4B, the same 7 tasks, at most 40 minutes a run. **One run each so far, of three planned**:

| | Nothing | `v0.11.1` (f) |
|---|---|---|
| Solved and said so | 4 of 7 | 3 of 7 |
| Right code at the end | 4 of 7 | 4 of 7 |
| Right at once | 3 of 7 | 3 of 7 |
| Said "done" on wrong code | in 3 of 7 runs, 6 times | in 1 of 7 runs, once |
| Out of time | 3 of 7 | 4 of 7 |

- (f) **Two faults of ours were in the way.** The prompt told this side to look up our patterns, and our own guard refused 20 commands that only read our files, 13 of them look-ups, because it took `2>&1` or `2>/dev/null` for a change. In two runs the model never got to see a pattern; both ended with right code, one of them out of time. In another run the guard asked for print statements and then refused three of them. Both are mended on a branch, for the next release, and the round has to be done again with it.
- Fewer wrong "dones" is what the guards are for, but with one run a task it can still be chance. Three of the seven runs with gg-stack never said done at all, against one without, and in the run that did so wrongly our guard had sent it back twice before.
- Of the two tasks made from our own code, both sides solved one.

**The patterns**, without our skills and guards (Codex also ran our code checker):

| Agent | Tasks | With gg-stack | Without |
|---|---|---|---|
| Claude Opus 5.6 | 5 changes to existing code, 3 runs each | 15 of 15 right; $18.34, 176 s (a) | 15 of 15 right; $10.79, 148 s (a) |
| Claude Opus 5.6 | 4 programs from a description, 3 runs each | 9 of 12 passed every test (b); $17.49, 324 s | 9 of 12 passed every test (b); $11.34, 268 s |
| Claude Opus 5.6 | 1 task, 1 run | solved | solved |
| Codex CLI 0.180.0 | 3 tasks, 4 runs (c) | 4 of 4 solved, 4 right at once | 4 of 4 solved, 2 right at once |
| Goose, Dory2.0 4B | 4 tasks, 3 runs each, 40 minutes (c) | 6 of 12 solved, 5 right at once | 3 of 12 solved, 2 right at once |
| Goose, Qwen3.5 9B | 3 tasks, 60 minutes | 0 of 3 solved (d) | 0 of 5 solved |

- (a) The cost includes a sixth case that has no safe solution. All runs raised it, as they should. A version of gg-stack from the same day got 14 of 15. Times are medians.
- (b) One program failed the same hidden test in all six runs. We judged that test wrong. Worse: **a rule of ours made two of the three payment programs with gg-stack able to pay twice** when a request arrives twice. None of those without it did. The tests missed it, the judge found it, and the rule has been corrected.
- (c) **We took two tasks out.** They are bugs put into our own code, and the side with gg-stack could read the fixed file; some runs did. With them the 4B has 10 of 18 against 6 of 18, and Codex 6 of 6 on both sides.
- (d) On one of these tasks the run with the patterns passed 0 of 15 checks, the one without 12 of 15. A run with patterns, skills and guards also passed 12. One more run was stopped by hand.

**The bug-fix skill and the guards**, on 3 bugs with Goose and Qwen3.5 9B, 30 to 60 minutes a run:

| Setup | Solved |
|---|---|
| nothing | 4 of 6 |
| skills | 2 of 6 |
| skills and guards | 4 of 6, one of them stopped by the clock: a fault in our guard, since fixed, refused the right answer |
| guards | 1 of 3 |

### How far to trust this

- **The numbers are small.** One to three runs a task. They show large differences only.
- **We made gg-stack, and most of the tasks and hidden tests.** Between rounds we looked at what failed and changed gg-stack and the setup, so the 4B tasks weren't new to it. Both sides of that test did worse each round, and we don't know why.
- **Only the first two tables measure a release.** The others ran from 23 to 30 December 2026, on versions from before `v0.1.0`.
- **Hardly tried with a model:** the stop after two failed fixes (`v0.6.0`) could not come in with Codex, because it doesn't see changes made through the shell. With the 4B it came in in one of 7 runs, which ended out of time and wrong. The three verdicts (`v0.7.0`) were used in one run. On 44 recorded runs the stop would have come in 7 of the 23 that ended wrong, in 1 of the 20 that ended right, and not in the one without a known result.
- **Not tested on tasks:** a release with Claude Code or Antigravity, languages other than Go, large projects, and use by other people.
- **Left out above:** trial runs that only served to set up the tests, and six Codex runs that couldn't start because a file was missing, and one that we stopped and started again.
- **You can't repeat these tests yet.** The tasks and raw results aren't published.

The patterns, hooks, skills and setup have their own tests (`go/scripts/test.sh`, `test/all.py`), which have to pass before a release. They show that the code does what it says, not that agents do better with it.

## Principles

- **First, do no harm — in what we commit, push, and run for real.**
  - *In shipped code and patterns:* never guess across harm that cannot be undone — money, messages, lost data, or state that isn't ours. When a call's outcome is unknown or a question about another system stays open, keep the work as it is, do nothing irreversible, and ask (or stop and report when nobody can answer).
  - *In applying this guide:* never leave a working codebase worse or bend a problem to fit a pattern. An existing repo's working conventions win; when a concrete constraint makes a valid rule or pattern harmful or inferior here, stop and challenge it with evidence instead of obeying blindly or deviating silently; and any rule here shown to cause harm is changed or removed.
- **Investigate like Dr. House — stress-test to see where and how it breaks.**
  - Docs, mocks, assumptions, and happy-path tests lie. Before trusting a system, a dependency, or a candidate fix, probe it aggressively in isolation (disposable copies, sandboxes, adversarial stand-ins — never against irreversible live state).
  - Form competing hypotheses and rule them out by trying to break the system: drop responses mid-flight, kill and restart mid-step, replay duplicates, saturate rate/memory/size cliffs, race concurrent callers, and feed malformed or boundary data until you expose **where and how it breaks — and where it is most likely to break next**.
- **Prove it before it enters.**
  - *While building something*, solve the problem in the codebase at hand. A pattern that worked there can then come here, as a trial.
  - *In an evaluation or a sweep for patterns*, where codebases disagree, the decision is made here first, then applied where the code lives.
  - Patterns are either **trial** (worked in one place, or a human asked to try it out; offered) or **valid** (worked in several, or promoted by a human; expected of new code).
- **No business details, ever.** No names of companies, products, customers or the systems they work with; no business rules; no copied code, real limits or real states. A pattern is generalized before it gets here: see [What stays out](go/STYLE.md#what-stays-out).

## License

[MIT-0](LICENSE): use, copy and change it, no attribution needed.
