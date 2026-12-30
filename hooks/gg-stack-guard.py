#!/usr/bin/env python3
"""gg-stack guard. Asks what kind of problem it is, once, before code is written.

gg-stack holds one folder per language. Its scripts/find-pattern.sh leads from a kind of
problem to one pattern and its code, or to how a problem without one is raised. The
first write of a session into a file of that language is denied, and the denial
carries the script's first question and nothing else of the guide.
Later writes in that language pass for the rest of the session.

Agent-neutral: wire it as the pre-tool hook on file writes. Targets are the
file_path or path of a Write/Edit/MultiEdit call and the file headers of an
apply_patch. The session falls back to AGENT_SESSION_ID.

Fails open: gg-stack missing, no lookup for the language, no session id, GG_STACK_GUARD=off
or any error lets the call through.

Exit 0 = allow. Exit 2 = deny, reason on stderr.
"""
import json
import os
import re
import subprocess
import sys

DEFAULT_STACK = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
LANGS = {'.go': 'go', '.sh': 'shell', '.bash': 'shell', '.py': 'python', '.sql': 'sql'}
WRITE_TOOLS = {'Write', 'Edit', 'MultiEdit'}
PATCH_FILE = re.compile(r'^\*\*\* (?:Add|Update) File: (.+)$', re.M)

MESSAGE = """gg-stack-guard: first %(lang)s write this session. Does this change solve a problem we have a pattern for?
If it plainly doesn't, send the same write again. This is shown once. The repo's own conventions win.

%(question)s"""


def first_question(folder):
    script = os.path.join(folder, 'scripts', 'find-pattern.sh')
    if not os.path.isfile(script):
        return ''
    done = subprocess.run([script], capture_output=True, text=True, timeout=5)
    return done.stdout.strip() if done.returncode == 0 else ''


def strings(v):
    if isinstance(v, str):
        yield v
    elif isinstance(v, dict):
        for x in v.values():
            yield from strings(x)
    elif isinstance(v, list):
        for x in v:
            yield from strings(x)


def targets(payload):
    ti = payload.get('tool_input') or {}
    found = []
    if payload.get('tool_name') in WRITE_TOOLS and isinstance(ti, dict):
        found += [ti[k] for k in ('file_path', 'path') if isinstance(ti.get(k), str)]
    for s in strings(ti):
        found += [m.strip() for m in PATCH_FILE.findall(s)]
    return found


def main():
    if os.environ.get('GG_STACK_GUARD') == 'off':
        return 0
    payload = json.load(sys.stdin)
    sid = payload.get('session_id') or os.environ.get('AGENT_SESSION_ID')
    if not sid:
        return 0
    stack = os.path.expanduser(os.environ.get('GG_STACK_DIR') or DEFAULT_STACK)
    langs = {LANGS.get(os.path.splitext(t)[1]) for t in targets(payload)} - {None}
    state = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'),
                         'gg-stack-guard', sid)
    for lang in sorted(langs):
        folder = os.path.join(stack, lang)
        seen = os.path.join(state, lang)
        question = '' if os.path.exists(seen) else first_question(folder)
        if not question:
            continue
        os.makedirs(state, exist_ok=True)
        open(seen, 'w').close()
        print(MESSAGE % {'lang': lang, 'question': question}, file=sys.stderr)
        return 2
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except Exception:
        sys.exit(0)
