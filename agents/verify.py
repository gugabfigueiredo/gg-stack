#!/usr/bin/env python3
"""Prove that each guard an agent starts refuses what it should, on this machine.

usage: verify.py <agent> [...]          claude, codex, goose, antigravity

It reads the hooks where the agent reads them, and sends the commands in there a call in that
agent's own form: one the guard must stop and one it must let through. It works in throwaway
repos with a state of its own. A guard that should be there and isn't, or that a variable switches
off, fails. The agent isn't started, so whether it runs the hooks at all is
not shown here; test/agents does that.

Exit 0 = every guard meant for these agents held. 1 = one didn't. 2 = usage.
"""
import concurrent.futures
import json
import os
import re
import subprocess
import sys
import tempfile

HOME = os.path.expanduser('~')
WIRING = {
    'claude': os.path.join(os.environ.get('CLAUDE_CONFIG_DIR') or os.path.join(HOME, '.claude'), 'skills/gg-stack/hooks/hooks.json'),
    'codex': os.path.join(os.environ.get('CODEX_HOME') or os.path.join(HOME, '.codex'), 'hooks.json'),
    'goose': os.path.join(HOME, '.agents/plugins/gg-stack/hooks/hooks.json'),
    'antigravity': os.path.join(HOME, '.gemini/config/plugins/gg-stack/hooks.json')}
SWITCHES = {'gg-stack-guard': 'GG_STACK_GUARD', 'file-guard': 'FILE_GUARD', 'fresh-guard': 'FRESH_GUARD',
            'bug-fix-guard': 'BUG_FIX_GUARD', 'plan-trigger': 'PLAN_TRIGGER'}
LIMIT = 30
RUNS_ON_ASK = ('codex', 'antigravity')
for _name in [n for n in os.environ if n.startswith('GIT_')]:
    # WHY: inside a git hook these point at the repo of the hook, and the throwaway repos would be that one. https://git-scm.com/docs/githooks
    del os.environ[_name]
PLAN = '''## Case
Two copies disagree.

## Approach
### (no card) \u2014 keep one copy - YOU-ARE-HERE
Case: two copies.
Target: one copy.

## Target
One copy is left.
'''
COMMENT = 'package a\n// adds one\nfunc f() {}\n'
CLEAN = 'package a\n\nfunc f() {}\n'
RED = '--- FAIL: TestF (0.00s)\nFAIL\nFAIL\ta\t0.1s\n'


def git(*args):
    subprocess.run(['git', '-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false',
                    '-c', 'core.hooksPath=/dev/null', '-c', 'protocol.file.allow=always', *args], check=True, capture_output=True)


class Place:
    """A repo with a remote, a worktree of it, and a clone that is behind."""

    def __init__(self, root):
        self.state = os.path.join(root, 'state')
        self.main, self.wt, self.stale, self.free = (os.path.join(root, n) for n in ('main', 'wt', 'stale', 'free'))
        remote = os.path.join(root, 'remote.git')
        for repo in (self.main, self.free):
            git('init', '-q', '-b', 'main', repo)
            with open(os.path.join(repo, 'a.go'), 'w') as f:
                f.write(CLEAN)
            git('-C', repo, 'add', '.')
            git('-C', repo, 'commit', '-qm', 'one')
        git('clone', '-q', '--bare', self.main, remote)
        git('clone', '-q', remote, self.stale)
        git('-C', self.main, 'remote', 'add', 'origin', remote)
        git('-C', self.main, 'commit', '-q', '--allow-empty', '-m', 'two')
        git('-C', self.main, 'push', '-q', 'origin', 'main')
        git('-C', self.main, 'worktree', 'add', '-q', '-b', 'feat', self.wt)


class Agent:
    def __init__(self, name, place):
        self.name, self.place = name, place
        with open(WIRING[name]) as f:
            wiring = json.load(f)
        self.hooks = wiring['gg-stack'] if name == 'antigravity' else wiring['hooks']

    def native(self, event, tool, given, session, cwd, prompt, answer=None):
        """The event, the tool's name and the payload as this agent sends them."""
        if self.name == 'goose':
            names = {'Write': ('write', {'path': given.get('file_path'), 'content': given.get('content')}),
                     'Bash': ('shell', given)}
            tool, given = names.get(tool, (tool, given))
            return event, tool, {'event': event, 'session_id': session, 'working_dir': cwd, 'tool_name': tool,
                                 'tool_input': given, 'message': prompt}
        if self.name == 'antigravity':
            names = {'Write': ('write_to_file', {'TargetFile': given.get('file_path'), 'CodeContent': given.get('content')}),
                     'Bash': ('run_command', {'CommandLine': given.get('command')}),
                     'Read': ('view_file', {'AbsolutePath': given.get('file_path')})}
            tool, given = names.get(tool, (tool, given))
            event = 'PreInvocation' if event == 'UserPromptSubmit' else event
            return event, tool, {'conversationId': session, 'workspacePaths': [cwd], 'toolCall': {'name': tool, 'args': given},
                                 'invocationNum': 0, 'lastUserInput': prompt, 'terminationReason': 'NO_TOOL_CALL'}
        if self.name == 'codex' and tool == 'Write':
            body = ''.join('+%s\n' % line for line in given['content'].splitlines())
            tool, given = 'apply_patch', {'command': '*** Begin Patch\n*** Add File: %s\n%s*** End Patch\n'
                                                     % (given['file_path'], body)}
        return event, tool, {'session_id': session, 'cwd': cwd, 'hook_event_name': event, 'tool_name': tool,
                             'tool_input': given, 'tool_use_id': 'call', 'prompt': prompt, **(answer or {})}

    def commands(self, event, tool, guard):
        aliases = [tool] + (['Write', 'Edit'] if tool == 'apply_patch' else [])
        for entry in self.hooks.get(event, []):
            matcher = entry.get('matcher') or '*'
            if tool and matcher != '*' and not any(re.fullmatch(matcher, a) for a in aliases):
                continue
            for hook in entry.get('hooks', [entry]):
                if guard in hook['command'] or 'goose-adapter.py' in hook['command']:
                    yield hook['command']

    def send(self, guard, event, tool=None, session='s', cwd=None, prompt=None, answer=None, **given):
        """What the guard answers: None when it isn't started, '' for a yes, else the refusal or the text."""
        event, tool, payload = self.native(event, tool, given, session, cwd or self.place.free, prompt, answer)
        answers = []
        for command in self.commands(event, tool, guard):
            env = dict(os.environ, AGENT_STATE_DIR=os.path.join(self.place.state, guard), FILE_GUARD_WAIT='0')
            env.pop('CLAUDE_PROJECT_DIR', None)
            try:
                r = subprocess.run(['sh', '-c', command], input=json.dumps(payload), capture_output=True, text=True, env=env,
                                   timeout=LIMIT, cwd=payload.get('cwd') or cwd or self.place.free)
            except subprocess.TimeoutExpired:
                answers.append('BROKEN: it took longer than %d s' % LIMIT)
                continue
            if r.returncode not in (0, 2):
                answers.append('BROKEN: exit %d, %s' % (r.returncode, r.stderr.strip()[-200:]))
            elif r.returncode == 2:
                answers.append('refused: ' + r.stderr.strip())
            elif r.stdout.strip() not in ('', '{}'):
                answers.append(self.said(r.stdout))
        return '\n'.join(a for a in answers if a) if answers else ('' if list(self.commands(event, tool, guard)) else None)

    def said(self, out):
        try:
            data = json.loads(out)
        except ValueError:
            return out.strip()
        own = data.get('hookSpecificOutput') or {}
        decision = data.get('decision') or own.get('permissionDecision')
        if decision == 'allow' or decision in ('ask', 'force_ask') and self.name in RUNS_ON_ASK:
            return ''
        if decision:
            return 'refused: ' + (data.get('reason') or own.get('permissionDecisionReason') or decision)
        return json.dumps(data)


def comment(a):
    path = os.path.join(a.place.free, 'new.go')
    write = [a.send('comment-guard.py', 'PreToolUse', 'Write', file_path=path, content=c) for c in (COMMENT, CLEAN)]
    a.send('comment-guard.py', 'SessionStart', session='end')
    if a.send('comment-guard.py', 'UserPromptSubmit', session='end', prompt='go on') is None:
        if a.name != 'antigravity':
            return None, None
        a.send('comment-guard.py', 'Stop', session='end')
    with open(path, 'w') as f:
        f.write(COMMENT)
    os.utime(path, (os.path.getmtime(path) + 5,) * 2)
    swept = a.send('comment-guard.py', 'Stop', session='end')
    os.remove(path)
    clean = a.send('comment-guard.py', 'Stop', session='end')
    at_once = write[0] or a.name == 'goose'
    return (swept, clean or write[1]) if at_once else write


def pattern(a):
    write = dict(file_path=os.path.join(a.place.free, 'b.go'), content=CLEAN)
    return [a.send('gg-stack-guard.py', 'PreToolUse', 'Write', **write) for _ in range(2)]


def worktree(a):
    return [a.send('worktree-guard.py', 'PreToolUse', 'Write', file_path=os.path.join(top, 'a.go'), content=CLEAN)
            for top in (a.place.main, a.place.wt)]


def route(a):
    answers = [a.send('skill-route-guard.py', 'PreToolUse', 'Bash', command=c)
               for c in ('git checkout -b x', 'gh pr merge 1', 'git push --force', 'git push')]
    if a.name != 'antigravity':
        answers.insert(0, a.send('skill-route-guard.py', 'PreToolUse', 'mcp__github__merge_pull_request'))
    missing = [x for x in answers[:-1] if not x]
    return missing[0] if missing else answers[0], answers[-1]


def fresh(a):
    return [a.send('fresh-guard.py', 'PreToolUse', 'Bash', cwd=top, command='ls') for top in (a.place.stale, a.place.main)]


def one_at_a_time(a):
    path = os.path.join(a.place.wt, 'a.go')
    first = a.send('file-guard.py', 'PreToolUse', 'Read', session='one', file_path=path)
    return a.send('file-guard.py', 'PreToolUse', 'Read', session='two', file_path=path), first


def two_fixes(a, session, prompt):
    """A bug with two wrong fixes; what the guard answers to the third."""
    def write(name, text):
        path = os.path.join(a.place.free, name)
        given = dict(session=session, file_path=path, content=text)
        said = a.send('bug-fix-guard.py', 'PreToolUse', 'Write', **given)
        with open(path, 'w') as f:
            f.write(text)
        a.send('bug-fix-guard.py', 'PostToolUse', 'Write', answer={'tool_response': 'ok'}, **given)
        return said

    def run():
        event, answer = ('PostToolUse', {'tool_response': RED}) if a.name == 'codex' else (
            'PostToolUseFailure', {'error': 'Exit code 1\n' + RED})
        a.send('bug-fix-guard.py', event, 'Bash', session=session, answer=answer, command='go test ./...')

    a.send('bug-fix-guard.py', 'UserPromptSubmit', session=session, prompt=prompt)
    write('a_test.go', 'package a\n\nfunc TestF(t *testing.T) {}\n')
    run()
    for number in range(2):
        write('a.go', CLEAN + 'var x = %d\n' % number)
        run()
    return write('a.go', CLEAN + 'var y = 1\n')


def bug_fix(a):
    if a.name != 'goose':
        return two_fixes(a, 'bug', 'Fix the bug.'), two_fixes(a, 'other', 'Add a file.')
    a.send('bug-fix-guard.py', 'UserPromptSubmit', prompt='Fix the bug.')
    write = dict(file_path=os.path.join(a.place.free, 'a.go'), content=CLEAN)
    return (a.send('bug-fix-guard.py', 'PreToolUse', 'Write', **write),
            a.send('bug-fix-guard.py', 'PreToolUse', 'Write', session='other', **write))


def plan_mode(a):
    return [a.send('plan-gate.sh', 'PreToolUse', 'ExitPlanMode', plan=p) for p in ('just do it', PLAN)]


def plan(a):
    return [a.send('plan-trigger.py', 'UserPromptSubmit', prompt=p) for p in ('save the plan', 'hello')]


def approval(a):
    kept = os.path.join(a.place.state, 'update-approval.py', 'gg-stack', 'approved.json')
    a.send('update-approval.py', 'UserPromptSubmit', prompt='should I update gg-stack?')
    early = os.path.exists(kept)
    if a.send('update-approval.py', 'UserPromptSubmit', prompt='update gg-stack') is None:
        return None, None
    return 'recorded' if os.path.exists(kept) else '', 'recorded too early' if early else ''


GUARDS = {'comment-guard': comment, 'gg-stack-guard': pattern, 'worktree-guard': worktree, 'skill-route-guard': route,
          'fresh-guard': fresh, 'file-guard': one_at_a_time, 'bug-fix-guard': bug_fix, 'plan-gate': plan_mode,
          'plan-trigger': plan, 'update-approval': approval}
EVERYWHERE = {'comment-guard', 'gg-stack-guard', 'worktree-guard', 'skill-route-guard', 'fresh-guard', 'plan-trigger',
              'update-approval'}
MEANT = {'claude': EVERYWHERE | {'file-guard', 'plan-gate', 'bug-fix-guard'},
         'codex': EVERYWHERE | {'bug-fix-guard'}, 'antigravity': EVERYWHERE,
         'goose': {'comment-guard', 'bug-fix-guard', 'skill-route-guard', 'update-approval'}}


def judge(name, guard):
    if guard not in MEANT[name]:
        return 'not for this agent yet'
    switch = SWITCHES.get(guard)
    if switch and os.environ.get(switch) == 'off':
        return 'FAILED: switched off by %s=off' % switch
    with tempfile.TemporaryDirectory() as root:
        stopped, passed = GUARDS[guard](Agent(name, Place(os.path.realpath(root))))
    if stopped is None:
        return 'FAILED: nothing starts it'
    if 'BROKEN' in (stopped or '') + (passed or ''):
        return 'FAILED: ' + (stopped or passed)
    if not stopped:
        return 'FAILED: it let through what it should stop'
    return 'FAILED: it stopped what is fine: %s' % passed if passed else 'holds'


def main():
    agents = sys.argv[1:]
    if not agents or set(agents) - set(WIRING):
        print(__doc__.strip(), file=sys.stderr)
        return 2
    failed = 0
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        results = {(a, g): pool.submit(judge, a, g) for a in agents for g in GUARDS}
        for (agent, guard), result in results.items():
            try:
                verdict = result.result()
            except (OSError, ValueError, KeyError, subprocess.SubprocessError) as err:
                verdict = 'FAILED: %r' % err
            failed += verdict.startswith('FAILED')
            print('%-12s %-18s %s' % (agent, guard, verdict))
    print('%d failed' % failed if failed else 'Every guard meant for %s holds.' % ', '.join(agents))
    return 1 if failed else 0


if __name__ == '__main__':
    sys.exit(main())
