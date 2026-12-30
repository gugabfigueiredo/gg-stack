#!/usr/bin/env python3
"""Self-test for find-sequences.py and the Goose adapter, on made-up sessions."""
import importlib.util
import json
import os
import sqlite3
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.dont_write_bytecode = True


def beside(folder, name):
    return folder / name


spec = importlib.util.spec_from_loader('found', None)
found = importlib.util.module_from_spec(spec)
found.__file__ = str(HERE / 'find-sequences.py')
exec(compile(beside(HERE, 'find-sequences.py').read_text(), 'find-sequences.py', 'exec'), found.__dict__)

MARK = {'mark': 'memory shortened'}
EDIT, LOOK, TEST = ('edit', ''), ('Bash', 'cd /w && cat a.go'), ('Bash', 'go test ./...')
NO_HIT = '(no output)\n\nCommand exited with code 1'


def session(*steps):
    """Turn (tool, command[, error]) steps into the adapter's lines, ten seconds apart."""
    lines = []
    for number, step in enumerate(steps):
        call = {'session': 's', 'at': number * 10}
        if step is MARK:
            call.update(MARK)
        else:
            tool, command, error = (*step, '')[:3]
            call.update(done=number * 10 + 5, tool=tool, input=command, error=error, thought='')
        lines.append(json.dumps(call))
    return found.sessions_from(lines)


def bad(step, error='boom'):
    return (*step, error)


def kinds(*steps):
    return [(s['kind'], s['result']) for s in session(*steps)['s']]


def two(*steps):
    one = session(*steps)['s']
    return {'a': one, 'b': one}


CASES = [
    ('cat behind a cd - should be a look', kinds(LOOK), [('shell look', 'ok')]),
    ('red tests - should not be a failure', kinds(bad(TEST, '--- FAIL')), [('tests', 'red')]),
    ('search without a hit - should not be a failure', kinds(('Bash', 'grep x a.go', NO_HIT)), [('shell look', 'ok')]),
    ('look that throws errors away - should not be a write', kinds(('Bash', 'ls x 2>/dev/null')), [('shell look', 'ok')]),
    ('heredoc into a file - should be a write', kinds(('Bash', 'cat > a.go << EOF\nx\nEOF')), [('shell write', 'ok')]),
    ('call stopped by a guard - should be refused', kinds(bad(EDIT, 'Tool call denied by policy hook')), [('edit', 'refused')]),
    ('failure, then a fallback - should show the way back and the time',
     [(f['next'], f['seconds']) for f in found.failures(session(bad(EDIT), bad(EDIT), LOOK), 1)[0][3]],
     [('edit ✗ → shell look', 25), ('shell look', 15)]),
    ('failure at the end - should say nothing worked',
     found.failures(session(bad(EDIT)), 1)[0][3][0]['next'], 'nothing worked yet'),
    ('fewer failures than asked for - should be left out', found.failures(session(bad(EDIT)), 2), []),
    ('three changes, tests red each time - should count three', found.red_rounds(session(*[EDIT, bad(TEST)] * 3)['s'])[0], 3),
    ('green tests in between - should start again',
     found.red_rounds(session(EDIT, bad(TEST), EDIT, TEST, EDIT, bad(TEST))['s'])[0], 1),
    ('red tests again without a change - should count one', found.red_rounds(session(EDIT, bad(TEST), bad(TEST))['s'])[0], 1),
    ('memory shortened - should show what came first and when code changed',
     found.restarts(session(EDIT, MARK, ('load_skill', ''), LOOK, EDIT)), [('load_skill → shell look → edit', 30)]),
    ('memory shortened again before a change - should have no time',
     found.restarts(session(MARK, LOOK, MARK, EDIT)), [('shell look', None), ('edit', 10)]),
    ('loop and its rotations - should be one row',
     len(found.sequences(two(*[LOOK, EDIT] * 6), 3)), 1),
    ('sequence in one session only - should be left out', found.sequences(session(*[LOOK, EDIT] * 6), 3), []),
    ('sequence across a memory shortening - should not count', found.sequences(two(*[LOOK, EDIT, MARK] * 4), 3), []),
]


def goose_rows(form):
    """Run the adapter on a small session file that also holds an unreadable neighbour."""
    with tempfile.TemporaryDirectory() as root:
        for name in ('good', 'broken'):
            folder = Path(root) / name / 'home/.local/share/goose/sessions'
            folder.mkdir(parents=True)
            (folder / 'sessions.db').write_text('not a database' * 100)
        path = Path(root) / 'good/home/.local/share/goose/sessions/sessions.db'
        path.unlink()
        db = sqlite3.connect(path)
        db.execute('create table messages (id integer primary key, session_id, content_json, created_timestamp, metadata_json)')
        call = {'type': 'toolRequest', 'id': '1', 'toolCall': {'value': {'name': 'shell', 'arguments': {'command': 'ls\ta'}}}}
        answer = {'type': 'toolResponse', 'id': '1', 'toolResult': {'value': {'isError': True, 'content': [{'text': 'no such file'}]}}}
        for at, content, metadata in ((50, call, {}), (100, {'type': 'thinking', 'thinking': 'look'}, {}), (100, call, {}),
                                      (103, answer, {}), (110, {'type': 'text', 'text': 'x'}, {'operations': {'compaction': {'request': True}}})):
            db.execute('insert into messages (session_id, content_json, created_timestamp, metadata_json) values (?, ?, ?, ?)',
                       ('7', json.dumps([content]), at, json.dumps(metadata)))
        db.commit()
        db.close()
        ran = subprocess.run([sys.executable, str(HERE.parent / 'agents/goose/calls.py'), form, '60'],
                             env={**os.environ, 'NOTICE_REPETITION_GOOSE': root}, capture_output=True, text=True)
        return ran.stdout.splitlines()


def main():
    rows = [json.loads(line) for line in goose_rows('--json')]
    CASES.append(('goose, as steps - should keep the error, the thought and the shortening',
                  [(r['session'], r.get('error'), r.get('thought'), r.get('mark')) for r in rows],
                  [('goose:good/7', 'no such file', 'look', None), ('goose:good/7', None, None, 'memory shortened')]))
    CASES.append(('goose, as rows - should escape tabs', goose_rows('--tsv'), ['Bash\tgoose:good/7\t100\tls\\ta\tls\\ta']))
    failed = 0
    for name, got, want in CASES:
        failed += got != want
        print(f'ok   {name}' if got == want else f'FAIL {name}\n     got  {got}\n     want {want}')
    print(f'{failed} FAILURES' if failed else 'ALL PASS')
    return bool(failed)


if __name__ == '__main__':
    sys.exit(main())
