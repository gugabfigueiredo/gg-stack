#!/usr/bin/env python3
"""Self-test for fresh-guard: a real remote, a clone, and one hook call per case."""
import json
import os
import subprocess
import sys
import tempfile

_HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(_HERE, 'fresh-guard.py')


def sh(*args, cwd=None):
    subprocess.run(args, cwd=cwd, check=True, capture_output=True)


def commit(repo, msg):
    sh('git', '-c', 'user.name=t', '-c', 'user.email=t@t', 'commit', '-q',
       '--allow-empty', '-m', msg, cwd=repo)


def hook(state, session, tool_input, env_extra=None):
    env = dict(os.environ, AGENT_STATE_DIR=state, **(env_extra or {}))
    payload = {'session_id': session, 'cwd': '/', 'tool_input': tool_input}
    r = subprocess.run([sys.executable, HOOK], input=json.dumps(payload),
                       capture_output=True, text=True, env=env)
    return r.returncode


def main():
    t = tempfile.mkdtemp()
    state, origin, clone, other = (os.path.join(t, d) for d in ('state', 'origin', 'clone', 'other'))
    sh('git', 'init', '-q', '-b', 'main', origin)
    commit(origin, 'one')
    sh('git', 'clone', '-q', origin, clone)
    sh('git', 'clone', '-q', origin, other)
    commit(origin, 'two')
    readme = os.path.join(clone, 'README')

    cases = [
        ('a checkout behind origin on main is denied',
         2, hook(state, 's1', {'file_path': readme})),
        ('a shell command naming the stale repo is denied',
         2, hook(state, 's1', {'command': 'ls %s' % clone})),
        ('a path outside any repo is allowed',
         0, hook(state, 's1', {'path': t})),
        ('the guard switched off allows the stale repo',
         0, hook(state, 's1', {'file_path': readme}, {'FRESH_GUARD': 'off'})),
        ('a pull command into the stale repo is allowed',
         0, hook(state, 's1', {'command': 'git -C %s pull --ff-only' % clone})),
        ('after a pull attempt the repo is no longer gated',
         0, hook(state, 's1', {'file_path': readme})),
        ('a new session gates the stale repo again',
         2, hook(state, 's2', {'file_path': readme})),
    ]
    sh('git', 'checkout', '-q', '-b', 'feature', cwd=other)
    cases.append(('a stale feature branch is allowed',
                  0, hook(state, 's3', {'file_path': os.path.join(other, 'x')})))
    sh('git', 'pull', '-q', '--ff-only', cwd=clone)
    cases.append(('an up-to-date main is allowed',
                  0, hook(state, 's4', {'file_path': readme})))

    fails = 0
    for name, want, got in cases:
        ok = want == got
        fails += not ok
        print('%s  %s%s' % ('ok  ' if ok else 'FAIL', name, '' if ok else ' (exit %d, want %d)' % (got, want)))
    print('ALL PASS' if not fails else '%d FAILURES' % fails)
    sys.exit(1 if fails else 0)


if __name__ == '__main__':
    main()
