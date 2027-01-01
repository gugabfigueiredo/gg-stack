---
name: playbook
description: Write or change a playbook — a skill that gives the ordered steps for a kind of work (fix a bug, build a feature, refactor), with the evidence that ends each step. Writes it in three forms (prose, mermaid, terse), compares their token counts, and installs the terse one until a test on small models picks a winner. Use when creating a playbook, changing the steps of one, or asking what a playbook costs in tokens.
---

# playbook

**Trial.** Every playbook is kept in three forms until a test shows which one
small models follow best. Terse is live because it is the cheapest, not
because it is proven.

| Form | Where | What |
|---|---|---|
| terse | `../<name>/SKILL.md` | Live. Numbered steps, few words, only the reasons that stop a likely mistake |
| prose | `variants/<name>/prose.md` | Full sentences, every reason |
| mermaid | `variants/<name>/mermaid.md` | Diagrams, as little prose as possible |

## Steps

1. Write the prose form. Each step says what to do, the evidence that ends it,
   and when to stop and ask. The report's first line is `Verdict: ` and one of
   the three below.
2. Mirror it in mermaid. Follow every arrow: a branch with no exit, or an
   ending nothing reaches, is a gap in the playbook. Fix it in the prose too.
3. Write the terse form as `../<name>/SKILL.md`, naming every jump ("back to
   step 2").
4. Divide the labor: for each step write what its worker gets, what it
   delivers and the check that has to pass before the next one. A step a script
   can check gets that script. See `build-new`.
5. Check that all three hold the same rules and the same frontmatter. A
   comparison between different rules says nothing about the form.
6. Render the diagrams; one that doesn't parse is not done.
7. Compare, and give the user the table:

   ```bash
   scripts/playbook-tokens.sh <name>
   ```

A later change to one form goes into all three.

## The three verdicts

The same in every playbook, so that whoever reads the report, a person or a
script, knows what was shown. A playbook says what each one means for its work.
`scripts/check-verdicts.py` fails when a form lacks one or has a word of its own.

| Verdict | When | Also names |
|---|---|---|
| Done | the result that was asked for was seen: a command and its output. "All tests pass" isn't that | what shows it |
| Partly | something is in, but not all of it was seen to work | what is missing |
| Not done | nothing is in that can be used | what was ruled out or has to be answered |

## When a form wins

The test is whether a small model follows the steps and gets the work right,
not the token count alone. Once the user confirms a winner, make it the live
form, delete `variants/` and the script, and cut this skill down to that form.

## Configuration

| Variable | Default | What |
|---|---|---|
| `PLAYBOOK_TOKENIZER` | the first Qwen3 `tokenizer.json` in the Hugging Face cache | The `tokenizer.json` to count with |

Needs `uv`. Counts differ per model, so compare the forms, not the absolute numbers.
