#!/usr/bin/env python3
"""Check that every form of every playbook ends with the same three verdicts.

usage: check-verdicts.py [skills folder]

Exit 0 = they do. 1 = a form lacks one, or has a verdict of its own; each is printed.
"""
import glob
import os
import re
import sys

VERDICTS = ['Done', 'Partly', 'Not done']
RECORD = re.compile(r'^ *Verdict: +<?Done (?:/|\|) Partly (?:/|\|) Not done(?:>|,)', re.M)
OTHER = re.compile(r'\bNot (?:fixed|proven|built|verified)\b|\b[Vv]erdict(?: is)?:? \**(?!Done|Partly|Not done)[A-Z]\w+')
FIRST_LINE = re.compile(r'[Ff]irst line(?: is|,|:)? `?Verdict\b')
ENDINGS = {
    'prose': re.compile(r'^[-*] \*\*([^*]+)\*\*:', re.M),
    'mermaid': re.compile(r'\(\["?([^\]+"]+?)(?: \+[^\]]*)?"?\]\)'),
    'terse': re.compile(r'(?:one of:|;) ([A-Z][a-z]+(?: [a-z]+)?)(?: \(|:)'),
}
REPORT = re.compile(r'^#+ \d+\.? Report\n(.*?)(?=^#+ |\Z)|subgraph S\d+\[\d+ REPORT\]\n(.*?)^  end$', re.M | re.S)


def faults(form, text):
    report = REPORT.search(text)
    ending = next(filter(None, report.groups())) if report else ''
    if form == 'terse':
        ending = ''.join(line for line in ending.splitlines() if 'one of:' in line)
    found = ENDINGS[form].findall(ending)
    if found != VERDICTS:
        yield 'its report ends with %s, not with %s' % (found or 'nothing', VERDICTS)
    if not FIRST_LINE.search(ending):
        yield 'its report does not say that the verdict is the first line'
    for other in OTHER.findall(text):
        yield 'it has another verdict: ' + other
    if not RECORD.search(text):
        yield 'its record has no line with the three verdicts'


def check(skills):
    names = sorted(map(os.path.basename, glob.glob(os.path.join(skills, 'playbook', 'variants', '*'))))
    if not names:
        yield 'no playbook found in ' + skills
    for name in names:
        variants = os.path.join(skills, 'playbook', 'variants', name)
        for form, path in (('prose', os.path.join(variants, 'prose.md')), ('mermaid', os.path.join(variants, 'mermaid.md')),
                           ('terse', os.path.join(skills, name, 'SKILL.md'))):
            with open(path, encoding='utf-8') as f:
                for fault in faults(form, f.read()):
                    yield '%s, %s: %s' % (name, form, fault)


if __name__ == '__main__':
    here = os.path.dirname(os.path.realpath(__file__))
    found = list(check(sys.argv[1] if sys.argv[1:] else os.path.join(here, '..', '..')))
    print('\n'.join(found) or 'every playbook has the three verdicts')
    sys.exit(bool(found))
