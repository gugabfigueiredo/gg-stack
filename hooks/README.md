# Guards

Each is one script that reads the call an agent is about to make and lets it through or refuses it
with the reason. None knows which agent it serves: `agy-adapter.py` and `goose-adapter.py` translate.
`agents/<name>` says which guard runs when.

| Guard | Stops | Claude Code | Codex | Goose | Antigravity |
|---|---|---|---|---|---|
| `comment-guard` | comments that aren't a `WHY:` | yes | when the turn ends | when the turn ends | yes |
| `gg-stack-guard` | the first Go write before the problem was looked up | yes | yes | no | yes |
| `worktree-guard` | writes into the main checkout of production code | yes | yes | no | yes |
| `skill-route-guard` | starting a branch or a PR by hand | asks | yes | no | asks |
| `fresh-guard` | work in a checkout that is behind | yes | yes | no | yes |
| `file-guard` | two sessions in one file, and writes from an old version | yes | no | no | no |
| `bug-fix-guard` | fixing before a test fails, ending before it passes | no | no | yes | no |
| `plan-gate` | a plan in plan mode that isn't CATS | yes | no | no | no |

Not guards: `session-digest.sh` tells where the repo stands, `plan-trigger.py` reminds of the plan
skill, `update-approval.py` records the user's yes to a new version.

What is proven, and how:

| | Claude Code | Codex | Goose | Antigravity |
|---|---|---|---|---|
| Each guard marked above refuses that agent's calls: `gg-stack verify` | yes | yes | yes | yes |
| The real program runs the hooks and tells the model: `test/agents.py` | yes | yes | yes | **not proven** |

Every guard is meant for every agent. A "no" above is work still to do.

Tests: `test/all.py hooks`. A guard fails open: when it breaks, work goes on. Goose is the exception.
