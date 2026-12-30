#!/usr/bin/env python3
"""Self-test for worktree-guard: throwaway repos, one hook call per case."""
import json
import os
import subprocess
import sys
import tempfile
import unittest

_HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(_HERE, 'worktree-guard.py')


def git(*args):
    subprocess.run(['git', *args], check=True, capture_output=True)


def hook(tool_name, tool_input, cwd='/'):
    payload = {'tool_name': tool_name, 'tool_input': tool_input, 'cwd': cwd}
    r = subprocess.run([sys.executable, HOOK], input=json.dumps(payload), capture_output=True, text=True)
    return r.returncode, r.stderr


class WorktreeGuard(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        t = os.path.realpath(tempfile.mkdtemp())
        cls.origin = os.path.join(t, 'origin.git')
        cls.main = os.path.join(t, 'main')
        cls.wt = os.path.join(t, 'wt')
        cls.local = os.path.join(t, 'local')
        cls.trial = os.path.join(t, 'trial')
        git('init', '-q', '--bare', cls.origin)
        for repo in (cls.main, cls.trial):
            git('clone', '-q', cls.origin, repo)
            git('-C', repo, 'commit', '-q', '--allow-empty', '-m', 'init')
        with open(os.path.join(cls.main, '.gitignore'), 'w') as f:
            f.write('scratch/\n')
        git('-C', cls.main, 'worktree', 'add', '-q', cls.wt, '-b', 'feat')
        git('init', '-q', cls.local)
        git('-C', cls.trial, 'config', 'agents.production', 'false')

    def test_denies_a_write_in_a_production_main_checkout(self):
        for tool, ti in [('Write', {'file_path': os.path.join(self.main, 'new.go')}),
                         ('Edit', {'file_path': os.path.join(self.main, '.gitignore')}),
                         ('MultiEdit', {'path': os.path.join(self.main, 'a', 'b.go')})]:
            with self.subTest(tool):
                code, err = hook(tool, ti)
                self.assertEqual(code, 2)
                self.assertIn('`branch` skill', err)
                self.assertIn(self.main, err)

    def test_denies_an_apply_patch_into_the_main_checkout(self):
        patch = '*** Begin Patch\n*** Update File: pkg/x.go\n@@\n-a\n+b\n*** End Patch\n'
        self.assertEqual(hook('apply_patch', {'input': patch}, cwd=self.main)[0], 2)

    def test_allows(self):
        for name, tool, ti in [
            ('linked worktree', 'Write', {'file_path': os.path.join(self.wt, 'new.go')}),
            ('ignored file', 'Write', {'file_path': os.path.join(self.main, 'scratch', 'x.md')}),
            ('repo without a remote', 'Write', {'file_path': os.path.join(self.local, 'x.go')}),
            ('repo tagged agents.production=false', 'Write', {'file_path': os.path.join(self.trial, 'x.go')}),
            ('outside any repo', 'Write', {'file_path': '/nonexistent-dir/x.go'}),
            ('not a write tool', 'Read', {'file_path': os.path.join(self.main, 'new.go')}),
        ]:
            with self.subTest(name):
                self.assertEqual(hook(tool, ti), (0, ''))


if __name__ == '__main__':
    unittest.main()
