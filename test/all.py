#!/usr/bin/env python3
"""Run every test of hooks, skills and setup, side by side.

usage: test/all.py [hooks|skills|setup|agents|rules ...]

The Go guide has its own: go/scripts/test.sh. test/setup.sh runs the setup tests in a container.
Exit 0 = all passed. 1 = one failed; its output is printed. 2 = usage.
"""
import concurrent.futures
import glob
import os
import re
import subprocess
import sys
import time

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
LIMIT = 300


def setup():
    path, group = os.path.join(ROOT, 'test', 'setup_test.py'), None
    with open(path) as f:
        for line in f:
            found = re.match(r'class (\w+)\(unittest|    def (test_\w+)', line)
            group = found.group(1) or group if found else group
            if found and found.group(2):
                yield [sys.executable, path, '%s.%s' % (group, found.group(2))]


def scripts(pattern):
    for path in sorted(glob.glob(os.path.join(ROOT, pattern), recursive=True)):
        yield [sys.executable if path.endswith('.py') else 'bash', path]


GROUPS = {
    'hooks': lambda: scripts('hooks/*_test.py'),
    'skills': lambda: scripts('skills/**/scripts/test-*'),
    'setup': setup,
    'rules': lambda: scripts('test/rules_test.py'),
    'agents': lambda: ([sys.executable, os.path.join(ROOT, 'test', 'agents.py'), a] for a in ('claude', 'codex', 'goose')),
}


def run(command):
    began = time.time()
    try:
        r = subprocess.run(command, capture_output=True, text=True, timeout=LIMIT, stdin=subprocess.DEVNULL)
        code, out = r.returncode, r.stdout + r.stderr
    except subprocess.TimeoutExpired:
        code, out = 1, 'took longer than %d s' % LIMIT
    return command, code, out, time.time() - began


def main():
    names = sys.argv[1:] or list(GROUPS)
    if set(names) - set(GROUPS):
        print(__doc__.strip(), file=sys.stderr)
        return 2
    failed = 0
    commands = [c for name in names for c in GROUPS[name]()]
    commands.sort(key=lambda c: 'killed' not in c[-1])
    with concurrent.futures.ThreadPoolExecutor(max(2, (os.cpu_count() or 4) // 3)) as pool:
        for command, code, out, took in pool.map(run, commands):
            name = ' '.join(os.path.relpath(x, ROOT) if x.startswith(ROOT) else x for x in command[1:])
            print('%s %5.1fs %s' % ('ok  ' if code == 0 else 'FAIL', took, name), flush=True)
            if code:
                failed += 1
                print('     ' + '\n     '.join(out.strip().splitlines()[-25:]))
    print('%d of %d failed' % (failed, len(commands)) if failed else 'all %d passed' % len(commands))
    return 1 if failed else 0


if __name__ == '__main__':
    sys.exit(main())
