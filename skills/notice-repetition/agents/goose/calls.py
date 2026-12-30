"""Goose adapter: read tool calls from Goose's session files.

usage: calls.py --tsv|--json <cutoff-epoch>

--tsv   one row per call, for find-repetition.sh
--json  one object per call in order, with its error and the thought before it, for find-sequences.py

Env:
  NOTICE_REPETITION_GOOSE  a sessions.db, or a folder to search for them
                           (default: ~/.local/share/goose/sessions/sessions.db)

Reads a copy, so a running session isn't disturbed. A file it can't read is named on stderr and skipped.
"""
import json
import os
import shutil
import sqlite3
import sys
import tempfile
from pathlib import Path

DEFAULT = Path.home() / '.local/share/goose/sessions/sessions.db'
NAMES = {'shell': 'Bash', 'developer__shell': 'Bash'}
SAMPLE = 300


def session_files():
    source = Path(os.environ.get('NOTICE_REPETITION_GOOSE') or DEFAULT)
    if source.is_dir():
        return [(str(p.relative_to(source)).split('/home/')[0], p) for p in sorted(source.glob('**/goose/sessions/sessions.db'))]
    return [('', source)] if source.exists() else []


def messages(path):
    with tempfile.TemporaryDirectory() as place:
        for end in ('', '-wal'):
            if Path(f'{path}{end}').exists():
                shutil.copyfile(f'{path}{end}', f'{place}/s.db{end}')
        db = sqlite3.connect(f'{place}/s.db')
        try:
            return db.execute('select session_id, content_json, created_timestamp, metadata_json '
                              'from messages order by session_id, id').fetchall()
        finally:
            db.close()


def is_shortening(metadata):
    return bool(json.loads(metadata or '{}').get('operations', {}).get('compaction', {}).get('request'))


def error_of(result):
    """Return why the call failed, or an empty string."""
    value = result.get('value')
    parts = value.get('content', []) if isinstance(value, dict) else []
    text = ''.join(p.get('text', '') for p in parts if isinstance(p, dict))
    failed = result.get('status') == 'error' or isinstance(value, dict) and value.get('isError')
    return (str(result.get('error') or '') + text or 'failed') if failed else ''


def new_call(session, at, part, thought):
    value = part.get('toolCall', {}).get('value') or {}
    given = value.get('arguments') or {}
    name = value.get('name', 'unreadable call')
    return {'session': session, 'at': at, 'done': at, 'tool': NAMES.get(name, name), 'given': given,
            'input': str(given.get('command', '')) if name in NAMES else '', 'error': '', 'thought': thought}


def calls_in(name, path):
    found, waiting, thoughts = [], {}, {}
    for number, content, at, metadata in messages(path):
        session = f'goose:{name}/{number}' if name else f'goose:{number}'
        if is_shortening(metadata):
            found.append({'session': session, 'at': at, 'mark': 'memory shortened'})
        for part in json.loads(content):
            kind = part.get('type')
            if kind == 'thinking':
                thoughts[session] = part.get('thinking', '')
            elif kind == 'toolRequest':
                call = new_call(session, at, part, thoughts.pop(session, ''))
                waiting[session, part.get('id')] = call
                found.append(call)
            elif kind == 'toolResponse' and (session, part.get('id')) in waiting:
                call = waiting.pop((session, part.get('id')))
                call.update(done=at, error=error_of(part.get('toolResult') or {}))
    return found


def tsv(call):
    sample = call['input'] or json.dumps(call['given'])[:SAMPLE]
    fields = (call['tool'], call['session'], str(int(call['at'])), call['input'], sample)
    return '\t'.join(f.replace('\\', '\\\\').replace('\t', '\\t').replace('\r', '\\r').replace('\n', '\\n') for f in fields)


def main(argv):
    if len(argv) != 2 or argv[0] not in ('--tsv', '--json') or not argv[1].isdigit():
        sys.exit(__doc__)
    for name, path in session_files():
        try:
            calls = calls_in(name, path)
        except (OSError, ValueError, sqlite3.Error) as err:
            print(f'notice-repetition: skipped {path}: {err}', file=sys.stderr)
            continue
        for call in calls:
            if call['at'] < int(argv[1]):
                continue
            if argv[0] == '--json':
                print(json.dumps(call))
            elif 'tool' in call:
                print(tsv(call))


if __name__ == '__main__':
    main(sys.argv[1:])
