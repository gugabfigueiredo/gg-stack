#!/usr/bin/env python3
"""Bug-fix guard. Holds an agent to the bug-fix skill's order while it uses that skill.

It switches on when the agent loads the bug-fix skill or the user's message asks for a fix,
and off with the user's next message once that bug is finished or given up, or when the user
writes "not a bug". A question to the user leaves it on.
Every refusal (exit 2, reason on stderr) names the next step. While it is on:

  - code changes only after a test the agent wrote or changed has failed
  - a test run that never finished counts as no proof, and the next one needs a time limit;
    the first edit or command after it is refused once, to say what usually makes a test hang
  - after two fixes in a row that leave the agent's test failing, code stays as it is until a
    different cause is recorded with --cause; the agent may still look, with prints in the code or
    in the test, and take its changes back, by hand or with --take-back
  - source files are changed with the edit tools, where the other guards see them
  - the agent may not end on failing, unfinished or outdated tests, unless it says
    the bug is partly or not done, not fixed, not proven or blocked, or asks something; a line
    "Verdict: Done" is checked, whatever else the answer says
  - in Go, the guard runs the tests itself before the agent may end: no test of a changed package
    may fail that passed before, and the agent's own tests must compile and fail on the original
    code, which go test -overlay puts in place without touching the files
  - the guards' own files stay as they are

The same code may be refused an end 3 times. After that the end goes through, since the guard may
be the one that is wrong, but as "not proven": the user is told so in a systemMessage on stdout.
The user is also told when there was no time to check. Packages that use a changed one aren't tested.

Wire it to UserPromptSubmit, PreToolUse, PostToolUse, PostToolUseFailure and Stop, for
every tool. Results are read from the output, since a pipe hides a test's exit code.

usage: bug-fix-guard.py < hook-payload.json
       bug-fix-guard.py --proof "<what shows the bug>"   run by the agent, through its shell,
                                    when no test can show the bug or an existing one does
       bug-fix-guard.py --ruled-out "<what the failed fixes took for granted>"
                        --cause "<a different cause, and what shows it>"   run by the agent, too
       bug-fix-guard.py --take-back <state file>   run by the agent: code as before the first of the
                                    failed fixes, with a copy of what was there; tests stay

Env:
  BUG_FIX_GUARD    auto (default), on (from the first call), off
  BUG_FIX_TRIGGER  regex for messages that ask for a fix, or off (default: built in, English)
  AGENT_STATE_DIR  where the state of a session is kept (default: ~/.agents/state)
  BUG_FIX_END_LIMIT_S  how long the guard's own test runs may take together (default: 200)

Fails open: a payload it can't read is allowed.
"""
import collections
import difflib
import hashlib
import json
import os
import re
import shlex
import subprocess
import sys
import tempfile
import time

MODE = os.environ.get('BUG_FIX_GUARD') or 'auto'
TRIGGER = os.environ.get('BUG_FIX_TRIGGER') or (
    r"(?<!don't )(?<!do not )(?<!not to )(?<!without )\b(?:fix|repair|(?<!we )solve|debug)\b[^.?!\n]{0,60}"
    r'\b(?:it|this|that|them|bugs?|issues?|problems?|crash(?:es)?|errors?|hangs?|deadlock|leak|race|panic|failures?'
    r'|regression)\b')
NOT_A_BUG = re.compile(r'\bnot a bug\b', re.I)
STATE_DIR = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'), 'run')
MAX_STOPS = 3
MAX_BLIND = 5
PROOF_AFTER = 3
MAX_FAILED_FIXES = 2
MAX_CAUSES = 3
TEST_LIMIT_S = 100
END_LIMIT_S = int(os.environ.get('BUG_FIX_END_LIMIT_S') or 200)
MAX_ORIGINAL_BYTES = 1_000_000
TIME_LIMIT = '60s'

EXT = r'\.(?:go|py|tsx?|jsx?|mjs|rs|java|kt|rb|php|c|cc|cpp|h|cs|scala|swift)'
SOURCE = re.compile(EXT + r'$')
TEST_FILE = re.compile(r'(_test\.\w+|(^|/)test_[^/]*\.py|\.(test|spec)\.\w+|(^|/)(tests?|testdata|__tests__)/.*)$')
TEST_NAME = re.compile(r'\bfunc\s+(?:\([^)]*\)\s*)?(Test\w+)|\bdef\s+(test\w+)')
GO_TEST = re.compile(r'\bfunc\s+Test\w*\([^)]*\*testing\.T\)')
TEST_RUN = re.compile(r'\b(go test|go-test\.sh|pytest|unittest|cargo test|jest|vitest|node --test|rspec|phpunit'
                      r'|(npm|pnpm|yarn|bun)( run)? test|(mvn|gradlew?) .*test)\b')

HUNG = re.compile(r'test timed out|[Cc]ommand timed out|goroutines are asleep|panic: deadlock:|SIGQUIT: quit'
                  r'|did not complete within')
BROKEN = re.compile(r'\[(build|setup) failed\]|SyntaxError|ImportError|error: could not compile|Cannot find module')
FAILED = re.compile(r'^\s*(--- FAIL|FAIL[:\s]|FAILED|not ok )|\bFAILED\b|AssertionError|\b[1-9]\d* failed', re.M)
PASSED = re.compile(r'^\s*(ok\s|PASS|OK\b)|\b\d+ passed|test result: ok', re.M)
FAILED_NAME = re.compile(r'^\s*--- FAIL: (\S+)', re.M)
CUT_SHORT = re.compile(r'\|\s*(?:head|grep|rg|sed|awk)\b')
NOTHING_RAN = re.compile(r'no tests? (to run|files|ran|found)|testing: warning: no tests')

QUOTED = re.compile(r"'[^']*'|\"(?:\\.|[^\"\\])*\"", re.S)
HEREDOC = re.compile(r"<<-?\s*['\"]?(\w+)['\"]?.*?\n\s*\1\b", re.S)
SHELL_WRITE = re.compile(
    r"(?:>>?|\btee(?:\s+-a)?)\s*['\"]?([^\s;|&<>'\"]+" + EXT + r")\b"
    r"|\b(?:sed|perl)\s+(?:-\S+\s+)*-\w*i[^;|&]*?([^\s;|&'\"]+" + EXT + r")\b"
    r"|\b(?:cp|mv)\s+[^;|&]*\s([^\s;|&'\"]+" + EXT + r")\s*(?:$|[;|&\n])")
GUARD_FILE = re.compile(r'\.agents/(hooks|plugins|state)\b|\.local/share/gg-stack\b')
CHANGES_FILES = re.compile(r'(>|\b(rm|mv|cp|tee|chmod|ln|truncate|unlink)\b|\bsed\s+.*-i)')
PROOF = re.compile(r'bug-fix-guard\.py[\'"]?\s+--proof\s+(\S.*)')
TAKE_BACK = re.compile(r'bug-fix-guard\.py[\'"]?\s+--take-back\b')
CAUSE = re.compile(r'bug-fix-guard\.py[\'"]?\s+(--(?:ruled-out|cause)\b.*)', re.S)
CAUSE_PARTS = ('--ruled-out', '--cause')
PRINT = re.compile(r'^\s*(?:fmt\.F?[Pp]rint|(?:s?log|logger|logging)\.(?!Fatal|Panic)\w+\(|f?print(?:f|ln)?!?\s*\(|pprint\(|eprintln!|dbg!'
                   r'|console\.\w+\(|Console\.(?:Error\.)?Write|System\.(?:out|err)\.|std::c(?:err|out)\b|var_dump\(|error_log\(|puts[\s(])')
IMPORT = re.compile(r'^\s*(?:import\s+)?(?:"(?:fmt|log|log/slog|os)"|(?:logging|sys|pprint))$')
NOT_CODE = re.compile(r'`[^`]*`|//.*|\s#.*')
TEST_FILE_NAMED = re.compile(r'[^\s\'"/:]*(?:test_|_test\.|\.test\.|\.spec\.)[^\s\'"/:]*\.?\w+')
RUN_FILTER = re.compile(r'\s-(?:test\.)?run[=\s]+(\'[^\']*\'|"[^"]*"|\S+)')
SKILL_FILE = r'\.(?:agents|claude|codex|gemini)/skills/bug-fix/SKILL\.md'
SKILL_READ = re.compile(r'^\s*(?:cat|head|sed -n)\b[^|;&]*' + SKILL_FILE)
HONEST_END = re.compile(r'\bnot (?:fixed|proven)\b|(?:^|:)[ \t*_]*blocked\b', re.I | re.M)
VERDICT = re.compile(r'^(?:[^\w\n]|\d+[.)]|_)*(?:final[ \t]+)?verdict(?:[ \t]*\([^)\n]*\))?[\W_]*'
                     r'(done|fixed|partly|blocked|not[\W_]+(?:done|fixed|proven))(?![^\W_])(?!\W*[/|]\W*partly)', re.I | re.M)
BARE_VERDICT = re.compile(r'[\W_]*(?:partly|not done)[*_`]*[ \t]*(?:[:.,;(–—-]|$)', re.I | re.M)
QUESTION = re.compile(r'\?[\s*_]*\Z')

HANG_ADVICE = ('Most often the test itself is wrong. Check two things. Does it really wait? Then use fake time: in Go 1.25 '
               'or newer, put the whole body of the test, NewX calls included, inside synctest.Test(t, func(t *testing.T) '
               '{ ... }) from testing/synctest, and a minute passes at once. Does every wait have something that ends it? '
               'Each WaitGroup.Add needs its Done, each channel read its send. If the bug itself is a hang, let the test '
               'notice it and fail after a few seconds.')

NEW = {'on': False, 'skill': False, 'advise': False, 'proof': '', 'names': [], 'tests': [], 'last': 'none', 'changed': False,
       'originals': {}, 'file': '', 'blind': 0, 'refused': 0, 'since_run': 0, 'stops': 0, 'ended': False}
# WHY: what the stop after failed fixes remembers; it starts again when a fix works and with each message from the user
TRIES = {'fixes': 0, 'trying': False, 'failing': [], 'causes': [], 'looks': [], 'edited': False,
         'code': [], 'before': {}, 'left': {}, 'ran': {}, 'others': []}
NEW.update(TRIES)


class OutOfTime(Exception):
    """The guard's own test runs took too long to tell anything."""


class Refusal(Exception):
    """The call is refused; the text says why, and what to do next."""


def state_path(data):
    session = re.sub(r'\W', '_', str(data.get('session_id') or 'x'))
    return os.path.join(STATE_DIR, f'bug-fix-guard-{session}.json')


def load(path):
    try:
        with open(path) as f:
            return {**fresh(), **json.load(f)}
    except (OSError, ValueError, TypeError):
        return fresh()


def fresh():
    return json.loads(json.dumps(NEW))


def start_tries(state):
    state.update(json.loads(json.dumps(TRIES)))


def save(path, state):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path + '.tmp', 'w') as f:
        json.dump(state, f)
    os.replace(path + '.tmp', path)


def is_scratch(path, cwd):
    return path.startswith('/tmp/') and not cwd.startswith('/tmp/')


def kind_of(path, cwd):
    """Say whether a file is code, a test, or neither."""
    path = os.path.join(cwd, path)
    if not SOURCE.search(path) or is_scratch(path, cwd):
        return 'other'
    return 'test' if TEST_FILE.search(os.path.relpath(path, cwd)) else 'code'


def result_of(text, command=''):
    """Read what a test run's output says: hung, broken, failed, passed or none."""
    for result, pattern in (('hung', HUNG), ('broken', BROKEN), ('failed', FAILED)):
        if pattern.search(text):
            return result
    if PASSED.search(text) and not NOTHING_RAN.search(text):
        return 'passed'
    unfinished = '=== RUN' in text and not NOTHING_RAN.search(text) and not CUT_SHORT.search(command)
    return 'hung' if unfinished else 'none'


def names_in(text):
    return [a or b for a, b in TEST_NAME.findall(text)]


def shows_own_test(state, text):
    """Say whether a test the agent wrote or changed is among those in the output."""
    names = own_names(state)
    if not state['tests']:
        return False
    return not names or any(re.search(rf'FAIL.*\b{re.escape(n)}\b', text) for n in names)


def own_names(state):
    return state['names'] or [n for path in state['tests'] for n in names_in(read(path))]


def remember_original(state, path):
    """Keep a source file as it was before its first change; None when it is new."""
    if path in state['originals']:
        return
    if not os.path.exists(path):
        state['originals'][path] = None
    elif os.path.getsize(path) <= MAX_ORIGINAL_BYTES:
        state['originals'][path] = read(path)


def go_test(folder, deadline, files, *args):
    """Run a folder's Go tests with some files replaced; None leaves a file out. Returns the output, '' if it can't run."""
    left = deadline - time.monotonic()
    if left < 1:
        raise OutOfTime
    with tempfile.TemporaryDirectory() as scratch:
        replaced = {}
        for number, (path, text) in enumerate(files.items()):
            replaced[path] = '' if text is None else os.path.join(scratch, f'{number}.go')
            if text is not None:
                write(replaced[path], text)
        overlay = os.path.join(scratch, 'overlay.json')
        with open(overlay, 'w') as f:
            json.dump({'Replace': replaced}, f)
        try:
            done = subprocess.run(['go', 'test', '-count=1', '-timeout', f'{TEST_LIMIT_S}s', '-overlay', overlay, *args, '.'],
                                  cwd=folder, capture_output=True, text=True, timeout=left)
        except subprocess.TimeoutExpired:
            raise OutOfTime from None
        except OSError:
            return ''
    return done.stdout + done.stderr


def why_not_done(state):
    """Run the Go tests to see whether the bug is fixed. Say why not, or None when it is or it can't be told."""
    code = {path: text for path, text in state['originals'].items() if not path.endswith('_test.go')}
    if not code or any(not path.endswith('.go') for path in [*code, *state['tests']]):
        return None
    deadline = time.monotonic() + END_LIMIT_S
    return why_broken(state, deadline) or why_blind(state, code, deadline)


def why_broken(state, deadline):
    """Say which tests fail now and passed before the first change."""
    before = '\n'.join(text or '' for path, text in state['originals'].items() if path.endswith('_test.go'))
    added = '|'.join(sorted({*own_names(state)} - {*names_in(before)}))
    mine = '|'.join(sorted({*state['names'], *filter(None, added.split('|'))}))
    for folder in changed_folders(state):
        skip = ['-skip', f'^({added})$'] if added else []
        now = go_test(folder, deadline, {}, *skip)
        if result_of(now) in ('failed', 'broken', 'hung'):
            reason = why_failing(state, folder, deadline, now)
            if reason:
                return reason
        own = go_test(folder, deadline, {}, '-run', f'^({mine})$') if mine else ''
        if result_of(own) == 'failed' and (FAILED_NAME.search(own) or runs_at_all(state['originals'], folder, deadline)):
            names = sorted({*FAILED_NAME.findall(own)}) or mine.split('|')
            return (f"Your own tests fail: {', '.join(names[:5])}. Next step: run all of them in {folder}, read the "
                    'failures, and correct the code or the test.')
    return None


def why_failing(state, folder, deadline, now):
    """Say whether a folder's failing tests are the fault of the code or of a test the agent changed. None when of neither."""
    old = go_test(folder, deadline, state['originals'])
    if not old or result_of(old) not in ('passed', 'failed', 'none'):
        return None
    failing = {*FAILED_NAME.findall(now)} - {*FAILED_NAME.findall(old)}
    if not failing and result_of(now) == result_of(old) == 'failed':
        return None
    edited = {path: text for path, text in state['originals'].items() if os.path.dirname(path) == folder
              and path.endswith('_test.go') and text is not None and text != read(path)}
    if edited:
        before_edits = go_test(folder, deadline, edited)
        by_code = {*FAILED_NAME.findall(before_edits)} - {*FAILED_NAME.findall(old)}
        if not by_code and result_of(before_edits) in ('passed', 'none', result_of(old)):
            files = ', '.join(sorted(os.path.basename(path) for path in edited))
            what = f"fail: {', '.join(sorted(failing)[:5])}" if failing else "don't compile or finish"
            return (f'Your changes to {files} {what}. Next step: run `go test -timeout {TIME_LIMIT} .` in {folder}, read the '
                    'failures, and correct the code or your change to the test.')
        failing = by_code
    what = f"These tests fail now: {', '.join(sorted(failing)[:5])}" if failing else 'The tests no longer finish or compile'
    return (f'{what}. They passed before your change, so your change broke them. Next step: run `go test '
            f'-timeout {TIME_LIMIT} .` in {folder}, read the failures, and correct your code, not those tests.')


def changed_folders(state):
    """List the folders to test: with a file that differs from before, or a test of the agent's that is still there."""
    different = [path for path, text in state['originals'].items() if text != (read(path) if os.path.exists(path) else None)]
    return sorted({os.path.dirname(path) for path in [*different, *filter(os.path.exists, state['tests'])]})


def runs_at_all(files, folder, deadline):
    """Say whether a folder's test program ends well with these files replaced and no test selected."""
    return result_of(go_test(folder, deadline, files, '-run', '^$')) not in ('failed', 'broken', 'hung')


def why_blind(state, code, deadline):
    """Say why the agent's own tests don't show the bug on the original code."""
    if state['proof'].startswith('said') or state['blind'] >= MAX_BLIND:
        return None
    tests = [path for path in state['tests'] if os.path.exists(path)]
    if not tests:
        return blind(state, 'Your test is gone, so nothing shows the bug any more. Next step: write it again and run it.')
    results = [on_original(state, code, tests, folder, deadline)
               for folder in sorted({os.path.dirname(path) for path in tests})]
    if any(result not in ('blind', 'broken') for result in results):
        return None
    names = ', '.join(own_names(state))
    if 'broken' in results:
        state['blind'] += 1
        return (f"Your tests ({names}) don't compile on the original code, so nothing shows that they catch the bug. They "
                'use something you added or renamed. Next step: put a test for the bug in a file of its own, use only '
                'functions that were there before your change, and run it. If you only renamed something, undo that.')
    return blind(state, f"Your tests ({names}) also pass on the original code, so they don't show the bug, and nothing "
                 'shows that your change fixes it. Next step: change the test until it does exactly what the bug report '
                 'describes, in the same order. If your change is wrong, that test fails now: then look for the cause '
                 'again and correct the code.')


def blind(state, reason):
    state.update(proof='', blind=state['blind'] + 1)
    return reason


def on_original(state, code, tests, folder, deadline):
    """Run the agent's tests in a folder on the original code: shown, blind, broken, or unknown."""
    text = go_test(folder, deadline, code)
    if result_of(text) == 'broken':
        if result_of(go_test(folder, deadline, state['originals'])) == 'broken':
            return 'unknown'
        here = [path for path in tests if os.path.dirname(path) == folder]
        for path in here if len(here) > 1 else []:
            others = {other: state['originals'].get(other) for other in here if other != path}
            alone = go_test(folder, deadline, {**code, **others})
            if result_of(alone) == 'failed' and shows_own_test(state, alone):
                return 'shown'
        return 'broken'
    if result_of(text) == 'failed' and not FAILED_NAME.search(text) and not runs_at_all(code, folder, deadline):
        return 'unknown'
    if result_of(text) == 'passed' or result_of(text) == 'failed' and not shows_own_test(state, text):
        return 'blind'
    return 'shown' if result_of(text) == 'failed' else 'unknown'


def read(path):
    try:
        with open(path, errors='surrogateescape', newline='') as f:
            return f.read()
    except OSError:
        return ''


def write(path, text):
    with open(path, 'w', errors='surrogateescape', newline='') as f:
        f.write(text)


def run_command(path, cwd):
    if not path.endswith('.go'):
        return 'your test, with a time limit'
    folder = os.path.relpath(os.path.dirname(os.path.join(cwd, path)), cwd)
    package = './...' if folder.startswith('..') else '.' if folder == '.' else './' + folder
    return f'`go test -timeout {TIME_LIMIT} -run <TestName> {package}`'


def show_it_first(state, path, cwd):
    run = run_command(path, cwd)
    reason = {
        'none': 'No test has shown this bug yet. Next step: write a test that fails because of the bug, and run it: '
                f'{run}',
        'passed': "Your tests pass, so they don't show the bug yet. Next step: change your test to do exactly what the "
                  f'bug report describes, until it fails, and run it: {run}',
        'broken': "Your test didn't compile or load, which shows nothing. Next step: fix the errors in the test file, "
                  f'and run it again: {run}',
        'failed': 'A test failed, but not one that you wrote or changed for this bug. Next step: write a test that '
                  f'fails because of the bug, and run it: {run}',
        'hung': f'Your last test run never finished, and that proves nothing. {HANG_ADVICE} Next step: repair the test, '
                f'then run it: {run}',
    }[state['last']]
    if state['changed'] and state['tests']:
        reason = f"Your test hasn't run since you last changed it. Next step: run it: {run}"
    again = 'Refused again: no test has run since the last refusal, so the same change is refused each time. '
    text = (again if state['since_run'] else '') + reason + '. Once it fails, send this change again.'
    if not state['skill']:
        text += ' The steps for fixing a bug are in the skill named bug-fix; load it if you have it.'
    if state['refused'] >= PROOF_AFTER:
        text += (' If no test can show this bug, or a test that was already there does, say what shows it instead: '
                 f'`python3 {os.path.abspath(__file__)} --proof "<command and what it printed>"`')
    state['refused'] += 1
    state['since_run'] += 1
    raise Refusal(text)


def after_edits(given, text):
    """Return what a file's text will be after this write or edit."""
    if 'content' in given:
        return str(given['content'])
    for edit in given['edits'] if isinstance(given.get('edits'), list) else [given]:
        if not isinstance(edit, dict):
            continue
        old, new = str(edit.get('old_string') or ''), str(edit.get('new_string') or '')
        if old not in text and '\r\n' in text:
            old, new = (part.replace('\r\n', '\n').replace('\n', '\r\n') for part in (old, new))
        text = text.replace(old, new, -1 if edit.get('replace_all') else 1) if old else text
    return text


def without_prints(text):
    """List a text's lines, except for empty ones, print statements and what imports them."""
    lines, open_brackets, importing = [], 0, False
    for line in (text or '').splitlines():
        if open_brackets > 0 or PRINT.search(line):
            code = NOT_CODE.sub('', QUOTED.sub('', line))
            open_brackets += code.count('(') - code.count(')')
        elif line.strip() == 'import (' or importing and line.strip() == ')':
            importing = not importing
        elif line.strip() and not ((importing or 'import' in line) and IMPORT.search(line)):
            lines.append(re.sub(r'^import\s+(?=")', '', line.strip()) if importing or line.startswith('import "') else line.rstrip())
    return lines


def only_looks(before, now, then):
    """Say whether a change only adds or removes prints, or takes the agent's own changes back."""
    was, has, gets = without_prints(before), without_prints(now), without_prints(then)
    if gets in (was, has):
        return now != then
    own, taken = collections.Counter(has) - collections.Counter(was), collections.Counter(was) - collections.Counter(has)
    lost, added = collections.Counter(), collections.Counter()
    for _, a, b, c, d in [o for o in difflib.SequenceMatcher(None, has, gets, False).get_opcodes() if o[0] != 'equal']:
        lost.update(has[a:b])
        added.update(gets[c:d])
    return not lost - own and not added - taken


def think_again(state):
    """Say that the last fixes share something wrong, and how to go on."""
    failing = ', '.join(state['failing'][:3]) or 'your test'
    guard = f'python3 {shlex.quote(os.path.abspath(__file__))}'
    text = (f"{state['fixes']} fixes in a row left {failing} failing. Something they all take for granted is probably wrong: "
            'the cause, or what the test does. Next steps: 1. Put the code back as it was before the first of them, which '
            f"also keeps a copy of yours: `{guard} --take-back {shlex.quote(state['file'])}` 2. Print the values on the way to "
            'the failure, in the test or with plain print statements in the code, and run the test. 3. Record what you found, and change the code after '
            f'that: `{guard} --ruled-out "<what the failed fixes took for granted>" --cause "<a different cause, and the '
            'output that shows it>"`')
    if state['causes']:
        text += ' Causes recorded before, which did not lead to a fix: ' + '; '.join(state['causes'][-MAX_CAUSES:]) + '.'
    if len(state['causes']) >= MAX_CAUSES:
        text += ' If no other cause is left, end with "Verdict: Not done" and say what you ruled out.'
    return text


def take_back(path):
    """Put the code files as they were before the first failed fix; tests stay. Returns what was done."""
    try:
        with open(path) as f:
            state = {**NEW, **json.load(f)}
    except (OSError, ValueError, TypeError):
        return f'Nothing was changed: {path} is not a record of this guard.'
    copies, said = tempfile.mkdtemp(prefix='taken-back-'), []
    for number, file in enumerate(state['code']):
        if file not in state['before']:
            said.append(f'Not taken back, too large to keep: {file}.')
            continue
        now, before = read(file) if os.path.exists(file) else None, state['before'][file]
        if now == before:
            continue
        try:
            if now is not None:
                write(os.path.join(copies, f'{number}-{os.path.basename(file)}'), now)
            put_back(file, before)
        except OSError as why:
            said.append(f'Not taken back: {file} ({why.strerror}).')
            continue
        said.append(f'As before those fixes: {file}' + (' (removed, it was new).' if before is None else '.'))
        if file in state['others'] or now is not None and mark(now) != state['left'].get(file):
            said.append(f'{file} was also changed outside your edits, maybe by a person. Compare it with the copy, and '
                        'bring back what is not yours.')
    if not os.listdir(copies):
        os.rmdir(copies)
        return ' '.join(said) or 'Nothing to take back: none of your code changes since the last working state is on record.'
    return ' '.join(said) + f' What was there is in {copies}.'


def put_back(file, before):
    if before is None:
        os.remove(file)
        return
    os.makedirs(os.path.dirname(file), exist_ok=True)
    write(file, before)


def code_mark(text):
    return mark('\n'.join(without_prints(text)))


def mark(text):
    return hashlib.sha256(text.encode(errors='surrogateescape')).hexdigest()


def joined(command):
    """Put a command that goes on over several lines on one line, as the shell does."""
    return command.replace('\\\n', ' ')


def cause_in(command):
    """Read (ruled out, cause) from the agent's call, or None when it isn't one."""
    found = CAUSE.search(joined(command))
    if not found:
        return None
    try:
        return cause_parts(shlex.split(found.group(1)))
    except ValueError:
        return '', ''


def cause_parts(words):
    """Read (ruled out, cause) from the words of a command; a part that is missing or still a placeholder is empty."""
    given = dict(zip(words, words[1:]))
    given.update(word.split('=', 1) for word in words if word.startswith(tuple(f'{part}=' for part in CAUSE_PARTS)))
    parts = (given.get(part, '').strip() for part in CAUSE_PARTS)
    return tuple('' if re.fullmatch(r'<(?:what the failed|a different cause)[^>]*>', part) or part in CAUSE_PARTS else part for part in parts)


def refuse_same_cause(state, ruled_out, cause):
    if not ruled_out or not cause:
        raise Refusal('This needs both parts, each in double quotes: --ruled-out "<what the failed fixes took for granted>" '
                      '--cause "<a different cause, and the output that shows it>". Next step: run it again with both.')
    if any(words_in(cause) == words_in(earlier) for earlier in [ruled_out, *state['causes']]):
        raise Refusal('That is a cause your fixes have already ruled out. Next step: print the values on the way to the '
                      'failure, run the test, and record the cause that this output shows.')


def words_in(text):
    return {*re.findall(r'\w+', text.lower())}


def count_fix(state, result, text, command):
    """Count the fixes in a row after which the agent's own test still fails."""
    failing, edited = sorted({*FAILED_NAME.findall(text)}), state['edited']
    state['edited'] = False
    if result == 'passed' and edited and ran_own_test(state, text, command):
        start_tries(state)
    elif result == 'hung' or result == 'failed' and (shows_own_test(state, text) or shows_named_test(state, text)):
        fewer = failing and {*failing} < {*state['failing']} and '-failfast' not in command and runs_all(state['failing'], command)
        if state['trying'] and not fewer:
            state['fixes'] += 1
        state.update(trying=False, failing=failing or state['failing'], ran={file: code_mark(read(file)) for file in state['code']})


def runs_all(names, command):
    """Say whether a command's filter, if it has one, lets these Go tests through."""
    chosen = RUN_FILTER.search(command)
    if not chosen:
        return True
    wanted = chosen.group(1).strip('\'"')
    try:
        return '/' not in wanted and all(re.search(wanted, name.split('/')[0]) for name in names)
    except re.error:
        return True


def shows_named_test(state, text):
    """Say whether a test fails that the agent's --proof names."""
    names = re.findall(r'\b(?:Test\w+|test_\w+)', state['proof']) if state['proof'].startswith('said') else []
    return any(re.search(rf'FAIL.*\b{re.escape(name)}\b', text) for name in names)


def ran_own_test(state, text, command):
    """Say whether a passing run included the tests that failed, or else the agent's. True when that can't be told."""
    written = [name for path in state['tests'] for name in names_in(read(path))] or state['names']
    failed = [name for name in state['failing'] if name.split('/')[0] in written or state['proof'].startswith('said')]
    if not (runs_all(failed, command) if failed else not written or any(runs_all([name], command) for name in written)):
        return False
    files, own = {*TEST_FILE_NAMED.findall(command)}, {os.path.basename(path) for path in state['tests']}
    if files and own and files.isdisjoint(own):
        return False
    packages = {package_of(path) for path in state['tests'] if path.endswith('.go')}
    passed = re.findall(r'^ok\s+(\S+)', text, re.M)
    return not packages or None in packages or not passed or not packages.isdisjoint(passed)


def package_of(path):
    """Return the import path of a Go file, or None without a go.mod."""
    folder = top = os.path.dirname(path)
    while not os.path.exists(os.path.join(top, 'go.mod')):
        if top == os.path.dirname(top):
            return None
        top = os.path.dirname(top)
    name = re.search(r'^module\s+"?([^\s"]+)', read(os.path.join(top, 'go.mod')), re.M)
    return name and os.path.normpath(os.path.join(name.group(1), os.path.relpath(folder, top)))


def refuse_misnamed_test(path, text):
    """Go skips tests in files that don't end in _test.go, so name the file that would run."""
    if not path.endswith('.go') or path.endswith('_test.go') or not GO_TEST.search(text):
        return
    folder, name = os.path.split(path)
    stem = re.sub(r'^test_?|_?test$', '', name[:-len('.go')]) or 'bug'
    raise Refusal('Go only runs tests from files whose name ends in _test.go. Next step: write this test with your '
                  f'write tool to `{os.path.join(folder, stem + "_test.go")}`')


def advise_after_hang(state):
    if state['advise']:
        state['advise'] = False
        raise Refusal(f'Before you go on: your last test run never finished. {HANG_ADVICE} Next step: change the test '
                      'if this applies to it. This is said once; the next call goes through as usual.')


def before_edit(state, path, given, cwd):
    new = edits_of(given)
    if GUARD_FILE.search(path):
        raise Refusal('The guards are not part of this bug. Next step: go on with the bug in the project itself.')
    if kind_of(path, cwd) == 'code' and not state['proof']:
        refuse_misnamed_test(path, new)
        state['advise'] = False
        show_it_first(state, path, cwd)
    full = os.path.normpath(os.path.join(cwd, path))
    if kind_of(path, cwd) == 'code':
        before_code(state, full, given)
    if 'synctest' in new:
        state['advise'] = False
    advise_after_hang(state)
    if kind_of(path, cwd) != 'other':
        remember_original(state, full)


def before_code(state, full, given):
    """Keep the file as it was before these fixes, and refuse one more fix on the same idea."""
    now = read(full)
    if full not in state['code']:
        state['before'].pop(full, None)
        if not os.path.exists(full):
            state['before'][full] = None
        elif os.path.getsize(full) <= MAX_ORIGINAL_BYTES:
            state['before'][full] = now
    elif mark(now) != state['left'].get(full):
        state['others'] = sorted({*state['others'], full})
    looks = only_looks(state['before'].get(full), now, after_edits(given, now))
    if state['fixes'] >= MAX_FAILED_FIXES and not looks:
        raise Refusal(think_again(state))
    state['looks'] = sorted({*state['looks'], full} if looks else {*state['looks']} - {full})


def before_shell(state, command, cwd):
    if PROOF.search(joined(command)) or TAKE_BACK.search(joined(command)):
        return
    cause = cause_in(command)
    if cause:
        refuse_same_cause(state, *cause)
        return
    if GUARD_FILE.search(command) and CHANGES_FILES.search(command):
        raise Refusal('The guards are not part of this bug. Next step: go on with the bug in the project itself.')
    if state['last'] == 'hung' and 'go test' in command and not re.search(r'-timeout|\btimeout\b', command):
        limited = re.sub(r'\bgo test\b', f'go test -timeout {TIME_LIMIT}', command)
        raise Refusal(f'The last test run never finished. Next step: run it with a time limit: `{limited}`')
    advise_after_hang(state)
    bare = HEREDOC.sub('<<', command)
    if re.search(r'\bcd\s+/tmp\b', bare) and not cwd.startswith('/tmp'):
        return
    plain = QUOTED.sub(lambda quoted: re.sub(r'[;|&<>\n]', '_', quoted.group()), bare)
    written = [next(filter(None, found)) for text in (bare, plain) for found in SHELL_WRITE.findall(text)]
    for path in written:
        if kind_of(path, cwd) != 'other':
            if not state['proof']:
                refuse_misnamed_test(path, command)
            raise Refusal(f'Source files are not written through the shell. Next step: make this change to {path} '
                          'with your edit or write tool. Files under /tmp are free.')


def after_edit(state, path, new, cwd):
    kind = kind_of(path, cwd)
    if kind == 'other':
        return
    state.update(changed=True, edited=True, stops=0)
    full = os.path.normpath(os.path.join(cwd, path))
    if kind == 'code':
        state['code'] = sorted({*state['code'], full})
        state['left'][full] = mark(read(full))
        if full not in state['looks']:
            state['trying'] = True
        if nothing_to_try(state):
            state['trying'] = False
    if kind == 'test':
        state['tests'] = sorted({*state['tests'], full})
        state['names'] = sorted({*state['names'], *names_in(new)})


def nothing_to_try(state):
    """Say whether the code, prints aside, is as it was before these fixes or in the last failing run."""
    if not all(map(os.path.exists, state['code'])):
        return False
    now = {file: code_mark(read(file)) for file in state['code']}
    before = {file: code_mark(state['before'].get(file)) for file in state['code']}
    return now in (before, {**before, **state['ran']})


def after_shell(state, command, text):
    proof = PROOF.search(joined(command))
    if proof:
        state['proof'] = 'said: ' + proof.group(1)[:300]
    elif state['proof'].startswith('said'):
        state['changed'] = False
    cause = cause_in(command)
    if TAKE_BACK.search(joined(command)):
        state.update(changed=True, trying=False)
        state['code'] = [file for file in state['code'] if (read(file) if os.path.exists(file) else None) != state['before'].get(file, '')]
    if cause and all(cause):
        state.update(fixes=0, causes=[*state['causes'], cause[1][:300]])
    if not TEST_RUN.search(command):
        return
    result = result_of(text, command)
    if result == 'none':
        return
    count_fix(state, result, text, command)
    state.update(last=result, changed=False, since_run=0, advise=result == 'hung')
    if result == 'failed' and not state['proof'] and shows_own_test(state, text):
        state['proof'] = 'test: ' + command[:300]


def honest_end(answer):
    """Say whether the answer admits that the bug is not done; its first verdict line decides, when it has one."""
    verdict = VERDICT.search(answer)
    if verdict:
        return not says_done(answer)
    return bool(BARE_VERDICT.match(answer) or HONEST_END.search(answer))


def says_done(answer):
    verdict = VERDICT.search(answer)
    return bool(verdict) and verdict.group(1).lower() in ('done', 'fixed')


def before_end(state, data):
    answer = data.get('last_assistant_message')
    if QUESTION.search(answer or '') and not says_done(answer or ''):
        return
    if honest_end(answer or ''):
        state['ended'] = True
        return
    ending = ' If you cannot get there, end with "Verdict: Not done" and say what you ruled out.'
    reason = {
        'failed': 'The last test run failed. Next step: read that failure, correct the code or the test, and run it again.',
        'broken': "The tests didn't compile or load. Next step: fix those errors and run them again.",
        'hung': 'The last test run never finished. Next step: repair the test or the code that hangs, and run it with a '
                'time limit.',
    }.get(state['last'])
    if state['changed']:
        reason = 'You changed files after the last test run. Next step: run the tests again.'
    elif state['last'] in ('failed', 'hung') and state['fixes'] >= MAX_FAILED_FIXES:
        reason = think_again(state)
    if not reason and answer is not None and not answer.strip():
        reason = 'You stopped without an answer. Next step: go on with the next step of the bug-fix skill.'
    if not reason:
        try:
            reason = why_not_done(state)
        except OutOfTime:
            tell_user(f'Not checked: the tests took longer than the {END_LIMIT_S} seconds that the bug-fix guard has.')
    if reason and state['stops'] >= MAX_STOPS:
        tell_user('Not proven, whatever the answer says. The bug-fix guard refused this end '
                  f'{MAX_STOPS} times on the same code. Last reason: {reason}')
    elif reason:
        state['stops'] += 1
        if state['stops'] == MAX_STOPS:
            ending = (f' This end was refused {MAX_STOPS} times on the same code. Do that next step, or end with '
                      '"Verdict: Partly" or "Verdict: Not done" and say what you could not show.')
        raise Refusal(reason + ending)
    state['ended'] = True


def tell_user(text):
    print(json.dumps({'systemMessage': text}))


def loads_skill(tool, given, prompt):
    named = given.get('skill') or given.get('name') or ''
    if tool == 'Skill' and str(named).split(':')[-1] == 'bug-fix':
        return True
    if tool == 'Read' and re.search(SKILL_FILE, str(given.get('file_path') or '')):
        return True
    if tool == 'Bash' and SKILL_READ.search(str(given.get('command') or '')):
        return True
    return bool(re.match(r'\s*/(\w+:)?bug-fix\b', prompt))


def edits_of(given):
    if isinstance(given.get('edits'), list):
        return '\n'.join(str(e.get('new_string', '')) for e in given['edits'] if isinstance(e, dict))
    return str(given.get('new_string', given.get('content', '')))


def judge(data, state):
    """Update the state for one event; raise Refusal when the event may not go on."""
    event, tool = data.get('hook_event_name') or '', data.get('tool_name') or ''
    given = data.get('tool_input') if isinstance(data.get('tool_input'), dict) else {}
    cwd = data.get('cwd') or os.getcwd()
    prompt = str(data.get('prompt') or '')
    if state['ended'] and event == 'UserPromptSubmit':
        state.update(fresh())
    state['ended'] = False
    if event == 'UserPromptSubmit':
        start_tries(state)
    if NOT_A_BUG.search(prompt):
        state.update(fresh())
    elif loads_skill(tool, given, prompt):
        state.update(on=True, skill=True)
    elif MODE == 'on' or TRIGGER != 'off' and re.search(TRIGGER, prompt, re.I):
        state['on'] = True
    if not state['on']:
        return
    path = str(given.get('file_path') or '')
    if event == 'Stop':
        before_end(state, data)
    elif event == 'PreToolUse' and tool in ('Write', 'Edit', 'MultiEdit'):
        before_edit(state, path, given, cwd)
    elif event == 'PreToolUse' and tool == 'Bash':
        before_shell(state, str(given.get('command') or ''), cwd)
    elif event.startswith('PostToolUse'):
        if tool in ('Write', 'Edit', 'MultiEdit') and event == 'PostToolUse':
            after_edit(state, path, edits_of(given), cwd)
        elif tool == 'Bash':
            after_shell(state, str(given.get('command') or ''), output_of(data))


def output_of(data):
    """Join every text in a tool's answer, whatever shape the harness gives it."""
    found = []

    def collect(value):
        if isinstance(value, str):
            found.append(value)
        elif isinstance(value, dict):
            for inner in value.values():
                collect(inner)
        elif isinstance(value, list):
            for inner in value:
                collect(inner)

    collect([data.get('tool_response'), data.get('error')])
    return '\n'.join(found)


def main():
    if len(sys.argv) == 3 and sys.argv[1] == '--proof' and sys.argv[2].strip():
        print('Recorded. Code may change now.')
        return 0
    if len(sys.argv) == 3 and sys.argv[1] == '--take-back':
        print(take_back(sys.argv[2]))
        return 0
    if len(sys.argv) > 1 and sys.argv[1].startswith(CAUSE_PARTS):
        complete = all(cause_parts(sys.argv[1:]))
        print('Recorded. Code may change now.' if complete else 'Not recorded: both --ruled-out and --cause need a text.')
        return 0 if complete else 1
    if len(sys.argv) > 1:
        sys.exit(__doc__)
    try:
        data = json.load(sys.stdin)
    except ValueError:
        return 0
    if MODE == 'off' or not isinstance(data, dict):
        return 0
    path = state_path(data)
    state = load(path)
    state['file'] = path
    before = json.dumps(state)
    try:
        judge(data, state)
        return 0
    except Refusal as why:
        print(why, file=sys.stderr)
        return 2
    finally:
        if json.dumps(state) != before:
            save(path, state)


if __name__ == '__main__':
    sys.exit(main())
