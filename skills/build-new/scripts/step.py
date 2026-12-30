#!/usr/bin/env python3
"""Do the first steps of build-new, each as one call to a model with a clean context.

usage: step.py classify --request <file> [--with <file>]... --record <file.json> [--worker <worker>]

The script leads and the model answers: the script looks up the patterns, puts only what a step needs into
its prompt, accepts only an answer of a fixed form, checks it, and writes it to the record. An answer that
fails the check is asked for again, with the reason, in a new context.

classify   names the problems and chooses a pattern for each, then checks every choice against that
           pattern's own page. A choice that doesn't hold is dropped; when none is left, it chooses again
           without the ones that were dropped.

<worker>   claude[:<model>], or the address of a server with the OpenAI API, such as http://127.0.0.1:8000.
           With #direct behind the address, a model that can think first answers at once instead.

Env: GG_STACK_DIR   the copy of gg-stack to look in (default: the one this script is in)
     STEP_WORKER    the worker when none is given (default: claude)

Exit 0 = done, the record has the answer. Exit 1 = the step failed; the record says where. Exit 2 = usage.
"""
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

STEPS = Path(__file__).resolve().parent.parent / 'steps'
TRIES = 3
CALL_LIMIT_S = 600
NONE = ('uncovered', 'ordinary')
VERDICTS = ('use', 'raise', 'not_this')
LONGEST_QUOTE = 400


class Failed(Exception):
    """A step that can't go on; the message says why."""


def text(**more):
    return {'type': 'string', **more}


def shape(**fields):
    return {'type': 'object', 'properties': fields, 'required': list(fields), 'additionalProperties': False}


def finder():
    folder = os.environ.get('GG_STACK_DIR') or Path(__file__).resolve().parents[3]
    path = Path(folder) / 'go/scripts/find-pattern.sh'
    if not path.exists():
        sys.exit(f'step: {path} is missing; GG_STACK_DIR must be a copy of gg-stack')
    return str(path)


def look_up(*args):
    with tempfile.TemporaryDirectory() as empty:
        return subprocess.run([finder(), *args], cwd=empty, check=True, capture_output=True, text=True).stdout


def patterns(temporal):
    """Every pattern's name and problem, as the lookup lists them."""
    tags = re.findall(r'^  ([a-z-]+) {2,}', look_up(), re.M)
    listed = look_up(*(t for t in tags if temporal or t != 'temporal'))
    return dict(re.findall(r'^  ([a-z0-9-]+)\n      (.+)$', listed, re.M))


def page(name):
    """What decides whether a pattern fits: its problem, where it fits, its parts and its constraints."""
    lines, keep = [], True
    for line in look_up('--show', name).split('\nDoes "Fits" describe')[0].splitlines():
        if line.startswith('## '):
            keep = line in ('## Constraints', '## Made of')
        elif line.startswith('**'):
            keep = False
        if keep:
            lines.append(line)
    return '\n'.join(lines).strip()


def ask_claude(model, prompt, schema):
    command = ['claude', '-p', '--safe-mode', '--strict-mcp-config', '--no-session-persistence', '--tools', '',
               '--output-format', 'json', '--json-schema', json.dumps(schema)]
    with tempfile.TemporaryDirectory() as empty:
        done = subprocess.run(command + (['--model', model] if model else []), input=prompt, cwd=empty,
                              capture_output=True, text=True, timeout=CALL_LIMIT_S)
    try:
        said = json.loads(done.stdout)
    except ValueError:
        raise Failed(f'claude gave no answer: {(done.stderr or done.stdout).strip()[-300:]}')
    if said.get('is_error') or 'structured_output' not in said:
        raise Failed(f'claude gave no answer: {str(said.get("result"))[-300:]}')
    return said['structured_output'], {'dollars': said.get('total_cost_usd', 0)}


def ask_server(address, prompt, schema):
    body = {'messages': [{'role': 'user', 'content': prompt}],
            'response_format': {'type': 'json_schema', 'json_schema': {'name': 'answer', 'strict': True, 'schema': schema}}}
    address, _, how = address.partition('#')
    if how == 'direct':
        body['chat_template_kwargs'] = {'enable_thinking': False}
    request = urllib.request.Request(f'{address.rstrip("/")}/v1/chat/completions', json.dumps(body).encode(),
                                     {'Content-Type': 'application/json'})
    try:
        with urllib.request.urlopen(request, timeout=CALL_LIMIT_S) as resp:
            said = json.load(resp)
        message = said['choices'][0]['message']
        return json.loads(message['content']), {'tokens': said['usage']['completion_tokens'],
                                                'read': said['usage']['prompt_tokens'],
                                                'thought': message.get('reasoning_content') or ''}
    except (OSError, KeyError, ValueError) as err:
        raise Failed(f'the server gave no answer: {err}')


def ask(worker, prompt, schema):
    if worker.startswith('http'):
        return ask_server(worker, prompt, schema)
    kind, _, model = worker.partition(':')
    if kind != 'claude':
        sys.exit(__doc__)
    return ask_claude(model, prompt, schema)


def plain(words):
    return re.sub(r'[\W_]+', ' ', words).strip().lower()


def quoted(quote, given):
    """A quote is evidence only when it is really there."""
    if not plain(quote):
        return 'the quote is empty'
    if len(quote) > LONGEST_QUOTE:
        return 'the quote is longer than one sentence'
    if plain(quote) not in plain(given):
        return f'these words are not in the text: "{quote}"'
    return None


def step(name, worker, record, fill, schema, check):
    """One step: ask, check, and ask again with the reason, each time in a new context."""
    prompt, complaint = (STEPS / f'{name}.md').read_text(), None
    for key, value in fill.items():
        prompt = prompt.replace('{' + key + '}', value)
    for _ in range(TRIES):
        started = time.monotonic()
        call = {'step': name}
        record['calls'].append(call)
        asked = prompt + (f'\n\n# An earlier answer was refused\n\n{complaint}' if complaint else '')
        try:
            answer, cost = ask(worker, asked, schema)
        except (Failed, subprocess.TimeoutExpired) as err:
            complaint = None
            call.update(seconds=round(time.monotonic() - started, 1), refused=str(err))
            continue
        complaint = check(answer)
        call.update(seconds=round(time.monotonic() - started, 1), answer=answer, refused=complaint, **cost)
        if not complaint:
            return answer
    raise Failed(f'{name}: no answer passed the check in {TRIES} tries; the last: {call["refused"]}')


def classify(worker, request, material, record):
    given = f'{request}\n{material}'
    known = patterns('go.temporal.io' in given)
    dropped = []
    for _ in range(TRIES):
        offered = {n: p for n, p in known.items() if n not in dropped}
        entry = shape(quote=text(), problem=text(), pattern=text(enum=[*offered, *NONE]))
        schema = shape(problems={'type': 'array', 'minItems': 1, 'maxItems': 4, 'items': entry})

        def check(answer):
            names = [p['pattern'] for p in answer['problems']]
            if len(set(names) - set(NONE)) < len([n for n in names if n not in NONE]):
                return 'a pattern is named twice; name it once'
            return next(filter(None, (quoted(p['quote'], given) for p in answer['problems'])), None)

        fill = {'problems': '\n'.join(f'- {n}: {p}' for n, p in offered.items()), 'request': request, 'material': material}
        found, wrong = [], []
        for problem in step('classify', worker, record, fill, schema, check)['problems']:
            if problem['pattern'] in NONE:
                found.append({**problem, 'verdict': problem['pattern']})
                continue
            verdict = confirm(worker, request, material, problem['pattern'], record)
            (wrong if verdict['verdict'] == 'not_this' else found).append({**problem, **{k: verdict[k] for k in ('verdict', 'why')}})
        if found:
            return {'problems': found, 'dropped': [*dropped, *(p['pattern'] for p in wrong)]}
        dropped += [p['pattern'] for p in wrong]
    raise Failed(f'classify: none of these held against its own page: {", ".join(dropped)}')


def confirm(worker, request, material, pattern, record):
    given = f'{request}\n{material}'
    schema = shape(quote=text(), why=text(), verdict=text(enum=list(VERDICTS)))
    fill = {'pattern': page(pattern), 'request': request, 'material': material}
    # WHY: a small model rejects rightly while quoting the pattern; only a choice needs evidence from the request.
    return step('confirm', worker, record, fill, schema,
                lambda answer: None if answer['verdict'] == 'not_this' else quoted(answer['quote'], given))


def options(args):
    wanted = {'--with': []}
    while args:
        name = args.pop(0)
        if name not in ('--request', '--with', '--record', '--worker') or not args:
            sys.exit(__doc__)
        if name == '--with':
            wanted[name].append(args.pop(0))
        else:
            wanted[name] = args.pop(0)
    if '--request' not in wanted or '--record' not in wanted:
        sys.exit(__doc__)
    return wanted


def main():
    if len(sys.argv) < 2 or sys.argv[1] != 'classify':
        sys.stderr.write(__doc__)
        sys.exit(2)
    given = options(sys.argv[2:])
    request = Path(given['--request']).read_text().strip()
    material = '\n\n'.join(f'# {Path(p).name}\n\n{Path(p).read_text().strip()}' for p in given['--with'])
    record = {'step': 'classify', 'calls': []}
    try:
        record.update(classify(given.get('--worker') or os.environ.get('STEP_WORKER') or 'claude', request, material, record))
    except Failed as why:
        record['failed'] = str(why)
    Path(given['--record']).write_text(json.dumps(record, indent=2, ensure_ascii=False) + '\n')
    for problem in record.get('problems', []):
        print(f'{problem["pattern"]}\t{problem["verdict"]}\t{problem["problem"]}')
    if 'failed' in record:
        sys.exit(f'step: {record["failed"]}')


if __name__ == '__main__':
    main()
