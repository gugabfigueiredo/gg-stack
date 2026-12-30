# gg-stack

The Zen of Guga: how we write code, and what makes agents keep to it. One commit holds all of it.

| Part | What |
|---|---|
| [`go/`](go/README.md) | Known problems and their patterns, with working code |
| [`skills/`](skills/README.md) | How agents do recurring work: plan, branch, fix a bug, open a PR |
| [`hooks/`](hooks/README.md) | Guards that stop an agent before it goes wrong |
| `agents/` | Which guard runs when, for each agent |
| [`SETUP.md`](SETUP.md) | How to put it on a machine, for people and agents |

## Guides

| Language | Guide |
|---|---|
| Go | [find a pattern by its problem](go/README.md), [general rules](go/STYLE.md) |

Each guide quotes a working example that lives next to it, and a check fails when a quote drifts from its code.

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
