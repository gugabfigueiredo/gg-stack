#!/usr/bin/env python3
"""Self-test for file-guard: throwaway repos, and sessions that are real processes which start the hook."""
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import unittest

_HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(_HERE, 'file-guard.py')

AGENT = '''
import json, subprocess, sys
for line in sys.stdin:
    r = subprocess.run([sys.executable, sys.argv[1]], input=line, capture_output=True, text=True)
    print(json.dumps([r.returncode, r.stdout, r.stderr]), flush=True)
'''


def git(*args):
    return subprocess.run(['git', *args], check=True, capture_output=True, text=True).stdout


def text(path):
    with open(path) as f:
        return f.read()


class Session:
    calls = 0

    def __init__(self, test, sid, wait=5):
        self.sid, self.cwd = sid, test.wt
        self.env = dict(os.environ, AGENT_STATE_DIR=test.state, FILE_GUARD_WAIT=str(wait), AGENT_SESSION_ID=sid)
        self.p = subprocess.Popen([sys.executable, '-c', AGENT, HOOK], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  text=True, env=self.env)
        test.addCleanup(self.kill)

    def kill(self):
        if self.p.poll() is None:
            self.p.kill()
            self.p.wait()
            self.p.stdin.close()
            self.p.stdout.close()

    def hook(self, event, tool=None, call=None, **ti):
        payload = {'session_id': self.sid, 'cwd': self.cwd, 'hook_event_name': event, 'tool_name': tool,
                   'tool_input': ti, 'tool_use_id': call or 'x'}
        self.p.stdin.write(json.dumps(payload) + '\n')
        self.p.stdin.flush()
        return tuple(json.loads(self.p.stdout.readline()))

    def read(self, path):
        return self.hook('PreToolUse', 'Read', file_path=path)

    def write(self, path, content):
        Session.calls += 1
        call = 'w%d' % Session.calls
        r = self.hook('PreToolUse', 'Write', call, file_path=path)
        if r[0] == 0:
            with open(path, 'w') as f:
                f.write(content)
            self.hook('PostToolUse', 'Write', call, file_path=path)
        return r

    def shell(self, command):
        r = self.hook('PreToolUse', 'Bash', command=command)
        if r[0] == 0:
            subprocess.run(command, shell=True, cwd=self.cwd, check=True, capture_output=True)
            self.hook('PostToolUse', 'Bash', command=command)
        return r

    def done(self, *args):
        r = subprocess.run([sys.executable, HOOK, 'done', *args], capture_output=True, text=True, env=self.env)
        return r.returncode, r.stdout + r.stderr


class Later(threading.Thread):
    def __init__(self, f, *args):
        super().__init__()
        self.f, self.args, self.result = f, args, None
        self.start()

    def run(self):
        self.result = self.f(*self.args)

    def get(self):
        self.join(20)
        return self.result


class FileGuard(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory()
        self.addCleanup(t.cleanup)
        root = os.path.realpath(t.name)
        self.state, self.main, self.wt = (os.path.join(root, n) for n in ('state', 'main', 'wt'))
        git('init', '-q', self.main)
        for k, v in (('user.name', 'T'), ('user.email', 't@example.com'), ('commit.gpgsign', 'false')):
            git('-C', self.main, 'config', k, v)
        for name in ('a', 'b'):
            with open(os.path.join(self.main, name), 'w') as f:
                f.write('start\n')
        with open(os.path.join(self.main, '.gitignore'), 'w') as f:
            f.write('scratch/\n')
        git('-C', self.main, 'add', '-A')
        git('-C', self.main, 'commit', '-qm', 'init')
        git('-C', self.main, 'worktree', 'add', '-q', self.wt, '-b', 'feat')
        self.a, self.b = os.path.join(self.wt, 'a'), os.path.join(self.wt, 'b')

    def assertWaits(self, later):
        time.sleep(0.8)
        self.assertTrue(later.is_alive(), 'did not wait: %r' % (later.result,))

    def test_second_reader_waits_for_the_commit_and_no_change_is_lost(self):
        one, two = Session(self, 'one'), Session(self, 'two')
        self.assertEqual(one.read(self.a)[0], 0)
        self.assertEqual(one.write(self.a, 'one\n')[0], 0)
        later = Later(two.read, self.a)
        self.assertWaits(later)
        one.shell('git commit -qam one')
        self.assertEqual(later.get(), (0, '', ''))
        self.assertEqual(two.write(self.a, text(self.a) + 'two\n')[0], 0)
        self.assertEqual(text(self.a), 'one\ntwo\n')

    def test_a_killed_holder_releases_and_its_changes_are_announced(self):
        one, two = Session(self, 'one'), Session(self, 'two')
        one.read(self.a)
        one.write(self.a, 'half\n')
        later = Later(two.read, self.a)
        self.assertWaits(later)
        one.kill()
        code, out, _ = later.get()
        self.assertEqual(code, 0)
        self.assertIn('session one', json.loads(out)['hookSpecificOutput']['additionalContext'])
        self.assertEqual(text(self.a), 'half\n')

    def test_a_quiet_session_keeps_its_file_and_is_named(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        one.read(self.a)
        one.hook('Stop')
        code, _, err = two.read(self.a)
        self.assertEqual(code, 2)
        self.assertIn('session one', err)
        self.assertIn('process %d' % one.p.pid, err)

    def test_session_end_releases(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        one.read(self.a)
        one.hook('SessionEnd')
        self.assertEqual(two.read(self.a), (0, '', ''))

    def test_done_keeps_uncommitted_files(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        for f in (self.a, self.b):
            one.read(f)
        one.write(self.a, 'one\n')
        code, out = one.done()
        self.assertEqual(code, 1)
        self.assertIn(self.a, out)
        self.assertEqual(two.read(self.b)[0], 0)
        self.assertEqual(two.read(self.a)[0], 2)
        self.assertEqual(one.done('--uncommitted', self.a)[0], 0)
        self.assertEqual(two.read(self.a)[0], 0)

    def test_two_sessions_waiting_for_each_other(self):
        one, two = Session(self, 'one'), Session(self, 'two')
        one.read(self.a)
        two.read(self.b)
        later = Later(one.read, self.b)
        self.assertWaits(later)
        code, _, err = two.read(self.a)
        self.assertEqual(code, 2)
        self.assertIn('never end', err)
        self.assertIn(self.b, err)
        two.done()
        self.assertEqual(later.get()[0], 0)

    def test_many_sessions_at_once_one_gets_the_file(self):
        sessions = [Session(self, 's%d' % n, wait=1) for n in range(8)]
        codes = [x.get()[0] for x in [Later(s.read, self.a) for s in sessions]]
        self.assertEqual(sorted(codes), [0] + [2] * 7)

    def test_no_write_without_a_read_or_from_an_old_version(self):
        one = Session(self, 'one')
        self.assertIn('was not opened', one.write(self.a, 'x')[2])
        one.read(self.a)
        with open(self.a, 'w') as f:
            f.write('somebody else\n')
        self.assertIn('changed after you opened it', one.write(self.a, 'x')[2])
        one.read(self.a)
        self.assertEqual(one.write(self.a, 'x')[0], 0)
        self.assertEqual(one.write(os.path.join(self.wt, 'new'), 'x')[0], 0)

    def test_own_shell_changes_are_not_an_old_version(self):
        one = Session(self, 'one')
        one.read(self.a)
        one.shell('echo more >> a')
        self.assertEqual(one.write(self.a, 'x')[0], 0)

    def test_shell_command_naming_a_held_file_is_refused(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        one.read(self.a)
        self.assertEqual(two.shell('cat a')[0], 2)
        two.cwd = self.main
        self.assertEqual(two.shell('cd %s && sed -i s/a/b/ a' % self.wt)[0], 2)
        self.assertEqual(two.shell('cat a')[0], 0)

    def test_outside_a_worktree_reading_is_free_and_writing_claims(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        f = os.path.join(self.main, 'a')
        one.read(f)
        self.assertEqual(two.read(f)[0], 0)
        self.assertEqual(one.write(f, 'one\n')[0], 0)
        self.assertEqual(two.read(f)[0], 0)
        self.assertEqual(two.write(f, 'two\n')[0], 2)

    def test_ignored_file_is_held_for_one_call(self):
        one, two = Session(self, 'one'), Session(self, 'two', wait=1)
        os.mkdir(os.path.join(self.main, 'scratch'))
        f = os.path.join(self.main, 'scratch', 'x')
        self.assertEqual(one.write(f, 'one\n')[0], 0)
        self.assertIn('was not opened', two.write(f, 'two\n')[2])
        two.read(f)
        self.assertEqual(two.write(f, 'two\n')[0], 0)
        self.assertEqual(one.hook('PreToolUse', 'Write', 'denied', file_path=f)[0], 2)


if __name__ == '__main__':
    unittest.main()
