# Guards

Each is one script that reads the call an agent is about to make and lets it through or refuses it
with the reason. None knows which agent it serves: `agy-adapter.py` and `goose-adapter.py` translate.
`agents/<name>` says which guard runs when.

| Guard | Stops | Claude Code | Codex | Goose | Antigravity |
|---|---|---|---|---|---|
| `comment-guard` | comments that aren't a `WHY:` | yes | when the turn ends | when the turn ends | yes |
| `gg-stack-guard` | the first Go write before the problem was looked up | yes | yes | no | yes |
| `worktree-guard` | writes into the main checkout of production code | yes | yes | no | yes |
| `skill-route-guard` | starting a branch or a PR by hand, merging a PR, a force-push | asks | yes | yes | yes |
| `fresh-guard` | work in a checkout that is behind | yes | yes | no | yes |
| `file-guard` | two sessions in one file, and writes from an old version | yes | no | no | no |
| `bug-fix-guard` | fixing before a test fails, a third fix on the same idea, ending before the test passes | third fix only | third fix only | yes | no |
| `plan-gate` | a plan in plan mode that isn't CATS | yes | no | no | no |

Not guards: `session-digest.sh` tells where the repo stands, `plan-trigger.py` reminds of the plan
skill, `update-approval.py` records the user's yes to a new version.

What is proven, and how:

| | Claude Code | Codex | Goose | Antigravity |
|---|---|---|---|---|
| Each guard marked above refuses that agent's calls: `gg-stack verify` | yes | yes | yes | yes |
| The real program runs the hooks and tells the model: `test/agents.py` | yes | yes | yes | by hand, below |

Antigravity takes no stand-in model, so `test/agents.py` can't start it. Tried by hand with a login on
2026-12-30, `agy` 1.5.25, three runs each with and without gg-stack: `comment-guard`, `gg-stack-guard`
and `skill-route-guard` stopped it and the model got the reason. So did `fresh-guard` and
`worktree-guard`, tried only with gg-stack, and the approval of an update went through once. It ran a
command although a hook answered "ask" or "force_ask", so its guards must refuse. That was without a
person to ask (`agy -p`); a session in its own window wasn't tried.

Every guard is meant for every agent. A "no" above is work still to do. So is one half of a "yes":
in Antigravity `skill-route-guard` sees shell commands, not a merge through a tool of an MCP server.

`bug-fix-guard` is quiet until the user asks for a fix or the agent loads the `bug-fix` skill. In Claude Code
and Codex it does one thing: after two fixes in a row that leave the same test failing, the files of those
fixes stay as they are until the agent records a different cause. In Goose, which runs small models, it also asks for a failing
test first and checks the end. `BUG_FIX_GUARD=auto` gives Claude Code and Codex all of it, `off` nothing. It
doesn't count tests run in the background or by a helper, failures whose test isn't named in the output, and
fixes made through the shell.

Tests: `test/all.py hooks`. A guard fails open: when it breaks, work goes on. Goose is the exception.
