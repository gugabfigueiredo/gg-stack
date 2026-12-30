#!/usr/bin/env python3
"""Fresh guard. Blocks work on a checkout that is behind its remote.

Conclusions drawn from a stale clone have to be redone, so the first tool call
that touches a repo in a session fetches it, and while that repo sits on its
default branch behind origin every call into it is denied until it is pulled.

Agent-neutral: wire it as the pre-tool hook on file and shell tools. It reads
the common hook payload (session_id, cwd, tool_input) without relying on any
one agent's field names: every string in tool_input is scanned for absolute
or ~ paths, plus the hook cwd. The session falls back to AGENT_SESSION_ID.
A feature branch is never gated: being behind there is normal.

Always allowed: commands running git pull or git fetch, and any repo where a
pull was already attempted this session, so a pull that cannot fast-forward is
reported to the human instead of looping. Fails open: offline, no remote, no
session id or any error lets the call through.

Exit 0 = allow. Exit 2 = deny, reason on stderr.
"""
import hashlib
import json
import os
import re
import shlex
import subprocess
import sys

FETCH_TIMEOUT = 15
SYNC_CMD = re.compile(r'\bgit\b(\s+-C\s+\S+)?\s+(pull|fetch)\b')


def git(repo, *args, timeout=5):
    r = subprocess.run(['git', '-C', repo, *args], capture_output=True,
                       text=True, timeout=timeout)
    return r.stdout.strip() if r.returncode == 0 else None


def repo_of(path):
    path = os.path.expanduser(path)
    d = path if os.path.isdir(path) else os.path.dirname(path)
    if not d or not os.path.isdir(d):
        return None
    return git(d, 'rev-parse', '--show-toplevel')


def strings(v):
    if isinstance(v, str):
        yield v
    elif isinstance(v, dict):
        for x in v.values():
            yield from strings(x)
    elif isinstance(v, list):
        for x in v:
            yield from strings(x)


def candidate_paths(payload):
    paths = [payload.get('cwd')]
    for s in strings(payload.get('tool_input')):
        try:
            tokens = shlex.split(s, comments=True)
        except ValueError:
            tokens = s.split()
        for t in tokens:
            t = t.rstrip(';&|)')
            if t.startswith(('/', '~')):
                paths.append(t)
    return [p for p in paths if p]


def default_ref(repo):
    ref = git(repo, 'symbolic-ref', '--short', 'refs/remotes/origin/HEAD')
    if ref:
        return ref
    for r in ('origin/main', 'origin/master'):
        if git(repo, 'rev-parse', '--verify', '--quiet', r):
            return r
    return None


def marker(state, repo, kind):
    return os.path.join(state, hashlib.sha1(repo.encode()).hexdigest()[:16] + '.' + kind)


def stale(repo, state):
    if os.path.exists(marker(state, repo, 'pulled')):
        return None
    ref = default_ref(repo)
    if not ref or git(repo, 'rev-parse', '--abbrev-ref', 'HEAD') != ref.split('/', 1)[1]:
        return None
    fetched = marker(state, repo, 'fetched')
    if not os.path.exists(fetched):
        if git(repo, 'fetch', '--quiet', 'origin', timeout=FETCH_TIMEOUT) is None:
            return None
        open(fetched, 'w').close()
    behind = git(repo, 'rev-list', '--count', 'HEAD..' + ref)
    if not behind or behind == '0':
        return None
    return '%s is on %s, %s commits behind %s' % (repo, ref.split('/', 1)[1], behind, ref)


def main():
    if os.environ.get('FRESH_GUARD') == 'off':
        return 0
    payload = json.load(sys.stdin)
    sid = payload.get('session_id') or os.environ.get('AGENT_SESSION_ID')
    if not sid:
        return 0
    state = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'),
                         'fresh-guard', sid)
    os.makedirs(state, exist_ok=True)
    repos = {r for r in map(repo_of, candidate_paths(payload)) if r}
    if any(SYNC_CMD.search(s) for s in strings(payload.get('tool_input'))):
        for r in repos:
            open(marker(state, r, 'pulled'), 'w').close()
        return 0
    found = [s for s in (stale(r, state) for r in sorted(repos)) if s]
    if not found:
        return 0
    print('fresh-guard: stale checkout, pull before reasoning about it:\n  '
          + '\n  '.join(found)
          + '\nRun `git -C <repo> pull --ff-only`. If it cannot fast-forward, '
          'report that to the human; do not reset, stash or rebase on your own.',
          file=sys.stderr)
    return 2


if __name__ == '__main__':
    try:
        sys.exit(main())
    except Exception:
        sys.exit(0)
