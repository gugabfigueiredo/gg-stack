#!/usr/bin/env python3
"""Bug-fix guard. Holds an agent to the bug-fix skill's order while it uses that skill.

It switches on when the agent loads the bug-fix skill or the user's message asks for a fix,
and off with the user's next message once that bug is finished or given up, or when the user
writes "not a bug". A question to the user leaves it on.
Every refusal (exit 2, reason on stderr) names the next step. While it is on:

  - code changes only after a test the agent wrote or changed has failed
  - a test run that never finished counts as no proof, and the next one needs a time limit;
    the first edit or command after it is refused once, to say what usually makes a test hang
  - source files are changed with the edit tools, where the other guards see them
  - the agent may not end on failing, unfinished or outdated tests, unless it says
    the bug is not fixed, not proven or blocked, or asks something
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

Env:
  BUG_FIX_GUARD    auto (default), on (from the first call), off
  BUG_FIX_TRIGGER  regex for messages that ask for a fix, or off (default: built in, English)
  AGENT_STATE_DIR  where the state of a session is kept (default: ~/.agents/state)
  BUG_FIX_END_LIMIT_S  how long the guard's own test runs may take together (default: 200)

Fails open: a payload it can't read is allowed.
"""
import json
import os
import re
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
SKILL_FILE = r'\.(?:agents|claude|codex|gemini)/skills/bug-fix/SKILL\.md'
SKILL_READ = re.compile(r'^\s*(?:cat|head|sed -n)\b[^|;&]*' + SKILL_FILE)
HONEST_END = re.compile(r'\bnot (?:fixed|proven)\b|(?:^|:)[\s*_]*blocked\b', re.I | re.M)
QUESTION = re.compile(r'\?[\s*_]*\Z')

HANG_ADVICE = ('Most often the test itself is wrong. Check two things. Does it really wait? Then use fake time: in Go 1.25 '
               'or newer, put the whole body of the test, NewX calls included, inside synctest.Test(t, func(t *testing.T) '
               '{ ... }) from testing/synctest, and a minute passes at once. Does every wait have something that ends it? '
               'Each WaitGroup.Add needs its Done, each channel read its send. If the bug itself is a hang, let the test '
               'notice it and fail after a few seconds.')

NEW = {'on': False, 'skill': False, 'advise': False, 'proof': '', 'names': [], 'tests': [], 'last': 'none', 'changed': False,
       'originals': {}, 'blind': 0, 'refused': 0, 'since_run': 0, 'stops': 0, 'ended': False}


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
            return {**NEW, **json.load(f)}
    except (OSError, ValueError):
        return fresh()


def fresh():
    return dict(NEW, names=[], tests=[], originals={})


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
                with open(replaced[path], 'w') as f:
                    f.write(text)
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
        with open(path, errors='replace') as f:
            return f.read()
    except OSError:
        return ''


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


def before_edit(state, path, new, cwd):
    if GUARD_FILE.search(path):
        raise Refusal('The guards are not part of this bug. Next step: go on with the bug in the project itself.')
    if kind_of(path, cwd) == 'code' and not state['proof']:
        refuse_misnamed_test(path, new)
        state['advise'] = False
        show_it_first(state, path, cwd)
    if kind_of(path, cwd) != 'other':
        remember_original(state, os.path.join(cwd, path))
    if 'synctest' in new:
        state['advise'] = False
    advise_after_hang(state)


def before_shell(state, command, cwd):
    if PROOF.search(command):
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
    state.update(changed=True, stops=0)
    if kind == 'test':
        full = os.path.join(cwd, path)
        state['tests'] = sorted({*state['tests'], full})
        state['names'] = sorted({*state['names'], *names_in(new)})


def after_shell(state, command, text):
    proof = PROOF.search(command)
    if proof:
        state['proof'] = 'said: ' + proof.group(1)[:300]
    elif state['proof'].startswith('said'):
        state['changed'] = False
    if not TEST_RUN.search(command):
        return
    result = result_of(text, command)
    if result == 'none':
        return
    state.update(last=result, changed=False, since_run=0, advise=result == 'hung')
    if result == 'failed' and not state['proof'] and shows_own_test(state, text):
        state['proof'] = 'test: ' + command[:300]


def before_end(state, data):
    answer = data.get('last_assistant_message')
    if QUESTION.search(answer or ''):
        return
    if HONEST_END.search(answer or ''):
        state['ended'] = True
        return
    ending = ' If you cannot get there, end with "Not fixed" and say what you ruled out.'
    reason = {
        'failed': 'The last test run failed. Next step: read that failure, correct the code or the test, and run it again.',
        'broken': "The tests didn't compile or load. Next step: fix those errors and run them again.",
        'hung': 'The last test run never finished. Next step: repair the test or the code that hangs, and run it with a '
                'time limit.',
    }.get(state['last'])
    if state['changed']:
        reason = 'You changed files after the last test run. Next step: run the tests again.'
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
                      '"Not proven" and say what you could not show.')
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
        before_edit(state, path, edits_of(given), cwd)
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
