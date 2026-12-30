#!/usr/bin/env python3
"""Update approval. A new version of gg-stack needs the user's own message, naming it.

Wire it as the prompt-submit hook. When the user's whole message is

  update gg-stack <commit>

it keeps an approval for that one commit, which `gg-stack update --to <commit>` uses up,
and tells the agent to run that command. An approval is good for an hour.
Any other message does nothing. This keeps an agent from updating by mistake or eagerness; it can't
keep out one that runs this script itself. Fails open: any error prints nothing.

Exit 0 always.
"""
import json
import os
import re
import sys
import time

ASKED = re.compile(r'\s*update gg-stack ([0-9a-f]{7,40})[.\s]*', re.IGNORECASE)
STATE = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'), 'gg-stack')


def main():
    payload = json.load(sys.stdin)
    asked = ASKED.fullmatch(payload.get('prompt') or payload.get('user_prompt') or payload.get('message') or '')
    if not asked:
        return
    commit = asked.group(1).lower()
    os.makedirs(STATE, exist_ok=True)
    with open(os.path.join(STATE, 'approved.json'), 'w') as f:
        json.dump({'commit': commit, 'at': time.time()}, f)
    print(f'The user approved gg-stack {commit}. Run: ~/.local/bin/gg-stack update --to {commit}')


if __name__ == '__main__':
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
