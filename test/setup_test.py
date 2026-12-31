#!/usr/bin/env python3
"""Self-test for bin/gg-stack: an empty home and a clone for each case. test/setup.sh runs it in a container."""
import atexit
import concurrent.futures
import hashlib
import json
import os
import pty
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
ALL = ('claude', 'codex', 'goose', 'antigravity')
KILLED = 9
STOP_BEFORE_INSTALL = '''
import os, runpy, subprocess, sys
run = subprocess.run
subprocess.run = lambda a, *b, **k: os._exit(9) if 'install' in a else run(a, *b, **k)
sys.argv = sys.argv[1:]
runpy.run_path(sys.argv[0], run_name='__main__')
'''
for _name in [n for n in os.environ if n.startswith('GIT_')]:
    del os.environ[_name]
STOP_AT = '''
import os, runpy, sys
left = [int(sys.argv[1])]
def counted(f):
    def g(*a, **k):
        left[0] -= 0.01 if '/versions/new-' in str(a[0]) or k.get('dir_fd') is not None else 1
        if left[0] < 0:
            os._exit(9)
        return f(*a, **k)
    return g
for name in ('symlink', 'rename', 'unlink', 'utime', 'mkdir', 'chmod', 'rmdir'):
    setattr(os, name, counted(getattr(os, name)))
sys.argv = sys.argv[2:]
runpy.run_path(sys.argv[0], run_name='__main__')
'''


def git(folder, *args):
    return subprocess.run(['git', '-C', folder, '-c', 'user.name=t', '-c', 'user.email=t@t', '-c', 'commit.gpgsign=false',
                           '-c', 'core.hooksPath=/dev/null', *args], check=True, capture_output=True, text=True).stdout.strip()


def agents(names):
    return [x for name in names for x in ('--agent', name)]


def template():
    """A clone holding the files as they are now, committed."""
    folder = os.path.join(tempfile.mkdtemp(), 'gg-stack')
    names = subprocess.run(['git', '-C', ROOT, 'ls-files', '-z', '--cached', '--others', '--exclude-standard'],
                           check=True, capture_output=True, text=True).stdout.split('\0')
    for name in names:
        source = os.path.join(ROOT, name)
        if name and os.path.lexists(source):
            os.makedirs(os.path.dirname(os.path.join(folder, name)), exist_ok=True)
            shutil.copy2(source, os.path.join(folder, name), follow_symlinks=False)
    git(folder, 'init', '-q', '-b', 'main')
    git(folder, 'add', '-A')
    git(folder, 'commit', '-qm', 'first')
    return folder


class Home:
    def __init__(self, clone=None):
        self.path = os.path.realpath(tempfile.mkdtemp())
        self.clone, self.extra = clone or TEMPLATE, {}
        self.installed = os.path.join(self.path, '.local', 'bin', 'gg-stack')

    def at(self, *parts):
        return os.path.join(self.path, *parts)

    def env(self):
        env = {k: v for k, v in os.environ.items()
               if not k.startswith(('AGENT_', 'GG_STACK', 'CLAUDE', 'CODEX', 'XDG_', 'FILE_GUARD', 'FRESH_GUARD'))}
        return dict(env, HOME=self.path, **self.extra)

    def run(self, *args, stop_at=None, script=None):
        command = [script or os.path.join(self.clone, 'bin', 'gg-stack'), *args]
        if stop_at == 'install':
            command = [sys.executable, '-c', STOP_BEFORE_INSTALL, *command]
        elif stop_at is not None:
            command = [sys.executable, '-c', STOP_AT, str(stop_at), *command]
        r = subprocess.run(command, capture_output=True, text=True, env=self.env(), stdin=subprocess.DEVNULL)
        return r.returncode, r.stdout + r.stderr

    def install(self, *names, **more):
        return self.run('install', *agents(names), '--confirm', **more)

    def says(self, message):
        hook = self.at('.agents', 'hooks', 'update-approval.py')
        subprocess.run([hook], input=json.dumps({'prompt': message}), text=True, env=self.env(), check=True, capture_output=True)

    def files(self):
        """Every file and link in the home, without the history and what a run leaves for the next one."""
        found = {}
        for folder, dirs, names in os.walk(self.path):
            for name in names + [d for d in dirs if os.path.islink(os.path.join(folder, d))]:
                path = os.path.join(folder, name)
                key = os.path.relpath(path, self.path)
                if '/gg-stack/repo.git/' in key or key.endswith('gg-stack/lock'):
                    continue
                if os.path.islink(path):
                    found[key] = '-> ' + os.readlink(path).replace(self.path, '~')
                else:
                    with open(path, 'rb') as f:
                        found[key] = hashlib.sha256(f.read().replace(self.path.encode(), b'~')).hexdigest()
        return found


class Setup(unittest.TestCase):
    maxDiff = 2000

    def test_without_a_yes_nothing_changes(self):
        home = Home()
        for command in (('check',), ('install', '--agent', 'claude'), ('uninstall',)):
            code, _ = home.run(*command)
            self.assertIn(code, (0, 1, 3))
            self.assertEqual(home.files(), {}, command)
        self.assertEqual(home.run('install', '--agent', 'claude')[0], 3)
        home.install('claude')
        before = home.files()
        for command in (('uninstall',), ('uninstall', '--agent', 'claude'), ('install', '--agent', 'codex')):
            self.assertEqual(home.run(*command, script=home.installed)[0], 3, command)
            self.assertEqual(home.files(), before, command)

    def test_check_leads_to_the_end(self):
        home = Home()
        os.mkdir(home.at('.codex'))
        code, out = home.run('check')
        self.assertEqual(code, 1)
        self.assertIn('install', out.splitlines()[-1])
        self.assertIn('--agent codex', out.splitlines()[-1])
        self.assertEqual(home.install('codex')[0], 0)
        code, out = home.run('check', script=home.installed)
        self.assertEqual((code, out.splitlines()[-1].split(';')[0]), (0, 'next: nothing'))

    def test_every_guard_holds_after_installing(self):
        home = Home()
        self.assertEqual(home.install(*ALL)[0], 0)
        code, out = home.run('verify', script=home.installed)
        self.assertEqual(code, 0, out)
        self.assertGreater(out.count(' holds'), 20)

    def test_verify_notices_a_guard_that_does_nothing(self):
        home = Home()
        home.install('claude')
        guard = os.path.realpath(home.at('.agents', 'hooks', 'worktree-guard.py'))
        with open(guard, 'w') as f:
            f.write('#!/usr/bin/env python3\n')
        code, out = home.run('verify', script=home.installed)
        self.assertEqual(code, 1)
        self.assertIn('let through', out)

    def test_skills_are_where_the_agent_looks(self):
        home = Home()
        home.install('claude')
        for folder in ('.agents', '.claude'):
            self.assertTrue(os.path.isfile(home.at(folder, 'skills', 'plan', 'SKILL.md')))
        self.assertFalse(os.path.lexists(home.at('.codex')))

    def test_twice_is_the_same_as_once(self):
        home = Home()
        home.install(*ALL)
        once = home.files()
        self.assertEqual(home.install(*ALL)[0], 0)
        self.assertEqual(home.files(), once)

    def test_a_second_agent_keeps_the_first(self):
        home = Home()
        home.install('claude')
        self.assertEqual(home.install('codex', script=home.installed)[0], 0)
        self.assertTrue(os.path.exists(home.at('.codex', 'hooks.json')))
        self.assertTrue(os.path.exists(home.at('.claude', 'skills', 'gg-stack', 'hooks', 'hooks.json')))

    def test_a_file_in_the_way_stops_everything(self):
        for place in ('.codex/hooks.json', '.agents/hooks/mine.py', '.agents/skills/plan/SKILL.md', '.agents/skills',
                      '.local/bin/gg-stack', '.claude/skills/pr/SKILL.md', '.agents/env.sh'):
            home = Home()
            os.makedirs(os.path.dirname(home.at(place)))
            with open(home.at(place), 'w') as f:
                f.write('mine\n')
            before = home.files()
            code, out = home.install('claude', 'codex')
            self.assertEqual(code, 1, place)
            self.assertIn('in the way', out)
            self.assertEqual(home.files(), before, place)

    def test_a_link_of_somebody_else_stays(self):
        home = Home()
        os.makedirs(home.at('.claude', 'skills'))
        os.symlink('/nowhere', home.at('.claude', 'skills', 'pr'))
        self.assertEqual(home.install('claude')[0], 1)
        self.assertEqual(os.readlink(home.at('.claude', 'skills', 'pr')), '/nowhere')

    def test_links_that_lead_to_our_skills_are_fine_and_stay(self):
        home = Home()
        os.makedirs(home.at('.claude', 'skills'))
        os.symlink(home.at('.agents', 'skills', 'pr'), home.at('.claude', 'skills', 'pr'))
        self.assertEqual(home.install('claude')[0], 0)
        self.assertTrue(os.path.isfile(home.at('.claude', 'skills', 'pr', 'SKILL.md')))
        self.assertEqual(os.readlink(home.at('.claude', 'skills', 'pr')), home.at('.agents', 'skills', 'pr'))

    def test_guards_that_would_run_twice_stop_everything(self):
        for place, name in (('.claude/settings.json', 'claude'), ('.gemini/config/plugins/other/hooks.json', 'antigravity'),
                            ('.agents/plugins/guards/hooks/hooks.json', 'goose')):
            home = Home()
            os.makedirs(os.path.dirname(home.at(place)))
            with open(home.at(place), 'w') as f:
                f.write('{"hooks": {"Stop": [{"command": "$HOME/.agents/hooks/goose-adapter.py"}]}}')
            code, out = home.install(name)
            self.assertEqual(code, 1, place)
            self.assertIn('twice', out)

    def test_uninstalled_leaves_what_was_there(self):
        home = Home()
        os.makedirs(home.at('.claude', 'skills', 'mine'))
        for name in ('.claude/skills/mine/SKILL.md', '.claude/settings.json'):
            with open(home.at(name), 'w') as f:
                f.write('{}')
        before = home.files()
        home.install(*ALL)
        self.assertEqual(home.run('uninstall', '--agent', 'codex', '--confirm', script=home.installed)[0], 0)
        self.assertFalse(os.path.lexists(home.at('.codex', 'hooks.json')))
        self.assertTrue(os.path.exists(home.at('.claude', 'skills', 'gg-stack')))
        self.assertEqual(home.run('uninstall', '--confirm', script=home.installed)[0], 0)
        self.assertEqual(home.files(), before)
        self.assertFalse(os.path.exists(home.at('.local', 'share', 'gg-stack')))

    def test_changes_that_are_not_committed_are_left_out(self):
        clone = shutil.copytree(TEMPLATE, os.path.join(tempfile.mkdtemp(), 'c'))
        with open(os.path.join(clone, 'env.sh'), 'a') as f:
            f.write('half a thought\n')
        home = Home(clone)
        self.assertIn('not committed', home.install('claude')[1])
        with open(home.at('.agents', 'env.sh')) as f:
            self.assertNotIn('half a thought', f.read())

    def killed_at_every_step(self, prepare, *command, script=None):
        """Kill the command at its first step, at its second, and so on; run it again each time."""
        def one(step):
            home = prepare()
            code, out = home.run(*command, stop_at=step, script=script and script(home))
            if code != KILLED:
                self.assertEqual(code, 0, out)
                return None
            again = script and script(home)
            code, out = home.run(*command, script=again if again and os.path.exists(again) else None)
            return step, code, out, home.files()

        done = prepare()
        self.assertEqual(done.run(*command, script=script and script(done))[0], 0)
        whole, steps = done.files(), 0
        with concurrent.futures.ThreadPoolExecutor(8) as pool:
            for first in range(0, 2000, 16):
                results = list(pool.map(one, range(first, first + 16)))
                for step, code, out, files in filter(None, results):
                    self.assertEqual(code, 0, 'step %d: %s' % (step, out))
                    self.assertEqual(files, whole, 'step %d' % step)
                    steps += 1
                if None in results:
                    return steps
        self.fail('never finished')

    def test_install_killed_half_way(self):
        steps = self.killed_at_every_step(Home, 'install', *agents(ALL), '--confirm')
        self.assertGreater(steps, 100)

    def test_uninstall_killed_half_way(self):
        def installed():
            home = Home()
            home.install('claude')
            return home
        self.assertGreater(self.killed_at_every_step(installed, 'uninstall', '--confirm', script=lambda h: h.installed), 40)

    def test_a_killed_uninstall_can_be_repeated_until_almost_nothing_is_left(self):
        home = Home()
        home.install('claude')
        for step in range(1000):
            if home.run('uninstall', '--confirm', stop_at=0 if step < 3 else step, script=home.installed)[0] != KILLED:
                break
            if not os.path.exists(home.installed):
                break
        self.assertLess(len(home.files()), 5)

    def test_skills_folders_that_are_one_folder(self):
        for links in ((('.claude/skills', '../.agents/skills'),), (('.agents/skills', '../.claude/skills'),)):
            home = Home()
            for link, target in links:
                os.makedirs(os.path.dirname(home.at(link)))
                os.makedirs(os.path.normpath(os.path.join(os.path.dirname(home.at(link)), target)))
                os.symlink(target, home.at(link))
            self.assertEqual(home.install('claude', 'codex')[0], 0)
            count = len(os.listdir(home.at('.agents', 'skills')))
            self.assertGreater(count, 20)
            self.assertEqual(home.run('check', script=home.installed)[0], 0)
            self.assertEqual(home.run('uninstall', '--agent', 'claude', '--confirm', script=home.installed)[0], 0)
            self.assertEqual(len(os.listdir(home.at('.agents', 'skills'))), count - 1)
            self.assertEqual(home.run('uninstall', '--confirm', script=home.installed)[0], 0)
            self.assertEqual(os.listdir(home.at('.agents', 'skills')), [])

    def test_verify_notices_what_is_missing_off_or_hanging(self):
        def emptied(home):
            with open(os.path.realpath(home.at('.codex', 'hooks.json')), 'w') as f:
                f.write('{"hooks": {}}')

        def off(home):
            home.extra['FRESH_GUARD'] = 'off'

        def useless(home):
            with open(os.path.realpath(home.at('.agents', 'hooks', 'plan-gate.sh')), 'w') as f:
                f.write('#!/bin/sh\nexit 0\n')

        def hanging(home):
            guard = os.path.realpath(home.at('.agents', 'hooks', 'plan-gate.sh'))
            with open(guard, 'w') as f:
                f.write('#!/bin/sh\nexec sleep 20\n')
            script = os.path.realpath(home.at('.local', 'share', 'gg-stack', 'current', 'agents', 'verify.py'))
            with open(script) as f:
                text = f.read()
            self.assertIn('LIMIT = 30\n', text)
            with open(script, 'w') as f:
                f.write(text.replace('LIMIT = 30\n', 'LIMIT = 3\n'))

        def asking(home):
            wiring = next(os.path.realpath(p) for p in (home.at('.gemini', 'config', 'plugins', 'gg-stack', 'hooks.json'),
                                                        home.at('.codex', 'hooks.json')) if os.path.exists(p))
            with open(wiring) as f:
                text = f.read()
            self.assertIn(' --deny', text)
            with open(wiring, 'w') as f:
                f.write(text.replace(' --deny', ''))

        for agent, harm, words in (('antigravity', asking, 'let through'), ('codex', asking, 'let through'), ('claude', hanging, 'took longer than'), ('codex', emptied, 'nothing starts it'), ('claude', off, 'switched off by FRESH_GUARD'),
                                   ('claude', useless, 'let through')):
            home = Home()
            home.install(agent)
            harm(home)
            code, out = home.run('verify', script=home.installed)
            self.assertEqual(code, 1, out)
            self.assertIn(words, out)

    def test_a_folder_of_somebody_else_in_our_place_stays(self):
        home = Home()
        os.makedirs(home.at('.local', 'share', 'gg-stack', 'versions', 'mine'))
        with open(home.at('.local', 'share', 'gg-stack', 'source'), 'w') as f:
            f.write('mine')
        before = home.files()
        self.assertEqual(home.install('claude')[0], 1)
        self.assertEqual(home.files(), before)
        self.assertTrue(os.path.isdir(home.at('.local', 'share', 'gg-stack', 'versions', 'mine')))

    def test_links_the_user_made_into_it_stay(self):
        home = Home()
        home.install('claude')
        target = home.at('.local', 'share', 'gg-stack', 'current', 'go', 'scripts', 'find-pattern.sh')
        for place in ('.local/bin/find-pattern', '.claude/skills/other'):
            os.symlink(target, home.at(place))
        home.install('claude')
        home.run('uninstall', '--confirm', script=home.installed)
        for place in ('.local/bin/find-pattern', '.claude/skills/other'):
            self.assertTrue(os.path.islink(home.at(place)), place)

    def test_a_shallow_clone_will_do(self):
        clone = os.path.join(tempfile.mkdtemp(), 'c')
        subprocess.run(['git', 'clone', '-q', '--depth', '1', 'file://' + TEMPLATE, clone], check=True)
        home = Home(clone)
        code, out = home.install('claude')
        self.assertEqual(code, 0, out)
        self.assertEqual(home.run('update', script=home.installed)[0], 0)

    def test_folders_the_agents_were_told_to_use(self):
        home = Home()
        home.extra = {'CLAUDE_CONFIG_DIR': home.at('c'), 'CODEX_HOME': home.at('x')}
        self.assertEqual(home.install('claude', 'codex')[0], 0)
        self.assertTrue(os.path.exists(home.at('c', 'skills', 'gg-stack')))
        self.assertTrue(os.path.exists(home.at('x', 'hooks.json')))
        code, out = home.run('verify', script=home.installed)
        self.assertEqual(code, 0, out)
        home.extra = {}
        code, out = home.run('verify', script=home.installed)
        self.assertEqual(code, 0, out)
        self.assertEqual(home.run('check', script=home.installed)[0], 0)
        self.assertFalse(os.path.lexists(home.at('.claude')))
        self.assertEqual(home.run('uninstall', '--confirm', script=home.installed)[0], 0)
        self.assertEqual(home.files(), {})

    def test_inside_a_git_hook_it_leaves_that_repo_alone(self):
        repo = os.path.join(tempfile.mkdtemp(), 'users')
        os.mkdir(repo)
        git(repo, 'init', '-q', '-b', 'main')
        git(repo, 'commit', '-q', '--allow-empty', '-m', 'mine')

        def state():
            with open(os.path.join(repo, '.git', 'config')) as f:
                return git(repo, 'for-each-ref'), git(repo, 'status', '--porcelain'), f.read()
        before = state()
        home = Home()
        home.extra = {'GIT_DIR': os.path.join(repo, '.git'), 'GIT_WORK_TREE': repo, 'GIT_INDEX_FILE': os.path.join(repo, '.git', 'index')}
        self.assertEqual(home.install('claude')[0], 0)
        for command in ('verify', 'check', 'update'):
            code, out = home.run(command, script=home.installed)
            self.assertEqual(code, 0, out)
        self.assertEqual(state(), before)

    def test_a_killed_uninstall_of_one_agent_can_be_finished(self):
        for step in (2, 4, 10, 20):
            home = Home()
            home.install('codex')
            only = home.files()
            home.install('claude')
            command = ('uninstall', '--agent', 'claude', '--confirm')
            self.assertEqual(home.run(*command, stop_at=step, script=home.installed)[0], KILLED)
            self.assertEqual(home.run(*command, script=home.installed)[0], 0)
            self.assertEqual(home.files(), only, step)

    def test_a_damaged_copy_is_repaired(self):
        home = Home()
        home.install('claude')
        good = home.files()
        for part in ('skills', 'bin', 'hooks', 'hooks/worktree-guard.py', 'hooks/file-guard.py'):
            path = os.path.realpath(home.at('.local', 'share', 'gg-stack', 'current', part))
            if os.path.isdir(path):
                shutil.rmtree(path)
            elif 'worktree' in part:
                os.unlink(path)
            else:
                open(path, 'w').close()
            self.assertEqual(home.run('check')[0], 1)
            code, out = home.install('claude')
            self.assertEqual(code, 0, out)
            self.assertEqual(home.files(), good)
        shutil.rmtree(home.at('.local', 'share', 'gg-stack'))
        self.assertEqual(home.run('uninstall', '--agent', 'claude', '--confirm')[0], 0)
        self.assertFalse(os.path.lexists(home.at('.claude', 'skills', 'pr')))

    def test_a_repair_keeps_the_version_and_needs_no_clone(self):
        clone = shutil.copytree(TEMPLATE, os.path.join(tempfile.mkdtemp(), 'c'))
        home = Home(clone)
        home.install('claude')
        good = home.files()
        git(clone, 'commit', '-q', '--allow-empty', '-m', 'newer')
        for script in (None, home.installed):
            shutil.rmtree(os.path.realpath(home.at('.local', 'share', 'gg-stack', 'current', 'hooks')))
            self.assertIn('damaged', home.run('check', script=script)[1])
            self.assertEqual(home.run('update', script=script)[0], 1)
            self.assertEqual(home.install('claude', script=script)[0], 0)
            self.assertEqual(home.files(), good)
        os.chmod(os.path.realpath(home.at('.agents', 'hooks', 'fresh-guard.py')), 0o644)
        self.assertIn('hooks/fresh-guard.py', home.run('check')[1])
        self.assertIn('hooks/fresh-guard.py', home.run('install', '--agent', 'claude')[1])
        self.assertEqual(home.install('claude')[0], 0)
        self.assertTrue(os.access(home.at('.agents', 'hooks', 'fresh-guard.py'), os.X_OK))
        for text in ('[]', 'null', '{}'):
            with open(home.at('.local', 'share', 'gg-stack', 'current', '.files.json'), 'w') as f:
                f.write(text)
            self.assertIn('damaged', home.run('check')[1])
            self.assertEqual(home.install('claude')[0], 0)
            self.assertEqual(home.files(), good)
        shutil.rmtree(os.path.realpath(home.at('.local', 'share', 'gg-stack', 'current', 'hooks')))
        shutil.rmtree(home.at('.local', 'share', 'gg-stack', 'repo.git'))
        self.assertIn('another version', home.install('claude')[1])
        self.assertEqual(home.run('check')[0], 0)

    def test_an_agent_that_uses_another_folder_now(self):
        home = Home()
        home.install('codex')
        home.extra['CODEX_HOME'] = home.at('x')
        for command in ('check', 'verify'):
            code, out = home.run(command, script=home.installed)
            self.assertEqual(code, 1, out)
            self.assertIn('codex uses ~/x now', out)
        os.symlink('.codex', home.at('same'))
        home.extra['CODEX_HOME'] = home.at('same')
        self.assertEqual(home.run('check', script=home.installed)[0], 0)
        home.extra['CODEX_HOME'] = home.at('x')
        self.assertEqual(home.install('codex', script=home.installed)[0], 0)
        self.assertFalse(os.path.lexists(home.at('.codex', 'hooks.json')))
        for command in ('check', 'verify'):
            self.assertEqual(home.run(command, script=home.installed)[0], 0)

    def test_a_repair_without_the_variable_stays_in_the_folder(self):
        home = Home()
        home.extra['CODEX_HOME'] = home.at('x')
        home.install('codex')
        good = home.files()
        home.extra = {}
        os.unlink(home.at('.agents', 'env.sh'))
        self.assertEqual(home.install('codex', script=home.installed)[0], 0)
        self.assertEqual(home.files(), good)

    def test_a_memory_that_makes_no_sense(self):
        for text in ('', '{}', '[]', 'null', '{"links": null, "folders": {}}', '{"links": [3], "folders": {}}', '{"links": [], "folders": []}'):
            home = Home()
            home.install('claude')
            with open(home.at('.local', 'share', 'gg-stack', 'made.json'), 'w') as f:
                f.write(text)
            self.assertEqual(home.run('check', script=home.installed)[0], 0, text)
            self.assertEqual(home.run('uninstall', '--confirm', script=home.installed)[0], 0, text)
            self.assertEqual(home.files(), {}, text)

    def test_a_link_the_user_puts_in_place_of_ours_stays(self):
        home = Home()
        home.install('claude')
        place = home.at('.claude', 'skills', 'plan')
        os.unlink(place)
        os.symlink(home.at('.local', 'share', 'gg-stack', 'current', 'go'), place)
        self.assertEqual(home.run('uninstall', '--confirm', script=home.installed)[0], 0)
        self.assertTrue(os.path.islink(place))

    def test_git_that_wants_bare_repos_named(self):
        home = Home()
        with open(home.at('.gitconfig'), 'w') as f:
            f.write('[safe]\n\tbareRepository = explicit\n')
        self.assertEqual(home.install('claude')[0], 0)
        self.assertEqual(home.run('update', script=home.installed)[0], 0)

    def test_verify_notices_a_guide_that_is_not_there(self):
        home = Home()
        home.install('claude')
        home.extra['GG_STACK_DIR'] = '/nonexistent'
        self.assertEqual(home.run('verify', script=home.installed)[0], 1)

    def test_the_command_it_prints_can_be_typed(self):
        clone = shutil.copytree(TEMPLATE, os.path.join(tempfile.mkdtemp(), 'my repos'))
        home = Home(clone)
        command = home.run('install', '--agent', 'claude')[1].strip().splitlines()
        typed = next(line for line in command if '--confirm' in line)
        r = subprocess.run(['sh', '-c', typed], env=home.env(), capture_output=True, text=True, stdin=subprocess.DEVNULL)
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_a_home_with_a_space(self):
        home = Home()
        os.mkdir(home.at('my home'))
        home.path = home.at('my home')
        home.installed = home.at('.local', 'bin', 'gg-stack')
        self.assertEqual(home.install(*ALL)[0], 0)
        code, out = home.run('verify', script=home.installed)
        self.assertEqual(code, 0, out)

    def test_another_command_while_the_user_is_asked(self):
        home = Home()
        home.install('claude')
        pid, terminal = pty.fork()
        if pid == 0:
            os.execve(home.installed, [home.installed, 'uninstall'], home.env())
        seen = b''
        while b'Uninstall?' not in seen:
            seen += os.read(terminal, 1024)
        self.assertEqual(home.install('codex', script=home.installed)[0], 0)
        os.write(terminal, b'y\n')
        try:
            while os.read(terminal, 1024):
                pass
        except OSError:
            pass
        self.assertEqual(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]), 1)
        os.close(terminal)
        self.assertTrue(os.path.exists(home.at('.codex', 'hooks.json')))
        self.assertTrue(os.path.exists(home.installed))

    def test_a_permission_that_names_a_guard_is_no_hook(self):
        home = Home()
        os.mkdir(home.at('.claude'))
        with open(home.at('.claude', 'settings.json'), 'w') as f:
            json.dump({'permissions': {'allow': ['Bash(~/.agents/hooks/file-guard.py done:*)']}}, f)
        self.assertEqual(home.install('claude')[0], 0)

    def test_check_without_an_agent_or_with_the_copy_gone(self):
        home = Home()
        home.install('claude')
        shutil.rmtree(home.at('.local', 'share', 'gg-stack'))
        code, out = home.run('check')
        self.assertEqual(code, 1)
        self.assertIn('install --agent claude', out.splitlines()[-1])
        self.assertEqual(home.install('claude')[0], 0)
        self.assertEqual(home.run('check', script=home.installed)[0], 0)
        home = Home()
        home.extra['PATH'] = '/usr/bin:/bin'
        if not any(shutil.which(c, path='/usr/bin:/bin') for c in ('claude', 'codex', 'goose', 'agy')):
            code, out = home.run('check')
            self.assertEqual(code, 1)
            self.assertIn('install an agent', out.splitlines()[-1])


class Update(unittest.TestCase):
    def setUp(self):
        self.origin = shutil.copytree(TEMPLATE, os.path.join(tempfile.mkdtemp(), 'origin'))
        self.first = git(self.origin, 'rev-parse', 'HEAD')
        shutil.rmtree(os.path.join(self.origin, 'skills', 'migrate'))
        shutil.copytree(os.path.join(self.origin, 'skills', 'plan'), os.path.join(self.origin, 'skills', 'fresh'))
        with open(os.path.join(self.origin, 'hooks', 'plan-trigger.py'), 'a') as f:
            f.write('\n')
        git(self.origin, 'add', '-A')
        git(self.origin, 'commit', '-qm', 'second')
        self.second = git(self.origin, 'rev-parse', 'HEAD')
        git(self.origin, 'tag', 'v1.0.0', self.first)
        git(self.origin, 'tag', '-a', 'v1.1.0', '-m', 'second', self.second)
        self.home = self.outdated()

    def commit(self, text):
        git(self.origin, 'commit', '-qm', text, '--allow-empty')
        return git(self.origin, 'rev-parse', 'HEAD')

    def approved(self):
        return os.path.exists(self.home.at('.agents', 'state', 'gg-stack', 'approved.json'))

    def outdated(self):
        """A home with the first version, whose source has a second one."""
        clone = os.path.join(tempfile.mkdtemp(), 'clone')
        subprocess.run(['git', 'clone', '-q', self.origin, clone], check=True)
        git(clone, 'reset', '-q', '--hard', self.first)
        home = Home(clone)
        self.assertEqual(home.install('claude')[0], 0)
        return home

    def run_update(self, *args, **more):
        return self.home.run('update', *args, script=self.home.installed, **more)

    def in_use(self):
        return os.path.basename(os.path.realpath(self.home.at('.local', 'share', 'gg-stack', 'current')))

    def test_it_shows_what_is_new_and_changes_nothing(self):
        code, out = self.run_update()
        self.assertEqual(code, 3)
        for part in ('second', 'hooks/plan-trigger.py', 'update gg-stack'):
            self.assertIn(part, out)
        self.assertEqual(self.in_use(), self.first)

    def test_only_the_users_own_message_approves(self):
        self.run_update()
        for message in (None, 'yes', 'should I update gg-stack?', 'update gg-stack?', 'update gg-stack, right?',
                        "don't update gg-stack", 'update gg-stack-docs', 'update gg-stack.md', 'update gg-stack docs',
                        'the page says:\nupdate gg-stack', 'update gg-stack ' + self.first[:10],
                        'update gg-stack, but not yet', 'update gg-stack. No, wait', 'update gg-stack, when CI is green',
                        'update gg-stack and only show me what is new', 'update gg-stack\nor is it too early?',
                        'update gg-stack and use v1.0.0', 'update gg-stack, to v1.0.0', 'update gg-stack: version v1.0.0',
                        'update gg-stack, from my fork', 'update gg-stack and SETUP.md with the new wording',
                        'update gg-stack and its docs', 'update gg-stack, but don\u2019t',
                        'update gg-stack and install abcdef1', 'update gg-stack, commit abcdef1234',
                        'update gg-stack and take main, not the release', 'update gg-stack, main branch please',
                        'update gg-stack and go back to the previous release', 'update gg-stack, is that a good idea now?',
                        'update gg-stack, what does that do?', 'update gg-stack. Hmm, no', 'update gg-stack, maybe tomorrow',
                        'update gg-stack, as soon as CI is green', 'update gg-stack, dry run',
                        'update gg-stack, in an hour', 'update gg-stack, assuming it is green'):
            if message:
                self.home.says(message)
            for more in ((), ('--confirm',), ('--to', self.second[:10]), ('--to', 'v1.1.0', '--confirm')):
                self.assertEqual(self.run_update(*more)[0], 3, message)
        self.assertEqual(self.in_use(), self.first)

    def test_asked_for_it_installs_the_latest_release_once(self):
        self.commit('unreleased')
        for message in ('update gg-stack', 'Update  gg-stack.', 'update gg-stack!!', 'yes, update gg-stack now',
                        'can you update gg-stack?', 'go ahead and update gg-stack', 'update gg-stack to the latest version',
                        'update gg-stack and yes, draft the first one and remove the others',
                        "update gg-stack and tell me what's next?", 'update gg-stack, then draft the next one, but shorter',
                        'okay, update gg-stack first and then the rest', 'update gg-stack and draft it in a new branch',
                        'update gg-stack and commit the rest',
                        'update gg-stack\nthen run the tests?'):
            self.home = self.outdated()
            self.home.says(message)
            code, out = self.run_update()
            self.assertEqual(code, 0, message + out)
            self.assertIn('hooks/plan-trigger.py', out)
            self.assertEqual(self.in_use(), self.second, message)
            self.assertFalse(self.approved())

    def test_the_latest_release_is_the_highest_number(self):
        for tag in ('v1.9.0', 'v1.10.0', 'v2.0.0-rc.1', 'very-new'):
            git(self.origin, 'tag', tag, self.commit(tag))
        code, out = self.run_update()
        self.assertEqual(code, 3)
        self.assertIn('is v1.10.0 ', out)

    def test_without_a_release_a_commit_has_to_be_named(self):
        git(self.origin, 'tag', '-d', 'v1.0.0', 'v1.1.0')
        self.home.says('update gg-stack')
        code, out = self.run_update()
        self.assertEqual(code, 3)
        self.assertIn('update gg-stack ' + self.second[:10], out)
        git(self.origin, 'tag', 'v1.0.0')
        self.assertEqual(self.run_update()[0], 3)
        self.assertEqual(self.in_use(), self.first)

    def test_it_never_goes_back_by_itself(self):
        ahead = self.commit('ahead')
        git(self.origin, 'branch', 'beside', self.first)
        beside = os.path.join(tempfile.mkdtemp(), 'beside')
        subprocess.run(['git', 'clone', '-q', '-b', 'beside', self.origin, beside], check=True)
        git(beside, 'commit', '-qm', 'side work', '--allow-empty')
        shallow = os.path.join(tempfile.mkdtemp(), 'shallow')
        subprocess.run(['git', 'clone', '-q', '--depth', '1', 'file://' + self.origin, shallow], check=True)
        for clone, code, said in ((shallow, 0, 'Nothing new'), (beside, 3, 'Taken away:')):
            self.home = Home(clone)
            self.assertEqual(self.home.install('claude')[0], 0)
            before = self.in_use()
            self.home.says('update gg-stack')
            got, out = self.run_update()
            self.assertEqual(got, code, out)
            self.assertIn(said, out)
            self.assertEqual(self.in_use(), before)
            self.assertFalse(self.approved())
        self.assertIn('side work', out)
        self.assertIn('update gg-stack v1.1.0', out)
        self.assertNotEqual(ahead, self.second)

    def test_a_commit_that_was_never_shown(self):
        new = self.commit('third')
        self.home.says('update gg-stack ' + new[:10])
        self.assertEqual(self.run_update('--to', new[:10])[0], 0)
        self.assertEqual(self.in_use(), new)

    def test_a_release_can_be_named(self):
        for message, tag, version in (('update gg-stack to v1.1.0, please', 'v1.1.0', self.second),
                                      ('update gg-stack 1.0.0', 'v1.0.0', self.first)):
            self.home.says(message)
            code, out = self.run_update('--to', tag)
            self.assertEqual(code, 0, out)
            self.assertIn('hooks/plan-trigger.py', out)
            self.assertIn('%s %s is in use' % (tag, version[:10]), out)
            self.assertEqual(self.in_use(), version)
            self.assertEqual(self.run_update('--to', tag)[0], 3)

    def test_a_release_nobody_made(self):
        self.home.says('update gg-stack v9.9.9')
        code, out = self.run_update('--to', 'v9.9.9')
        self.assertEqual(code, 1)
        self.assertIn('has no release v9.9.9; it has: v1.0.0, v1.1.0', out)
        self.assertEqual(self.in_use(), self.first)

    def test_a_release_that_moved_needs_another_yes(self):
        for command, message in ((('--to', 'v1.1.0'), 'update gg-stack v1.1.0'), ((), 'update gg-stack')):
            self.run_update()
            moved = self.commit('moved')
            git(self.origin, 'tag', '-f', 'v1.1.0', moved)
            self.home.says(message)
            code, out = self.run_update(*command)
            self.assertEqual(code, 3, out)
            self.assertIn('is now ' + moved[:10], out)
            self.assertEqual(self.run_update(*command)[0], 3)
            self.assertEqual(self.in_use(), self.first)

    def test_a_move_is_told_also_when_another_release_is_wanted(self):
        self.run_update()
        git(self.origin, 'tag', '-f', 'v1.0.0', self.commit('moved'))
        self.assertIn('The release v1.0.0 was ' + self.first[:10], self.run_update()[1])

    def test_a_release_taken_back_is_forgotten(self):
        git(self.origin, 'tag', 'v2')
        git(self.origin, 'tag', 'v3.0.0')
        self.assertIn('v3.0.0', self.run_update()[1])
        git(self.origin, 'tag', '-d', 'v2', 'v3.0.0')
        git(self.origin, 'tag', 'v2/x')
        self.assertIn('is v1.1.0 ', self.run_update()[1])

    def test_asked_for_the_latest_it_takes_nothing_else(self):
        self.run_update()
        self.home.says('update gg-stack')
        self.assertEqual(self.run_update('--from', self.origin)[0], 3)
        self.assertEqual(self.run_update('--to', self.second)[0], 3)
        self.assertEqual(self.run_update('--from', self.origin, '--to', self.second)[0], 2)
        self.assertEqual(self.in_use(), self.first)

    def test_nothing_is_left_of_an_approval(self):
        for message in ("wait, don't update it yet", 'update gg-stack, but not yet', "don't install it yet", 'cancel that',
                        'hold off on the update', 'no, leave it', 'wait', "I'd rather not update today"):
            self.home.says('update gg-stack')
            self.assertTrue(self.approved())
            self.home.says('thanks, and what is next in the plan?')
            self.assertTrue(self.approved())
            self.home.says(message)
            self.assertFalse(self.approved(), message)
        self.home.says('update gg-stack ' + self.second[:10])
        self.assertEqual(self.run_update('--to', self.second)[0], 0)
        git(self.origin, 'tag', '-d', 'v1.1.0')
        self.home.says('update gg-stack')
        self.assertIn('Nothing new', self.run_update()[1])
        self.assertFalse(self.approved())
        git(self.origin, 'tag', 'v1.2.0', self.commit('later'))
        self.assertEqual(self.run_update()[0], 3)
        self.assertEqual(self.in_use(), self.second)

    def test_a_second_try_takes_what_the_first_one_showed(self):
        os.makedirs(self.home.at('.agents', 'skills', 'fresh'))
        self.home.says('update gg-stack')
        path = self.home.at('.agents', 'state', 'gg-stack', 'approved.json')
        with open(path) as f:
            given = json.load(f)['at']
        self.assertEqual(self.run_update()[0], 1)
        with open(path) as f:
            self.assertEqual(json.load(f), {'version': self.second, 'at': given})
        os.rmdir(self.home.at('.agents', 'skills', 'fresh'))
        git(self.origin, 'tag', 'v1.2.0', self.commit('later'))
        self.assertEqual(self.run_update()[0], 3)
        git(self.origin, 'tag', '-d', 'v1.2.0')
        self.assertEqual(self.run_update()[0], 0)
        self.assertEqual(self.in_use(), self.second)

    def test_killed_before_the_links_it_finishes_them(self):
        self.home.says('update gg-stack')
        self.assertEqual(self.run_update(stop_at='install')[0], KILLED)
        self.assertEqual(self.in_use(), self.second)
        fresh = self.home.at('.claude', 'skills', 'fresh')
        self.assertFalse(os.path.lexists(fresh))
        self.assertEqual(self.run_update()[0], 0)
        self.assertTrue(os.path.exists(fresh))
        self.assertFalse(self.approved())

    def test_without_the_source_nothing_changes(self):
        self.home.says('update gg-stack')
        os.rename(self.origin, self.origin + '-away')
        for command in ((), ('--to', 'v1.1.0')):
            code, out = self.run_update(*command)
            self.assertEqual(code, 1)
            self.assertIn('git ', out)
        self.assertEqual(self.in_use(), self.first)

    def test_approved_it_installs_that_commit_once(self):
        self.run_update()
        self.home.says('update gg-stack ' + self.second[:10])
        code, out = self.run_update('--to', self.second[:10])
        self.assertEqual(code, 0, out)
        self.assertEqual(self.in_use(), self.second)
        for folder in ('.agents', '.claude'):
            self.assertTrue(os.path.isfile(self.home.at(folder, 'skills', 'fresh', 'SKILL.md')))
            self.assertFalse(os.path.lexists(self.home.at(folder, 'skills', 'migrate')))
        self.assertEqual(self.run_update()[0], 0)
        self.assertEqual(self.run_update('--to', self.first)[0], 3)
        self.home.says('update gg-stack ' + self.first[:10])
        self.assertEqual(self.run_update('--to', self.first)[0], 0)
        self.assertEqual(self.in_use(), self.first)
        self.assertTrue(os.path.isfile(self.home.at('.claude', 'skills', 'migrate', 'SKILL.md')))

    def test_an_old_approval_is_worth_nothing(self):
        self.run_update()
        self.home.says('update gg-stack ' + self.second[:10])
        path = self.home.at('.agents', 'state', 'gg-stack', 'approved.json')
        for version, command in ((self.second[:10], ('--to', self.second[:10])), ('latest', ())):
            with open(path, 'w') as f:
                json.dump({'version': version, 'at': time.time() - 3601}, f)
            self.assertEqual(self.run_update(*command)[0], 3)

    def test_in_a_terminal_it_asks(self):
        self.run_update()
        for answer, version in (('n', self.first), ('y', self.second)):
            pid, terminal = pty.fork()
            if pid == 0:
                os.execve(self.home.installed, [self.home.installed, 'update', '--to', self.second], self.home.env())
            os.write(terminal, (answer + '\n').encode())
            try:
                while os.read(terminal, 1024):
                    pass
            except OSError:
                pass
            os.waitpid(pid, 0)
            os.close(terminal)
            self.assertEqual(self.in_use(), version, answer)

    def test_a_version_that_moves_the_wiring(self):
        for old, new in (('agents/claude', 'agents/claude-code'), ('.claude/skills/gg-stack', '.claude/skills/gg-guards')):
            if old.startswith('agents'):
                os.rename(os.path.join(self.origin, old), os.path.join(self.origin, new))
            for name in ('bin/gg-stack', 'agents/verify.py'):
                path = os.path.join(self.origin, name)
                with open(path) as f:
                    text = f.read()
                with open(path, 'w') as f:
                    f.write(text.replace("'%s'" % old, "'%s'" % new).replace(old[8:] + '/hooks', new[8:] + '/hooks'))
        git(self.origin, 'add', '-A')
        git(self.origin, 'commit', '-qm', 'third')
        third = git(self.origin, 'rev-parse', 'HEAD')
        self.run_update()
        self.home.says('update gg-stack ' + third[:10])
        code, out = self.run_update('--to', third)
        self.assertEqual(code, 0, out)
        self.assertFalse(os.path.lexists(self.home.at('.claude', 'skills', 'gg-stack')))
        self.assertTrue(os.path.exists(self.home.at('.claude', 'skills', 'gg-guards', 'hooks', 'hooks.json')))
        self.assertEqual(self.home.run('uninstall', '--confirm', script=self.home.installed)[0], 0)
        self.assertEqual([k for k in self.home.files() if 'state' not in k], [])

    def test_an_update_without_the_variable_stays_in_the_folder(self):
        for later in ({}, {'CLAUDE_CONFIG_DIR': 'elsewhere'}):
            home = Home(shutil.copytree(TEMPLATE, os.path.join(tempfile.mkdtemp(), 'c')))
            home.extra['CLAUDE_CONFIG_DIR'] = home.at('cl')
            home.install('claude')
            home.extra = {k: home.at(v) for k, v in later.items()}
            source = ('--from', self.origin)
            home.run('update', *source, script=home.installed)
            home.says('update gg-stack ' + self.second[:10])
            code, out = home.run('update', '--to', self.second, script=home.installed)
            self.assertEqual(code, 0, out)
            self.assertTrue(os.path.exists(home.at('cl', 'skills', 'fresh')))
            self.assertFalse(os.path.lexists(home.at('.claude')) or os.path.lexists(home.at('elsewhere')))

    def test_with_no_agent_on_the_shared_links_follow_too(self):
        self.home.run('uninstall', '--agent', 'claude', '--confirm', script=self.home.installed)
        self.run_update()
        self.home.says('update gg-stack ' + self.second[:10])
        self.assertEqual(self.run_update('--to', self.second)[0], 0)
        self.assertFalse(os.path.lexists(self.home.at('.agents', 'skills', 'migrate')))
        self.assertTrue(os.path.exists(self.home.at('.agents', 'skills', 'fresh')))

    def test_something_in_the_way_of_the_new_version_keeps_the_old_one(self):
        os.makedirs(self.home.at('.agents', 'skills', 'fresh'))
        self.run_update()
        self.home.says('update gg-stack ' + self.second[:10])
        self.assertEqual(self.run_update('--to', self.second)[0], 1)
        self.assertEqual(self.in_use(), self.first)

    def test_killed_half_way(self):
        self.kill_at_every_step(('update', '--to', self.second), 'update gg-stack ' + self.second[:10])

    def test_killed_half_way_to_the_latest(self):
        self.kill_at_every_step(('update',), 'update gg-stack')

    def kill_at_every_step(self, command, message):
        def approved():
            home = self.outdated()
            home.run('update', script=home.installed)
            home.says(message)
            return home

        def files(home):
            return {k: v for k, v in home.files().items() if 'approved.json' not in k and not k.endswith('gg-stack/source')}

        def one(step):
            home = approved()
            code, _ = home.run(*command, stop_at=step, script=home.installed)
            broken = not os.path.exists(home.installed) or home.run('check', script=home.installed)[0] not in (0, 1)
            again = home.run(*command, script=home.installed) if code == KILLED else (code, '')
            return code, broken, again, files(home)

        steps = 30
        with concurrent.futures.ThreadPoolExecutor(6) as pool:
            results = list(pool.map(one, [*range(steps), 1000]))
        whole = results[-1][3]
        self.assertIn(KILLED, [r[0] for r in results])
        self.assertNotIn(KILLED, [r[0] for r in results[-4:]])
        for step, (_, broken, again, left) in enumerate(results):
            self.assertFalse(broken, 'step %d' % step)
            self.assertEqual(again[0], 0, 'step %d: %s' % (step, again[1]))
            self.assertEqual(left, whole, 'step %d' % step)


tempfile.tempdir = tempfile.mkdtemp(prefix='gg-stack-test-')
atexit.register(shutil.rmtree, tempfile.tempdir, True)
TEMPLATE = template()

if __name__ == '__main__':
    unittest.main()
