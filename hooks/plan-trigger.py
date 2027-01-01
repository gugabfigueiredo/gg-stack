#!/usr/bin/env python3
"""Plan trigger. The human says when the plan is recorded, not an agent feature.

Wire it as the prompt-submit hook. When the human's message matches
PLAN_TRIGGER (a regex, case-insensitive), it prints an instruction on stdout to
record the plan as CATS with the plan skill's plan.sh; otherwise it prints
nothing. PLAN_TRIGGER=off disables it. Fails open: any error prints nothing.

Exit 0 always.
"""
import json
import os
import re
import sys

DEFAULT = r'\b(save|record|lock(\s+in)?|update|keep)\b[^.?!\n]{0,30}\bplan\b'
NOTE = ('The human asked for the plan to be recorded. Write it as CATS with '
        '~/.agents/skills/plan/scripts/plan.sh: `open --task <slug>` prints the '
        'path of a fresh copy (the template for a new task), fold this into that '
        'file, then `save --task <slug> --file <path>`. Move the YOU-ARE-HERE tag to where the work is now.')


def main():
    pattern = os.environ.get('PLAN_TRIGGER') or DEFAULT
    if pattern == 'off':
        return
    payload = json.load(sys.stdin)
    prompt = payload.get('prompt') or payload.get('user_prompt') or payload.get('message') or ''
    if re.search(pattern, prompt, re.IGNORECASE):
        print(NOTE)


if __name__ == '__main__':
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
