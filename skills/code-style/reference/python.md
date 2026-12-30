# Python

Two contexts, two rules.

## In a shared codebase

Match the module: its quotes, its typing, its try/except + `logger.exception`
shape, its framework. Don't introduce type hints, dataclasses or a new
library into a module that doesn't use them.

## Personal scripts and tools

- Standalone `#!/usr/bin/env python3`, **standard library only**.
- **The module docstring is the help**: usage, env vars, semantics. Bad
  arguments → `sys.exit(__doc__)`.
- Arguments parsed by hand for small CLIs; subcommands through a dispatch
  dict: `cmds = {'events': cmd_events, ...}`.
- Single quotes. Plain dicts for records. Module-level UPPER_CASE constants,
  including compiled regexes.
- Function names are short verbs or nouns (`judge`, `violations`).
- Hooks and best-effort tools never crash the caller: catch narrowly
  (`except (OSError, ValueError)`), exit 0, or exit 2 with the message on
  stderr when blocking.
- **Self-tests, not pytest**: a `CASES` table of tuples, a loop printing
  `ok` / `FAIL` per case, a final `ALL PASS` / `N FAILURES` and a matching exit
  code. A `--self-test` flag for tools that need fixtures (`tempfile.mkdtemp()`).
