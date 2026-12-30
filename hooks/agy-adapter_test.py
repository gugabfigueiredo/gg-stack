#!/usr/bin/env python3
"""Self-test for agy-adapter: exercises each shared hook through Antigravity's payload format."""
import json
import os
import subprocess
import sys
import tempfile

_HERE = os.path.dirname(os.path.abspath(__file__))


def hook_path(name):
    return os.path.join(_HERE, name)


ADAPTER = hook_path('agy-adapter.py')
COMMENT = hook_path('comment-guard.py')
STACK_GUARD = hook_path('gg-stack-guard.py')
FRESH = hook_path('fresh-guard.py')
ROUTE = hook_path('skill-route-guard.py')
PLAN = hook_path('plan-trigger.py')
DIGEST = hook_path('session-digest.sh')


def call(event, target, payload, extra_args=(), env=None):
    r = subprocess.run(
        [sys.executable, ADAPTER, event, target, *extra_args],
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        env=env,
    )
    assert r.returncode == 0, 'adapter exited %d: %s' % (r.returncode, r.stderr)
    return json.loads(r.stdout)


def main():
    t = tempfile.mkdtemp()
    stack = os.path.join(t, 'gg-stack')
    lookup = os.path.join(stack, 'go', 'scripts', 'find-pattern.sh')
    os.makedirs(os.path.dirname(lookup))
    with open(lookup, 'w') as f:
        f.write('#!/bin/sh\necho STACK-PROBLEMS-MARKER\n')
    os.chmod(lookup, 0o755)
    repo = os.path.join(t, 'repo')
    os.makedirs(repo)
    subprocess.run(['git', 'init', '-q', '-b', 'main', repo], check=True)
    subprocess.run(['git', '-C', repo, 'config', 'user.email', 't@t'], check=True)
    subprocess.run(['git', '-C', repo, 'config', 'user.name', 't'], check=True)
    with open(os.path.join(repo, 'a.go'), 'w') as f:
        f.write('package a\n')
    subprocess.run(['git', '-C', repo, 'add', 'a.go'], check=True)
    subprocess.run(['git', '-C', repo, 'commit', '-q', '-m', 'init'], check=True)

    env = dict(os.environ, GG_STACK_DIR=stack, AGENT_STATE_DIR=os.path.join(t, 'state'))

    comment_deny = call('PreToolUse', COMMENT, {
        'conversationId': 'c1',
        'toolCall': {'name': 'write_file', 'args': {'Path': '/r/x.go', 'Content': 'package x\n// narrating\n'}},
    }, env=env)
    comment_edit_deny = call('PreToolUse', COMMENT, {
        'conversationId': 'c1',
        'toolCall': {'name': 'edit_file', 'args': {
            'Path': '/r/x.go',
            'Edits': [{'Target': 'x := 1', 'Replacement': '// nope\nx := 1'}],
        }},
    }, env=env)
    comment_allow = call('PreToolUse', COMMENT, {
        'conversationId': 'c1',
        'toolCall': {'name': 'write_file', 'args': {'Path': '/r/x.go', 'Content': 'package x\n// WHY: external spec\n'}},
    }, env=env)

    stack_first = call('PreToolUse', STACK_GUARD, {
        'conversationId': 'c2',
        'toolCall': {'name': 'write_file', 'args': {'Path': '/r/main.go', 'Content': 'package main\n'}},
    }, env=env)
    stack_second = call('PreToolUse', STACK_GUARD, {
        'conversationId': 'c2',
        'toolCall': {'name': 'edit_file', 'args': {'Path': '/r/other.go', 'Target': 'a', 'Replacement': 'b'}},
    }, env=env)

    route_deny = call('PreToolUse', ROUTE, {
        'conversationId': 'c3',
        'toolCall': {'name': 'run_command', 'args': {'CommandLine': 'git checkout -b feat'}},
    }, extra_args=('--deny',), env=env)
    route_ask = call('PreToolUse', ROUTE, {
        'conversationId': 'c3',
        'toolCall': {'name': 'run_command', 'args': {'CommandLine': 'git checkout -b feat'}},
    }, env=env)
    route_allow = call('PreToolUse', ROUTE, {
        'conversationId': 'c3',
        'toolCall': {'name': 'run_command', 'args': {'CommandLine': 'git status'}},
    }, env=env)

    plan_hit = call('PreInvocation', PLAN, {
        'conversationId': 'c4', 'invocationNum': 0, 'lastUserInput': 'please save the plan',
    }, env=env)
    plan_later_inv = call('PreInvocation', PLAN, {
        'conversationId': 'c4', 'invocationNum': 1, 'lastUserInput': 'please save the plan',
    }, env=env)
    plan_miss = call('PreInvocation', PLAN, {
        'conversationId': 'c4', 'invocationNum': 0, 'lastUserInput': 'fix the bug',
    }, env=env)

    digest = call('SessionStart', DIGEST, {'conversationId': 'c5', 'cwd': repo}, env=env)

    stop_first = call('Stop', COMMENT, {
        'conversationId': 'c6', 'cwd': repo, 'terminationReason': 'NO_TOOL_CALL', 'continuationActive': False,
    }, extra_args=('--stop',), env=env)
    a_go = os.path.join(repo, 'a.go')
    with open(a_go, 'w') as f:
        f.write('package a\n// bad comment\n')
    future = os.path.getmtime(a_go) + 5
    os.utime(a_go, (future, future))
    stop_second = call('Stop', COMMENT, {
        'conversationId': 'c6', 'cwd': repo, 'terminationReason': 'NO_TOOL_CALL', 'continuationActive': False,
    }, extra_args=('--stop',), env=env)
    stop_canceled = call('Stop', COMMENT, {
        'conversationId': 'c6', 'cwd': repo, 'terminationReason': 'USER_CANCELED', 'continuationActive': False,
    }, extra_args=('--stop',), env=env)

    origin = os.path.join(t, 'origin.git')
    subprocess.run(['git', 'clone', '--bare', '-q', repo, origin], check=True)
    stale = os.path.join(t, 'stale')
    subprocess.run(['git', 'clone', '-q', origin, stale], check=True)
    ahead = os.path.join(t, 'ahead')
    subprocess.run(['git', 'clone', '-q', origin, ahead], check=True)
    subprocess.run(['git', '-C', ahead, 'config', 'user.email', 't@t'], check=True)
    subprocess.run(['git', '-C', ahead, 'config', 'user.name', 't'], check=True)
    with open(os.path.join(ahead, 'b.go'), 'w') as f:
        f.write('package a\n')
    subprocess.run(['git', '-C', ahead, 'add', 'b.go'], check=True)
    subprocess.run(['git', '-C', ahead, 'commit', '-q', '-m', 'second'], check=True)
    subprocess.run(['git', '-C', ahead, 'push', '-q', 'origin', 'main'], check=True)
    fresh_deny = call('PreToolUse', FRESH, {
        'conversationId': 'c7', 'cwd': stale,
        'toolCall': {'name': 'read_file', 'args': {'Path': os.path.join(stale, 'a.go')}},
    }, env=env)
    fresh_pull = call('PreToolUse', FRESH, {
        'conversationId': 'c7', 'cwd': stale,
        'toolCall': {'name': 'run_command', 'args': {'CommandLine': 'git pull --ff-only'}},
    }, env=env)

    cases = [
        ('write_file with narration comment is denied', 'deny', comment_deny.get('decision')),
        ('edit_file Edits with narration comment is denied', 'deny', comment_edit_deny.get('decision')),
        ('write_file with WHY comment is allowed', 'allow', comment_allow.get('decision')),
        ('first Go write is denied by gg-stack-guard', 'deny', stack_first.get('decision')),
        ('gg-stack-guard denial carries the table of problems', True, 'STACK-PROBLEMS-MARKER' in stack_first.get('reason', '')),
        ('second Go edit in same conversation is allowed', 'allow', stack_second.get('decision')),
        ('hand-typed git checkout -b is denied as wired', 'deny', route_deny.get('decision')),
        ('hand-typed git checkout -b returns ask', 'ask', route_ask.get('decision')),
        ('ordinary run_command returns allow', 'allow', route_allow.get('decision')),
        ('stale checkout read_file is denied by fresh-guard', 'deny', fresh_deny.get('decision')),
        ('git pull --ff-only is allowed by fresh-guard', 'allow', fresh_pull.get('decision')),
        ('PreInvocation on turn start injects plan note', True, 'plan.sh' in str(plan_hit.get('injectSteps', ''))),
        ('PreInvocation skips follow-up model calls', {}, plan_later_inv),
        ('PreInvocation returns empty when prompt does not match', {}, plan_miss),
        ('SessionStart wraps session-digest in injectSteps', True, 'repo=repo' in str(digest.get('injectSteps', ''))),
        ('first Stop sweep records baseline and returns empty', {}, stop_first),
        ('second Stop sweep with new bad comment continues', 'continue', stop_second.get('decision')),
        ('Stop on USER_CANCELED does not block stop', {}, stop_canceled),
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
