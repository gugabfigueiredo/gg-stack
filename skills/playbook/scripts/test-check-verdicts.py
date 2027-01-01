#!/usr/bin/env python3
"""Run check-verdicts.py on the playbooks here, and on copies with one thing wrong."""
import os
import shutil
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.realpath(__file__))
SKILLS = os.path.join(HERE, '..', '..')
TERSE, NEW_TERSE = 'bug-fix/SKILL.md', 'build-new/SKILL.md'
PROSE, NEW_PROSE = 'playbook/variants/bug-fix/prose.md', 'playbook/variants/build-new/prose.md'
MERMAID = 'playbook/variants/bug-fix/mermaid.md'
WRONG = [
    ('old word outside the report', TERSE, 'one thing needed. No answer: Not done.', 'one thing needed. No answer: Not fixed.'),
    ('old word in a step', TERSE, 'verdict Partly.', 'verdict Not proven.'),
    ('old word, terse', NEW_TERSE, 'Verdict Partly or Not done.', 'Verdict Partly or Not built.'),
    ('old word, prose', NEW_PROSE, '**Partly** or **Not done**', '**Partly** or **Not built**'),
    ('fourth verdict in the report', TERSE, 'or the open question).', 'or the open question); Blocked: waits.'),
    ('fourth verdict in the record', TERSE, 'Done / Partly / Not done, what', 'Done / Partly / Not done / Blocked, what'),
    ('fourth verdict in the record, prose', PROSE, 'Partly | Not done>', 'Partly | Not done | Blocked>'),
    ('no first line, terse', TERSE, 'First line, `Verdict: ` + one of:', 'Say one of:'),
    ('no first line, prose', PROSE, 'The first line is `Verdict: ` and', 'Say'),
    ('no first line, mermaid', MERMAID, 'first line: Verdict', 'verdict'),
    ('other word, mermaid', MERMAID, '([Partly +', '([Not proven +'),
    ('other word, prose', NEW_PROSE, '- **Partly**:', '- **Half**:'),
]
FINE = [
    ('as it is', TERSE, '# bug-fix', '# bug-fix'),
    ('another bullet sign', PROSE, '- **Done**:', '* **Done**:'),
    ('quotes in a diagram', MERMAID, '([Done])', '(["Done"])'),
    ('a bracket after a semicolon', TERSE, 'before/after output, not checked.', 'before/after output; Fix (files), not checked.'),
]


def answer(file, old, new):
    with tempfile.TemporaryDirectory() as folder:
        skills = shutil.copytree(SKILLS, os.path.join(folder, 'skills'))
        path = os.path.join(skills, file)
        with open(path, encoding='utf-8') as f:
            text = f.read()
        if old not in text:
            return 'nothing to change: %r is not in %s' % (old, file)
        with open(path, 'w', encoding='utf-8') as f:
            f.write(text.replace(old, new, 1))
        return subprocess.run([sys.executable, os.path.join(HERE, 'check-verdicts.py'), skills],
                              capture_output=True, text=True).returncode


failed = 0
for want, cases in ((1, WRONG), (0, FINE)):
    for name, *change in cases:
        got = answer(*change)
        failed += got != want
        print('%s  %s%s' % ('PASS' if got == want else 'FAIL', name, '' if got == want else ' (%s, want %s)' % (got, want)))
sys.exit(bool(failed))
