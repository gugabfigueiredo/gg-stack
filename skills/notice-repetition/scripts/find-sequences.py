#!/usr/bin/env python3
"""Show what agents do in a row, and why it might be: procedure, failure with a fallback, or a loop.

usage: find-sequences.py [--window=7d] [--min-count=3]

Reads every agent adapter that has a steps.sh (agents/<name>/steps.sh <cutoff-epoch>). Prints:
  1. what failed, what came next until something worked, and how long that took
  2. sessions that kept changing code while the tests stayed red
  3. what agents do first after their memory was shortened, and how long until they change code
  4. sequences that come back, and how often a step in them failed

It gives no verdict. A sequence may be a good procedure; the reader decides.
"""
import json
import re
import subprocess
import sys
import time
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

AGENTS = Path(__file__).resolve().parent.parent / 'agents'
UNITS = {'d': 86400, 'h': 3600, 'm': 60}
LENGTHS = (5, 4, 3)
MIN_SESSIONS = 2
RED_ROUNDS = 3
SHOWN = 12
CHAIN = 6
OPENING = 5
CHANGE_TO = re.compile(r'^\s*(?:cd\s+\S+\s*(?:&&|;)\s*)+')
TESTS = re.compile(r'\b(go (test|run)|pytest|unittest|cargo test|jest|vitest|npm (run )?test|go-test\.sh)\b')
WRITES = re.compile(r'<<|\bsed\s+-\w*i|\btee\s|(?<![0-9&])>>?\s*(?!/dev/null|&)\S')
LOOKS = re.compile(r'^\s*(cat|sed|head|tail|grep|rg|ls|find|awk|wc|tree|pwd)\b')
CHANGES = {'edit', 'write', 'shell write', 'text_editor', 'developer__text_editor', 'Edit', 'Write'}
REFUSED = re.compile(r'denied by policy|Hook .*blocked|refused', re.I)
NOTHING_FOUND = re.compile(r'^\s*\(no output\)\s*Command exited with code 1\s*$')
DETAIL = re.compile(r"""(['"`]).*?\1|\S*/\S*|\d+""", re.S)


def kind_of(call):
    """Name a call by what it is for, so that cat, sed -n and head count as one."""
    if call['tool'] != 'Bash':
        return call['tool']
    command = CHANGE_TO.sub('', call['input'])
    if TESTS.search(command):
        return 'tests'
    if WRITES.search(command):
        return 'shell write'
    return 'shell look' if LOOKS.match(command) else 'shell ' + (command.split() or ['?'])[0][:20]


def result_of(call, kind):
    """Red tests and a search without a hit are answers, not failures."""
    error = call['error']
    if not error or kind == 'shell look' and NOTHING_FOUND.match(error):
        return 'ok'
    if REFUSED.search(error[:200]):
        return 'refused'
    return 'red' if kind == 'tests' else 'failed'


def reason_of(error):
    return ' '.join(DETAIL.sub('…', error[:400]).split())[:90]


def sessions_from(lines):
    found = defaultdict(list)
    for line in lines:
        call = json.loads(line)
        if 'mark' not in call:
            call['kind'] = kind_of(call)
            call['result'] = result_of(call, call['kind'])
        found[call['session']].append(call)
    return found


def recovery(steps, index):
    """Return the kinds tried after a failure up to the first that worked, and the seconds until then."""
    tried = []
    for step in [s for s in steps[index + 1:] if 'mark' not in s][:CHAIN]:
        worked = step['result'] in ('ok', 'red')
        tried.append(step['kind'] + ('' if worked else ' ✗'))
        if worked:
            return tried, step['done'] - steps[index]['at']
    return tried + ['nothing worked yet'], None


def failures(sessions, least):
    total, bad = Counter(), defaultdict(list)
    for name, steps in sessions.items():
        for index, step in enumerate(steps):
            if 'mark' in step:
                continue
            total[step['kind']] += 1
            if step['result'] in ('failed', 'refused'):
                tried, seconds = recovery(steps, index)
                bad[step['kind'], step['result']].append(
                    {'session': name, 'why': reason_of(step['error']), 'next': ' → '.join(tried), 'seconds': seconds})
    rows = [(kind, result, total[kind], found) for (kind, result), found in bad.items() if len(found) >= least]
    return sorted(rows, key=lambda r: -len(r[3]))


def red_rounds(steps):
    """Count the most rounds of change, then red tests, without a green run between them."""
    most = rounds = 0
    changed, since, longest = False, None, 0
    for step in steps:
        if 'mark' in step:
            continue
        if step['kind'] in CHANGES and step['result'] == 'ok':
            changed, since = True, since or step['at']
        elif step['kind'] == 'tests' and step['result'] == 'red' and changed:
            rounds, changed = rounds + 1, False
            if rounds > most:
                most, longest = rounds, step['done'] - since
        elif step['kind'] == 'tests' and step['result'] == 'ok':
            rounds, changed, since = 0, False, None
    return most, longest


def runs_of(steps):
    """Join neighbours of one kind, and split where memory was shortened."""
    parts, current = [], []
    for step in steps:
        if 'mark' in step:
            parts.append(current)
            current = []
        elif current and current[-1][-1]['kind'] == step['kind']:
            current[-1].append(step)
        else:
            current.append([step])
    return parts + [current]


def restarts(sessions):
    """Return what followed each memory shortening: (first kinds, seconds until the next change of code)."""
    found = []
    for steps in sessions.values():
        for index, mark in enumerate(steps):
            if 'mark' not in mark:
                continue
            groups = runs_of(steps[index + 1:])[0]
            change = next((s for g in groups for s in g if s['kind'] in CHANGES and s['result'] == 'ok'), None)
            if groups:
                found.append((' → '.join(g[0]['kind'] for g in groups[:OPENING]), change and change['at'] - mark['at']))
    return found


def sequences(sessions, least):
    """Of sequences made of the same kinds, such as a loop and its rotations, keep the most frequent."""
    found = defaultdict(list)
    for name, steps in sessions.items():
        for groups in runs_of(steps):
            for length in LENGTHS:
                for start in range(len(groups) - length + 1):
                    part = groups[start:start + length]
                    flat = [s for group in part for s in group]
                    found[tuple(g[0]['kind'] for g in part)].append({
                        'session': name, 'thought': flat[0]['thought'],
                        'bad': any(s['result'] in ('failed', 'refused') for s in flat),
                        'seconds': flat[-1]['done'] - flat[0]['at']})
    often = {k: v for k, v in found.items() if len(v) >= least and len({x['session'] for x in v}) >= MIN_SESSIONS}
    kept = [k for k, v in often.items() if not any(inside(k, o) and len(w) == len(v) for o, w in often.items())]
    ranked = sorted(((k, often[k]) for k in kept), key=lambda r: (-len(r[1]) * len(r[0]), r[0]))
    best = {}
    for kinds, seen in ranked:
        best.setdefault(frozenset(kinds), (kinds, seen))
    return list(best.values())


def inside(short, long):
    return len(short) < len(long) and any(long[i:i + len(short)] == short for i in range(len(long) - len(short) + 1))


def top(values, count=3):
    return '; '.join(f'{n}x {v}' for v, n in Counter(values).most_common(count))


def show_failures(rows):
    yield '## What failed, and what came next'
    for kind, result, total, found in rows:
        times = [f['seconds'] for f in found if f['seconds'] is not None]
        always = ', every time' if len(found) == total else ''
        yield (f'\n**{kind}** {result} {len(found)} of {total} times{always}, in {len({f["session"] for f in found})} sessions, '
               f'{sum(times) / 60:.0f} min until something worked')
        yield f'- why: {top(f["why"] for f in found)}'
        yield f'- next: {top(f["next"] for f in found)}'
    if not rows:
        yield '\nNothing failed often enough to list.'


def show_red(sessions):
    rows = [(name, *red_rounds(steps)) for name, steps in sessions.items()]
    rows = sorted((r for r in rows if r[1] >= RED_ROUNDS), key=lambda r: -r[1])
    yield '\n## Changed the code again and again, tests still red\n'
    yield from [f'- {name}: {rounds} rounds in {seconds / 60:.0f} min' for name, rounds, seconds in rows[:SHOWN]] or ['None.']


def show_restarts(found):
    yield '\n## First steps after a memory shortening\n'
    if not found:
        yield 'None.'
        return
    times = [seconds for _, seconds in found if seconds is not None]
    yield from (f'- {n}x {opening}' for opening, n in Counter(o for o, _ in found).most_common(5))
    if times:
        yield (f'\n{len(found)} shortenings; the next change of code came after about {median(times) / 60:.1f} min, '
               f'at most {max(times) / 60:.1f}. In {len(found) - len(times)} none came before the next one or the end.')


def show_sequences(rows):
    yield '\n## Sequences that come back\n'
    for kinds, found in rows[:SHOWN]:
        thought = ' '.join(next((f['thought'] for f in found if f['thought']), '').split())[:140]
        yield (f'- **{" → ".join(kinds)}**: {len(found)}x in {len({f["session"] for f in found})} sessions, a step failed in '
               f'{sum(f["bad"] for f in found)}, '
               f'about {median(f["seconds"] for f in found):.0f} s' + (f'\n  - thought before one of them: "{thought}"' if thought else ''))
    if not rows:
        yield 'None.'


def seconds_in(window):
    if not re.fullmatch(r'\d+[dhm]', window):
        sys.exit(f"find-sequences: bad --window '{window}' (use 7d, 72h)")
    return int(window[:-1]) * UNITS[window[-1]]


def gather(cutoff):
    for adapter in sorted(AGENTS.glob('*/steps.sh')):
        ran = subprocess.run([str(adapter), str(cutoff)], stdout=subprocess.PIPE, text=True)
        if ran.returncode:
            print(f'find-sequences: {adapter} failed', file=sys.stderr)
        yield from ran.stdout.splitlines()


def main(argv):
    options = {'--window': '7d', '--min-count': '3'}
    for arg in argv:
        name, _, value = arg.partition('=')
        if name not in options or not value:
            sys.exit(__doc__)
        options[name] = value
    if not options['--min-count'].isdigit():
        sys.exit(__doc__)
    least = int(options['--min-count'])
    sessions = sessions_from(gather(int(time.time()) - seconds_in(options['--window'])))
    calls = sum('mark' not in s for steps in sessions.values() for s in steps)
    print(f'# What agents do in a row: {calls} calls in {len(sessions)} sessions, last {options["--window"]}\n')
    print('\n'.join([*show_failures(failures(sessions, least)), *show_red(sessions),
                     *show_restarts(restarts(sessions)), *show_sequences(sequences(sessions, least))]))


if __name__ == '__main__':
    main(sys.argv[1:])
