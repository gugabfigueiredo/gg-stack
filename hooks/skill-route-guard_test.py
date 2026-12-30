#!/usr/bin/env python3
import json
import os
import subprocess
import sys
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'skill-route-guard.py')


def decide(command, *flags):
    out = subprocess.run([sys.executable, HOOK, *flags], input=json.dumps({'tool_input': {'command': command}}),
                         capture_output=True, text=True, check=True).stdout
    return json.loads(out)['hookSpecificOutput']['permissionDecision'] if out else None


class SkillRouteGuard(unittest.TestCase):
    def test_asks(self):
        for c in ['git checkout -b feat origin/main', 'git -C repo switch -c feat',
                  'git switch --create feat', 'git worktree add ../wt -b feat',
                  'git branch feat', 'cd repo && gh pr create --draft --title x',
                  'GIT_TRACE=1 git checkout -B feat']:
            with self.subTest(c):
                self.assertEqual(decide(c), 'ask')

    def test_deny_mode(self):
        self.assertEqual(decide('gh pr create', '--deny'), 'deny')
        self.assertIsNone(decide('gh pr list', '--deny'))

    def test_argv_list_command(self):
        for argv in [['bash', '-lc', 'git switch -c feat'], ['gh', 'pr', 'create']]:
            with self.subTest(argv):
                out = subprocess.run([sys.executable, HOOK], input=json.dumps({'tool_input': {'command': argv}}),
                                     capture_output=True, text=True, check=True).stdout
                self.assertIn('"ask"', out)

    def test_ignores_calls_without_a_command(self):
        out = subprocess.run([sys.executable, HOOK], input=json.dumps({'tool_input': {'path': 'a.go'}}),
                             capture_output=True, text=True, check=True).stdout
        self.assertEqual(out, '')

    def test_allows(self):
        for c in ['git checkout main', 'git switch feat', 'git branch', 'git branch -d feat',
                  'git branch --show-current', 'git worktree list', 'git worktree remove ../wt',
                  'gh pr view 12', 'gh pr list', 'git push --set-upstream origin feat',
                  'echo "git branch feat"', '~/.agents/skills/branch/scripts/branch.sh -C repo feat']:
            with self.subTest(c):
                self.assertIsNone(decide(c))


if __name__ == '__main__':
    unittest.main()
