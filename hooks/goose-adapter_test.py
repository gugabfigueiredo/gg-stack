#!/usr/bin/env python3
"""Self-test for goose-adapter: Goose's own payloads through the adapter and the real guards."""
import glob
import json
import os
import shutil
import subprocess
import sys
import tempfile

_HERE = os.path.dirname(os.path.abspath(__file__))
NAMES = ('goose-adapter.py', 'bug-fix-guard.py', 'comment-guard.py', 'skill-route-guard.py',
         'update-approval.py')


def installed():
    """Copy the scripts to where they are once installed. Returns the home folder."""
    home = tempfile.mkdtemp()
    folder = os.path.join(home, '.agents', 'hooks')
    os.makedirs(folder)
    for name in NAMES:
        shutil.copy(os.path.join(_HERE, name), os.path.join(folder, name))
    for wheel in glob.glob(os.path.join(_HERE, 'pygments-*.whl')):
        shutil.copy(wheel, folder)
    return home


def registered(event):
    """Return the command the plugin registers for an event."""
    with open(os.path.join(_HERE, '..', 'agents', 'goose', 'hooks', 'hooks.json')) as f:
        return json.load(f)['hooks'][event][0]['hooks'][0]['command']


class Session:
    def __init__(self, git, home=None):
        self.home = home or installed()
        self.work, self.state = tempfile.mkdtemp(), tempfile.mkdtemp()
        self.write('a.go', 'package a\n// old note\n')
        if git:
            for args in (['init', '-q'], ['add', '.'],
                         ['-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false', 'commit', '-qm', 'i']):
                subprocess.run(['git', *args], cwd=self.work, check=True)
        self.send('SessionStart')

    def write(self, name, text):
        with open(os.path.join(self.work, name), 'w') as f:
            f.write(text)

    def send(self, event, tool=None, given=None, **more):
        data = {'event': event, 'session_id': 's', 'working_dir': self.work, 'tool_name': tool, 'tool_input': given, **more}
        r = subprocess.run(registered(event), shell=True, input=json.dumps(data),
                           capture_output=True, text=True, env={**os.environ, 'HOME': self.home, 'AGENT_STATE_DIR': self.state,
                                                                'BUG_FIX_GUARD': 'auto'})
        return r.returncode, r.stderr


def check(name, got, code, text=''):
    ok = got[0] == code and text in got[1]
    if not ok:
        print(f'FAIL {name}: got {got}')
    return ok


def main():
    results = []
    for git in (True, False):
        s, kind = Session(git), 'git' if git else 'no git'
        results += [
            check(f'{kind}: clean edit - should allow',
                  s.send('PreToolUse', 'edit', {'path': 'a.go', 'before': 'x', 'after': 'y'}), 0),
            check(f'{kind}: edit with a comment - should wait for the end',
                  s.send('PreToolUse', 'edit', {'path': 'a.go', 'before': 'x', 'after': '// adds one\ny'}), 0),
            check(f'{kind}: end with only the old comment - should allow', s.send('Stop'), 0),
        ]
        s.write('a.go', 'package a\n// old note\n// from the shell\n')
        results += [check(f'{kind}: end {n} with a comment from the shell - should refuse', s.send('Stop'), 2, 'from the shell')
                    for n in (1, 2, 3)]
        results.append(check(f'{kind}: fourth end - should let go', s.send('Stop'), 0))
        results += [
            check(f'{kind}: message that asks for a fix - should allow', s.send('UserPromptSubmit', message='Fix the bug.'), 0),
            check(f'{kind}: code before the skill is loaded - should name it',
                  s.send('PreToolUse', 'edit', {'path': 'a.go', 'before': 'x', 'after': 'y'}), 2, 'skill named bug-fix'),
            check(f'{kind}: skill loaded - should allow', s.send('PreToolUse', 'load_skill', {'name': 'bug-fix'}), 0),
            check(f'{kind}: code before a test - should refuse',
                  s.send('PreToolUse', 'edit', {'path': 'a.go', 'before': 'x', 'after': 'y'}), 2, 'No test has shown'),
            check(f'{kind}: shell write - should refuse',
                  s.send('PreToolUse', 'shell', {'command': 'echo x > a.go'}), 2, 'corrected one is welcome'),
        ]
        with open(os.path.join(s.state, 'run', 'goose-s.jsonl')) as f:
            results.append(check(f'{kind}: refusals - should be recorded', (len(f.readlines()), ''), 6))
    s = Session(True)
    s.send('UserPromptSubmit', message='Fix the bug.')
    s.send('PostToolUse', 'shell', {'command': 'go test .'}, tool_output='--- FAIL: TestX (0.00s)\nFAIL\n')
    ends = [s.send('Stop', last_assistant_message='Fixed.')[0] for _ in range(4)]
    with open(os.path.join(s.state, 'run', 'goose-s.jsonl')) as f:
        last = json.loads(f.readlines()[-1])
    results.append(check('fourth end on the same code - should let go and record that it is not proven',
                         (ends, last['event'] + ': ' + last['reason']), [2, 2, 2, 0], 'LetGo: Not proven'))
    s = Session(True)
    s.send('UserPromptSubmit', message='Fix the bug.')
    s.send('PostToolUse', 'shell', {'command': 'go test .'}, tool_output='--- FAIL: TestX (0.00s)\nFAIL\n')
    s.write('a.go', 'package a\n// old note\n// from the shell\n')
    ends = [s.send('Stop', last_assistant_message='Fixed.')[0] for _ in range(7)]
    with open(os.path.join(s.state, 'run', 'goose-s.jsonl')) as f:
        gone = [row['event'] for row in map(json.loads, f)].count('LetGo')
    results.append(check('failing tests, then a comment - should let go in the end and record it once', (ends, str(gone)),
                         [2] * 6 + [0], '1'))
    s = Session(True)
    results.append(check('a merge through the shell - should be refused with the way on',
                         s.send('PreToolUse', 'shell', {'command': 'gh pr merge 1'}), 2, 'link to the PR'))
    results.append(check('a force-push - should be refused', s.send('PreToolUse', 'shell', {'command': 'git push -f'}), 2, 'force-push'))
    results.append(check('a push - should pass', s.send('PreToolUse', 'shell', {'command': 'git push'}), 0))
    broken = installed()
    s = Session(True, broken)
    os.remove(os.path.join(broken, '.agents', 'hooks', 'comment-guard.py'))
    results.append(check('guard missing - should be an error, never a pass',
                         s.send('Stop'), 1, 'missing'))
    print('ALL PASS' if all(results) else f'{results.count(False)} FAILED')
    return 0 if all(results) else 1


if __name__ == '__main__':
    sys.exit(main())
