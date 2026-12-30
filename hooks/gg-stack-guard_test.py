#!/usr/bin/env python3
"""Self-test for gg-stack-guard: a fake gg-stack with a Go lookup, one hook call per case."""
import json
import os
import subprocess
import sys
import tempfile

_HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(_HERE, 'gg-stack-guard.py')


LOOKUP = '#!/bin/sh\necho "What kind of problem is it?"\n'


def language(stack, name, lookup=None):
    os.makedirs(os.path.join(stack, name, 'scripts'))
    with open(os.path.join(stack, name, 'STYLE.md'), 'w') as f:
        f.write('GUIDE-MARKER\n')
    if lookup:
        path = os.path.join(stack, name, 'scripts', 'find-pattern.sh')
        with open(path, 'w') as f:
            f.write(lookup)
        os.chmod(path, 0o755)


def hook(env, session, tool_name, tool_input, env_extra=None):
    payload = {'session_id': session, 'tool_name': tool_name, 'tool_input': tool_input}
    r = subprocess.run([sys.executable, HOOK], input=json.dumps(payload),
                       capture_output=True, text=True, env=dict(env, **(env_extra or {})))
    return r.returncode, r.stderr


def main():
    t = tempfile.mkdtemp()
    stack = os.path.join(t, 'gg-stack')
    language(stack, 'go', LOOKUP)
    language(stack, 'shell')
    language(stack, 'sql', '#!/bin/sh\necho half\nexit 1\n')
    env = dict(os.environ, GG_STACK_DIR=stack, AGENT_STATE_DIR=os.path.join(t, 'state'))
    patch = '*** Begin Patch\n*** Update File: pkg/x.go\n@@\n-a\n+b\n*** End Patch\n'

    first = hook(env, 's1', 'Write', {'file_path': '/r/main.go'})
    cases = [
        ('the first Go write of a session is denied', 2, first[0]),
        ('the denial asks what kind of problem it is', True, 'What kind of problem is it?' in first[1]),
        ('the denial carries nothing of the guide', False, 'GUIDE-MARKER' in first[1]),
        ('a language without a lookup is allowed', 0, hook(env, 's6', 'Write', {'file_path': '/r/x.sh'})[0]),
        ('the next Go write in that session is allowed',
         0, hook(env, 's1', 'Edit', {'file_path': '/r/other.go'})[0]),
        ('a language with no guide is allowed',
         0, hook(env, 's2', 'Write', {'file_path': '/r/x.py'})[0]),
        ('a lookup that fails is allowed',
         0, hook(env, 's7', 'Write', {'file_path': '/r/x.sql'})[0]),
        ('a shell command naming a Go file is allowed',
         0, hook(env, 's2', 'Bash', {'command': 'cat /r/main.go'})[0]),
        ('a Codex patch touching a Go file is denied',
         2, hook(env, 's3', 'apply_patch', {'command': patch})[0]),
        ('the guard switched off allows a first Go write',
         0, hook(env, 's4', 'Write', {'file_path': '/r/main.go'}, {'GG_STACK_GUARD': 'off'})[0]),
        ('a missing gg-stack allows a first Go write',
         0, hook(env, 's5', 'Write', {'file_path': '/r/main.go'}, {'GG_STACK_DIR': os.path.join(t, 'none')})[0]),
    ]

    fails = 0
    for name, want, got in cases:
        ok = want == got
        fails += not ok
        print('%s  %s%s' % ('ok  ' if ok else 'FAIL', name, '' if ok else ' (got %r, want %r)' % (got, want)))
    print('ALL PASS' if not fails else '%d FAILURES' % fails)
    sys.exit(1 if fails else 0)


if __name__ == '__main__':
    main()
