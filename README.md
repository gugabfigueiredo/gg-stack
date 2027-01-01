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

What gg-stack is for, and how far that has been shown. Last updated 2027-01-01.

| We want | So far |
|---|---|
| Agents pick the known solution to a known problem | Shown in one narrow test: Claude Opus 5.6, given the list of problems, named the right pattern in 51 of 54 tries. A 9B model got 1 of 3 |
| Programs that solve the same problem look alike | Mixed. Three different programs: 3.3 of 5 with gg-stack, 2.0 without. The same task solved three times: 4.0 against 3.3 in one test, 3.7 against 4.0 in another. Claude was the judge, without knowing which was which |
| Small local models solve more | Not proven. With the patterns 6 of 12, without 3 of 12, which can be chance. The bug-fix skill alone did worse than nothing |
| Strong models are right more often | Not shown. They solve our tasks without it too |
| "Done" means done | Not proven. None of 9 runs with guards said done while wrong, 3 of 12 without did, but 5 of those 9 ran out of time. The patterns alone made no difference |
| It saves time or money | No for Claude: 54 to 70% more money, and slower. For Codex it saved output tokens on one task of five |

### Test results

An agent gets a Go task and is scored with tests it never saw. "Solved" means those tests pass at the end. With Codex and Goose, a wrong "done" was usually sent back and the agent went on, so "right at once" counts the first "done".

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
- **No release has been measured.** These tests ran from 23 to 30 December 2026, on versions from before `v0.1.0`.
- **Not tried with a model:** the stop after two failed fixes (`v0.6.0`) and the three verdicts (`v0.7.0`). On 44 recorded runs the stop would have come in 7 of the 23 that ended wrong, in 1 of the 20 that ended right, and not in the one without a known result.
- **Not tested on tasks:** patterns, skills and guards together in today's form, the guards with Claude Code, Codex or Antigravity, languages other than Go, large projects, and use by other people.
- **Left out above:** trial runs that only served to set up the tests, and six Codex runs that couldn't start because a file was missing.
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
