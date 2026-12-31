#!/usr/bin/env python3
"""Update approval. A new version of gg-stack needs the user's own message.

Wire it as the prompt-submit hook. When the user's message starts with

  update gg-stack            the latest release, used up by `gg-stack update`
  update gg-stack <version>  that one, also an older one, used up by `gg-stack update --to <version>`

it keeps an approval for an hour and tells the agent which command to run. A version is a release tag,
such as v1.2.0, or a commit. More may follow, as in "update gg-stack and run the tests". Doubt in what
follows, such as "but not yet", "when it is green" or "from my fork", means that the agent has to ask.
It also takes an earlier approval away, as "don't update" or "wait" do.

This keeps an agent from updating by mistake or eagerness; it can't keep out one that runs this
script itself. Fails open: any error prints nothing.

Exit 0 always.
"""
import json
import os
import re
import sys
import time

OPENER = r"\s*(?:(?:yes|ok|okay|sure|please|now|go ahead and|let's|(can you|could you))[,.!]?\s+)*"
VERSION = r'v?\d+\.\d+\.\d+|[0-9a-f]{7,40}'
ASKED = re.compile(OPENER + r'update\s+gg-stack'
                   r'(?:\s+(?:to\s+)?(?:(?:the\s+)?(?:latest|newest)(?:\s+(?:version|release))?|(' + VERSION + r')))?'
                   r'(?=\s*$|\s*[.,;:!?](?:\W|$)|\s*\n|\s+-+\s|\s+(?:and|then|now|please|first|again|for me)\b)(.*)',
                   re.IGNORECASE | re.DOTALL)
GOES_ON = re.compile(r"[\s.,;:!-]*(?:(?:now|please|first|again|for me)\b[\s.,;:!-]*)?(?:and|then)\b", re.IGNORECASE)
DOUBT = re.compile(r"\b(?:but|no|not|never|cannot|or|wait|hold|actually|only|show|dry|when|once|if|unless|until|after|before|"
                   r"later|tomorrow|tonight|maybe|perhaps|guess|soon|yet|assuming|provided|"
                   r"in (?:\d+|an? (?:hour|minute|moment|while|bit|day|week))|"
                   r"from|with|its|use|version|main|(?<!new )branch|previous|older|back|fork|"
                   r"v?\d+\.\d+\.\d+\S*|(?=[a-f]*\d)[0-9a-f]{7,40})\b|n't\b", re.IGNORECASE)
REFUSED = re.compile(r"\s*(?:no|wait|stop|cancel|hold|don't|do not)\b[^\n]{0,80}\s*$"
                     r"|(?s:.*)\b(?:don't|do not|not|never|stop|cancel|hold off)\b[^\n]{0,40}\b(?:updat|install)", re.IGNORECASE)
LATEST = 'latest'
APPROVED = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'), 'gg-stack', 'approved.json')


def asked_for(message):
    """The version the user asks for, or None. Doubt costs a question, a wrong yes an update nobody wanted."""
    asked = ASKED.match(message)
    if not asked:
        return None
    polite, version, rest = asked.groups()
    line = rest.lstrip().split('\n')[0]
    goes_on = GOES_ON.match(line)
    if goes_on:
        line = re.split(r'[.,;:!?](?:\s|$)', line[goes_on.end():])[0]
    if DOUBT.search(line) or not goes_on and not polite and line.rstrip().endswith('?'):
        return None
    if not version:
        return LATEST
    return ('v' if re.match(r'\d+\.', version) else '') + version.lower()


def main():
    payload = json.load(sys.stdin)
    message = (payload.get('prompt') or payload.get('user_prompt') or payload.get('message') or '').replace('\u2019', "'")
    version = asked_for(message)
    if not version:
        if (ASKED.match(message) or REFUSED.match(message)) and os.path.exists(APPROVED):
            os.unlink(APPROVED)
        return
    os.makedirs(os.path.dirname(APPROVED), exist_ok=True)
    with open(APPROVED, 'w') as f:
        json.dump({'version': version, 'at': time.time()}, f)
    to = '' if version == LATEST else f' --to {version}'
    print(f'If the user means the installed gg-stack, and not its files, run: ~/.local/bin/gg-stack update{to}')


if __name__ == '__main__':
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
