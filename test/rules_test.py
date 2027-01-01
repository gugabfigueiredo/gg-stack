#!/usr/bin/env python3
"""Check that RULES.md lists every check of this repo, and that each test it names is about its check.

usage: test/rules_test.py [repo]

A check is a rule of gocheck, a guard in hooks/, or a script called *check*, *guard*, *verify* or
*preflight* in go/scripts or a skill, or one named in OTHER_NAMES. Exit 0 = the table is right. 1 = it isn't; each fault is printed.
"""
import glob
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
ROW = re.compile(r'^\| (?P<rule>[^|]+) \| `(?P<check>[^`|]+)` \| (?P<effect>[^|]+) \| (?:`(?P<test>[^`|]+)`|none) \|$', re.M)
GOCHECK_RULE = re.compile(r'\bc\.add\([^"]*?"([a-z]+(?:-[a-z]+)*)"')
TEST_FILE = re.compile(r'(^|/)(test-[^/]+|[^/]+_test\.(py|go))$')
SCRIPT = re.compile(r'(check|guard|verify|preflight)')
NOT_A_RULE = {'check-overlap.sh': 'compares a proposed skill with those that exist'}
MENTION = {'go/gocheck/check_test.go': r'Rule: +"%s"'}
OTHER_NAMES = {'test-verdicts.py', 'plan-gate.sh', 'plan.sh'}


def read(*path):
    with open(os.path.join(*path), encoding='utf-8') as f:
        return f.read()


def checks(root):
    found = set(GOCHECK_RULE.findall(read(root, 'go', 'gocheck', 'check.go'))) | OTHER_NAMES
    for pattern in ('hooks/*-guard.py', 'go/scripts/*.sh', 'skills/*/scripts/*'):
        names = map(os.path.basename, glob.glob(os.path.join(root, pattern)))
        found |= {n for n in names if SCRIPT.search(n) and not n.startswith('test-')}
    return found - set(NOT_A_RULE)


def tests(root):
    """Give each test file here with its text, except this one and copies of other projects."""
    for folder, folders, files in os.walk(root):
        folders[:] = [f for f in folders if f not in ('.git', 'vendor', 'testdata', '__pycache__')]
        for name in files:
            path = os.path.relpath(os.path.join(folder, name), root)
            if TEST_FILE.search(path) and path != 'test/rules_test.py':
                yield path, read(root, path)


def mentions(check, path, text):
    return bool(re.search(MENTION.get(path, r'(?<![\w-])%s\b') % re.escape(check), text))


def faults(root):
    table = read(root, 'RULES.md').split('## Only in words')[0]
    rows = list(ROW.finditer(table))
    listed = [row['check'] for row in rows]
    lines = [line for line in table.splitlines() if line.startswith('| ') and not line.startswith('| Rule |')]
    if len(lines) != len(rows):
        yield 'RULES.md has %d rows in another form than | rule | `check` | effect | `test` or none |' % (len(lines) - len(rows))
    there = checks(root)
    for name in sorted(there - set(listed)):
        yield '%s checks something, but RULES.md has no row for it' % name
    for name in sorted(set(listed) - there):
        yield '%s has a row in RULES.md, but there is no such check' % name
    for name in sorted({n for n in listed if listed.count(n) > 1}):
        yield '%s has more than one row in RULES.md' % name
    known = dict(tests(root))
    for row in rows:
        if not row['test']:
            for path, text in known.items():
                if os.path.basename(path) != row['check'] and mentions(row['check'], path, text):
                    yield '%s is said to have no proof, but %s mentions it: name it there, or say why not' % (row['check'], path)
            continue
        if not TEST_FILE.search(row['test']):
            yield '%s is said to be proven by %s, which is not a test' % (row['check'], row['test'])
        elif not os.path.isfile(os.path.join(root, row['test'])):
            yield '%s is said to be proven by %s, which does not exist' % (row['check'], row['test'])
        elif not mentions(row['check'], row['test'], read(root, row['test'])):
            yield '%s does not mention %s, which it is said to prove' % (row['test'], row['check'])


if __name__ == '__main__':
    found = list(faults(sys.argv[1] if sys.argv[1:] else ROOT))
    print('\n'.join(found) or 'RULES.md lists every check')
    sys.exit(bool(found))
