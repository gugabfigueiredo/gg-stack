#!/usr/bin/env python3
"""Worktree guard. Production code is changed in a worktree, never in the main checkout.

A main checkout only ever pulls, so it can always fast-forward. A write into a
repo's main checkout is denied and the agent is sent to the `branch` skill.

A repo is production code when it has a remote, unless it is tagged otherwise
with local git config: `git -C <repo> config agents.production false`. The tag
never touches a tracked file.

Agent-neutral: wire it as the pre-tool hook on file writes. Targets are the
file_path or path of a Write/Edit/MultiEdit call and the file headers of an
apply_patch (relative to the hook cwd). Shell writes are not seen.

Always allowed: linked worktrees, ignored files, repos without a remote, repos
tagged agents.production=false, paths outside a repo. Fails open on any error.

Exit 0 = allow. Exit 2 = deny, reason on stderr.
"""
import json
import os
import re
import subprocess
import sys

WRITE_TOOLS = {'Write', 'Edit', 'MultiEdit', 'NotebookEdit'}
PATCH_FILE = re.compile(r'^\*\*\* (?:Add|Update) File: (.+)$', re.M)


def git(repo, *args):
    r = subprocess.run(['git', '-C', repo, *args], capture_output=True, text=True, timeout=5)
    return r.stdout.strip() if r.returncode == 0 else None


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
    cwd = payload.get('cwd') or os.getcwd()
    found = []
    if payload.get('tool_name') in WRITE_TOOLS and isinstance(ti, dict):
        found += [ti[k] for k in ('file_path', 'path', 'notebook_path') if isinstance(ti.get(k), str)]
    for s in strings(ti):
        found += [m.strip() for m in PATCH_FILE.findall(s)]
    return [os.path.join(cwd, os.path.expanduser(p)) for p in found]


def nearest_dir(path):
    d = os.path.dirname(path)
    while d and not os.path.isdir(d):
        parent = os.path.dirname(d)
        if parent == d:
            return None
        d = parent
    return d or None


def protected_main_checkout(path):
    d = nearest_dir(path)
    if not d:
        return None
    repo = git(d, 'rev-parse', '--show-toplevel')
    if not repo:
        return None
    common = git(repo, 'rev-parse', '--path-format=absolute', '--git-common-dir')
    if common != git(repo, 'rev-parse', '--path-format=absolute', '--git-dir'):
        return None
    if not git(repo, 'remote'):
        return None
    if git(repo, 'config', '--bool', 'agents.production') == 'false':
        return None
    if git(repo, 'check-ignore', '-q', '--no-index', path) is not None:
        return None
    return repo


def main():
    payload = json.load(sys.stdin)
    repos = sorted({r for r in map(protected_main_checkout, targets(payload)) if r})
    if not repos:
        return 0
    for repo in repos:
        print('worktree-guard: %s is the main checkout of production code, which only ever pulls.\n'
              'Make the change in a worktree: start one with the `branch` skill (or a layer over it) and edit there.\n'
              'If this repo is not production code, ask the user to tag it: `git -C %s config agents.production false`.'
              % (repo, repo), file=sys.stderr)
    return 2


if __name__ == '__main__':
    try:
        sys.exit(main())
    except Exception:
        sys.exit(0)
