#!/usr/bin/env python3
"""Skill route guard. Asks before a hand-typed command that a skill owns.

Starting a branch and opening a PR belong to the `branch` and `pr` skills (or a
layer over them): their scripts carry gates a hand-typed command skips. This
PreToolUse hook on Bash sees only the top-level command, so the skills' own
scripts still run these commands freely. A match returns "ask": the user
approves a one-off hand-run, and the reason names the skill to use instead.
With --deny (for agents that don't stop at "ask": Codex and Antigravity) it denies, and the reason
tells the agent to ask the user first.

Matched: git checkout -b/-B, git switch -c/-C/--create, git worktree add,
git branch <new-name>, gh pr create.
"""
import json
import re
import shlex
import sys

SEPARATORS = re.compile(r'\s*(?:&&|\|\||;|\||\n)\s*')
GIT_GLOBAL_WITH_ARG = {'-C', '-c', '--git-dir', '--work-tree', '--namespace'}

BRANCH = 'starting a branch is the `branch` skill (or a layer over it)'
PR = 'opening a PR is the `pr` skill (or a layer over it)'


def words(segment):
    try:
        return shlex.split(segment)
    except ValueError:
        return segment.split()


def strip_prefix(argv):
    while argv and (re.match(r'^\w+=', argv[0]) or argv[0] in ('env', 'command', 'sudo')):
        argv = argv[1:]
    return argv


def git_subcommand(argv):
    i = 1
    while i < len(argv) and argv[i].startswith('-'):
        i += 2 if argv[i] in GIT_GLOBAL_WITH_ARG else 1
    return argv[i:]


def owner(segment):
    argv = strip_prefix(words(segment))
    if not argv:
        return None
    if argv[0] == 'gh' and argv[1:3] == ['pr', 'create']:
        return PR
    if argv[0] != 'git':
        return None
    sub = git_subcommand(argv)
    if not sub:
        return None
    cmd, rest = sub[0], sub[1:]
    if cmd == 'checkout' and any(a in ('-b', '-B') for a in rest):
        return BRANCH
    if cmd == 'switch' and any(a in ('-c', '-C', '--create', '--force-create') for a in rest):
        return BRANCH
    if cmd == 'worktree' and rest[:1] == ['add']:
        return BRANCH
    if cmd == 'branch' and rest and not rest[0].startswith('-'):
        return BRANCH
    return None


def shell_text(tool_input):
    command = tool_input.get('command') if isinstance(tool_input, dict) else None
    if isinstance(command, list):
        if len(command) >= 3 and command[-2] in ('-c', '-lc'):
            return command[-1]
        return shlex.join(map(str, command))
    return command if isinstance(command, str) else ''


def main():
    try:
        event = json.load(sys.stdin)
    except ValueError:
        return 0
    command = shell_text(event.get('tool_input'))
    reasons = {r for r in map(owner, SEPARATORS.split(command)) if r}
    if not reasons:
        return 0
    deny = '--deny' in sys.argv[1:]
    json.dump({'hookSpecificOutput': {
        'hookEventName': 'PreToolUse',
        'permissionDecision': 'deny' if deny else 'ask',
        'permissionDecisionReason': '; '.join(sorted(reasons)) + (
            '. Run the skill instead, or ask the user whether to run this exact command by hand.' if deny
            else '. Run the skill instead, unless the user asked for this exact command.'),
    }}, sys.stdout)
    return 0


if __name__ == '__main__':
    sys.exit(main())
