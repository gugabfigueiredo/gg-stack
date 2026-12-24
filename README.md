# gg-stack

The Zen of Guga: coding style guides, one directory per language.

| Language | Guide |
|---|---|
| Go | [find a pattern by its problem](go/README.md), [general rules](go/STYLE.md) |

Each guide quotes a working example that lives next to it, and a check fails when a quote drifts from its code.

A pattern proves itself before it gets here:

- **While building something**, solve the problem in the codebase at hand. A pattern that worked there can then come here, as a trial.
- **In an evaluation or a sweep for patterns**, where codebases disagree, the decision is made here first, then applied where the code lives.

Patterns are either **trial** (worked in one place, or a human asked to try it out; offered) or **valid** (worked in several, or promoted by a human; expected of new code).

**No business details, ever.** No names of companies, products, customers or the systems they work with; no business rules; no copied code, real limits or real states. A pattern is generalized before it gets here: see [What stays out](go/STYLE.md).
