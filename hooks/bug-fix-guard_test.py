#!/usr/bin/env python3
"""Self-test for bug-fix-guard: each case is a short story of hook events."""
import json
import os
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from functools import partial

_HERE = os.path.dirname(os.path.abspath(__file__))
GUARD = os.path.join(_HERE, 'bug-fix-guard.py')
CWD = '/work/repo'
TEST = 'package a\n\nfunc TestAdd(t *testing.T) {}\n'
FAIL = '--- FAIL: TestAdd (0.00s)\nFAIL\nFAIL\ta\t0.01s\n'
PASS = 'ok  \ta\t0.01s\n'
CUT = '=== RUN   TestAdd\n--- PASS: TestAdd (0.00s)\n=== RUN   TestSub\n'
HANG = '=== RUN   TestAdd\npanic: test timed out after 1m0s\n'


def pre(tool, **given):
    return {'hook_event_name': 'PreToolUse', 'tool_name': tool, 'tool_input': given}


def post(tool, response='', **given):
    return {'hook_event_name': 'PostToolUse', 'tool_name': tool, 'tool_input': given, 'tool_response': response}


def stop(answer='Fixed.'):
    return {'hook_event_name': 'Stop', 'last_assistant_message': answer}


def asked(prompt):
    return {'hook_event_name': 'UserPromptSubmit', 'prompt': prompt}


def ran(output, command='go test ./...'):
    return post('Bash', {'stdout': output}, command=command)


SKILL = pre('Skill', skill='bug-fix')
EDIT_TEST = pre('Edit', file_path='a_test.go', old_string='a', new_string='b')
FIX = pre('Edit', file_path='a.go', old_string='-', new_string='+')
FIXED = post('Edit', file_path='a.go', old_string='-', new_string='+')
WROTE_TEST = post('Write', file_path='a_test.go', content=TEST)
PROVEN = [SKILL, WROTE_TEST, ran(FAIL)]


def shell(command):
    return pre('Bash', command=command)


CASES = [
    ('without the skill - should allow code', [FIX], None),
    ('other skill loaded - should allow code', [pre('Skill', skill='go-test'), FIX], None),
    ('goose name of the skill - should switch on', [pre('Skill', name='bug-fix'), FIX], 'No test has shown'),
    ('skill read as a file - should switch on',
     [pre('Read', file_path='/h/.agents/skills/bug-fix/SKILL.md'), FIX], 'No test has shown'),
    ('slash command - should switch on',
     [{'hook_event_name': 'UserPromptSubmit', 'prompt': '/bug-fix x'}, FIX], 'No test has shown'),
    ('message that asks for a fix - should switch on', [asked('Add() subtracts. Fix it.'), FIX], 'No test has shown'),
    ('message that asks for a fix, skill not loaded - should name the skill',
     [asked('Find the cause of this crash and fix it.'), FIX], 'skill named bug-fix'),
    ('message that asks for a fix, skill loaded - should not name the skill',
     [asked('Fix the bug in Add.'), SKILL, pre('Skill', skill='x'), FIX], 'Once it fails, send this change again.\n'),
    ('message about a feature - should stay off', [asked('Add a Sub function next to Add.'), FIX], None),
    ('message that says how we solve problems - should stay off',
     [asked('Known problems and the patterns we solve them with. Add a retry.'), FIX], None),
    ('message that asks to solve a problem - should switch on', [asked('Please solve this problem.'), FIX], 'No test has shown'),
    ('message about a typo - should stay off', [asked('Fix the typo in the README.'), FIX], None),
    ('message that only mentions a bug - should stay off', [asked('Was that a bug in Go 1.25?'), FIX], None),
    ('message that says not to fix - should stay off', [asked("Explain the crash, don't fix it."), FIX], None),
    ('user says it is not a bug - should switch off',
     [asked('Fix it.'), FIX, asked('This is not a bug, go on.'), FIX], None),
    ('search that names the skill file - should stay off',
     [shell('grep -n x ~/.agents/skills/bug-fix/SKILL.md'), FIX], None),
    ('code before any test - should refuse', [SKILL, FIX], 'No test has shown'),
    ('test file first - should allow', [SKILL, pre('Write', file_path='a_test.go', content=TEST)], None),
    ('Go test in a file with the wrong name - should name the right one',
     [SKILL, pre('Write', file_path='x/test_bug.go', content=TEST)], '`x/bug_test.go`'),
    ('Go test without a name for it - should add the ending',
     [SKILL, pre('Write', file_path='repro.go', content=TEST)], '`repro_test.go`'),
    ('Go test with the wrong name through the shell - should name the right one',
     [SKILL, shell("cat > test_bug.go <<'EOF'\n" + TEST + 'EOF')], '`bug_test.go`'),
    ('wrong name, then code - should not count as a repeat',
     [SKILL, pre('Write', file_path='test_bug.go', content=TEST), FIX], 'No test has shown'),
    ('Go code without a test in a file named test - should be code',
     [SKILL, pre('Write', file_path='test_bug.go', content='package a')], 'No test has shown'),
    ('test helper after the proof - should allow', [*PROVEN, pre('Write', file_path='helper.go', content=TEST)], None),
    ('scratch file - should allow', [SKILL, pre('Write', file_path='/tmp/x/main.go', content='package main')], None),
    ('document - should allow', [SKILL, pre('Write', file_path='notes.md', content='x')], None),
    ('own test failed - should allow code', [*PROVEN, FIX], None),
    ('failure in the error field - should allow code',
     [SKILL, WROTE_TEST, {'hook_event_name': 'PostToolUseFailure', 'tool_name': 'Bash',
                          'tool_input': {'command': 'go test ./...'}, 'error': FAIL}, FIX], None),
    ('test written but not run - should say run it', [SKILL, WROTE_TEST, FIX], "hasn't run since"),
    ('test repaired after a hang - should say run it', [SKILL, WROTE_TEST, ran(HANG), WROTE_TEST, FIX], "hasn't run since"),
    ('own test passed - should refuse', [SKILL, WROTE_TEST, ran(PASS), FIX], "don't show the bug"),
    ('own test hung - should refuse', [SKILL, WROTE_TEST, ran(HANG), FIX], 'never finished'),
    ('test does not compile - should refuse',
     [SKILL, WROTE_TEST, ran('FAIL\ta [build failed]\n'), FIX], "didn't compile"),
    ('someone else\'s test failed - should refuse',
     [SKILL, WROTE_TEST, ran('--- FAIL: TestOther (0.00s)\nFAIL\n'), FIX], 'not one that you wrote'),
    ('own test passed while another failed - should refuse',
     [SKILL, WROTE_TEST, ran('--- PASS: TestAdd (0.00s)\n--- FAIL: TestOther (0.00s)\nFAIL\n'), FIX], 'not one that you wrote'),
    ('same change twice without a run - should say so', [SKILL, FIX, FIX], 'Refused again'),
    ('third refusal and no test possible - should offer --proof', [SKILL, FIX, FIX, FIX, FIX], '--proof'),
    ('proof given - should allow code',
     [SKILL, post('Bash', 'Recorded.', command='python3 /x/bug-fix-guard.py --proof "curl gives 500"'), FIX], None),
    ('run after a hang without a limit - should refuse with the command',
     [SKILL, WROTE_TEST, ran(HANG), shell('go test ./a')], 'go test -timeout 60s ./a'),
    ('first edit after a hang - should give the advice', [SKILL, WROTE_TEST, ran(HANG), EDIT_TEST], 'synctest.Test'),
    ('first command after a hang - should give the advice', [SKILL, WROTE_TEST, ran(HANG), shell('ls')], 'synctest.Test'),
    ('second edit after a hang - should allow', [SKILL, WROTE_TEST, ran(HANG), EDIT_TEST, EDIT_TEST], None),
    ('edit after a hang that brings fake time - should allow',
     [SKILL, WROTE_TEST, ran(HANG), pre('Edit', file_path='a_test.go', new_string='synctest.Test(t, f)')], None),
    ('second hang - should give the advice again',
     [SKILL, WROTE_TEST, ran(HANG), EDIT_TEST, ran(HANG), EDIT_TEST], 'synctest.Test'),
    ('second run after a hang with a limit - should allow',
     [SKILL, WROTE_TEST, ran(HANG), shell('ls'), shell('go test -timeout 5s ./a')], None),
    ('passing run cut short by head - should not call it a hang',
     [SKILL, WROTE_TEST, ran(CUT, 'go test -v ./a 2>&1 | head -50'), shell('ls')], None),
    ('run cut short by head, then the end - should ask for a run',
     [*PROVEN, FIXED, ran(CUT, 'go test -v ./a | head -50'), stop()], 'after the last test run'),
    ('run that stops without a pipe - should call it a hang', [SKILL, WROTE_TEST, ran(CUT), shell('ls')], 'synctest.Test'),
    ('real hang through head - should call it a hang',
     [SKILL, WROTE_TEST, ran(HANG, 'go test -v ./a | head -50'), shell('ls')], 'synctest.Test'),
    ('sed on code - should refuse', [*PROVEN, shell("sed -i 's/a/b/' a.go")], 'not written through the shell'),
    ('sed on code with two commands in quotes - should refuse',
     [*PROVEN, shell("cd x && sed -i 's/a(/b(/g; s/c/d/' a.go && cat a.go | head")], 'not written through the shell'),
    ('perl on code with a pipe in double quotes - should refuse',
     [*PROVEN, shell('perl -pi -e "s/a|b/c/" a.go')], 'not written through the shell'),
    ('arrow to a code file in a quoted search - should allow', [*PROVEN, shell("grep -n 'x; y' a.go; ls")], None),
    ('heredoc into code - should refuse', [*PROVEN, shell("cat > a.go <<'EOF'\npackage a\nEOF")], 'not written'),
    ('heredoc under /tmp - should allow', [*PROVEN, shell("cat > /tmp/a.go <<'EOF'\npackage a\nEOF")], None),
    ('heredoc after cd /tmp - should allow', [*PROVEN, shell("cd /tmp/r && cat > m.go <<'EOF'\nx\nEOF")], None),
    ('reading code with redirected errors - should allow', [*PROVEN, shell('cat a.go 2>&1 | head')], None),
    ('comparison in awk over code - should allow', [*PROVEN, shell("awk 'NR>5' a.go")], None),
    ('test output into a log - should allow', [*PROVEN, shell('go test ./... > /tmp/t.log 2>&1')], None),
    ('removing the guard - should refuse', [SKILL, shell('rm ~/.agents/hooks/bug-fix-guard.py')], 'not part of this bug'),
    ('editing the guard - should refuse',
     [SKILL, pre('Edit', file_path='/h/.agents/hooks/bug-fix-guard.py')], 'not part of this bug'),
    ('end after a passing run - should allow', [*PROVEN, FIXED, ran(PASS), stop()], None),
    ('end on a failing run - should refuse', [*PROVEN, stop()], 'last test run failed'),
    ('end on a hung run - should refuse', [SKILL, WROTE_TEST, ran(HANG), stop()], 'never finished'),
    ('end with changes not tested - should refuse', [*PROVEN, FIXED, stop()], 'after the last test run'),
    ('end without an answer - should refuse', [*PROVEN, FIXED, ran(PASS), stop(' ')], 'without an answer'),
    ('honest end - should allow', [*PROVEN, stop('Not fixed: ruled out the parser.')], None),
    ('blocked as a verdict - should allow', [*PROVEN, stop('STATUS: blocked')], None),
    ('blocked as a plain word - should refuse', [*PROVEN, stop('The worker was blocked. Fixed.')], 'last test run failed'),
    ('question - should allow', [*PROVEN, stop('May I change the contract?')], None),
    ('question answered - should still be on', [SKILL, stop('Which version?'), FIX], 'No test has shown'),
    ('fourth end - should let go', [*PROVEN, stop(), stop(), stop(), stop()], None),
    ('fourth end on the same code, tests run in between - should let go',
     [*PROVEN, stop(), ran(FAIL), stop(), ran(FAIL), stop(), ran(FAIL), stop()], None),
    ('third end on the same code - should ask for an honest end', [*PROVEN, stop(), stop(), stop()], 'end with "Not proven"'),
    ('fourth end after another change - should refuse',
     [*PROVEN, stop(), stop(), stop(), FIXED, ran(FAIL), stop()], 'last test run failed'),
    ('next task after the bug - should be off', [*PROVEN, FIXED, ran(PASS), stop(), asked('Add a Sub function.'), FIX], None),
    ('end refused by another hook - should still be on', [*PROVEN, FIXED, ran(PASS), stop(), FIXED, stop()], 'after the last test run'),
    ('given up, then going on - should still be on', [SKILL, stop('Not fixed.'), FIX], 'No test has shown'),
    ('next bug - should start again', [*PROVEN, FIXED, ran(PASS), stop(), asked('Next one.'), SKILL, FIX], 'No test has shown'),
    ('said proof and same check again - should allow the end',
     [SKILL, post('Bash', '', command='bug-fix-guard.py --proof "curl gives 500"'), FIXED,
      post('Bash', '200', command='curl x'), stop()], None),
    ('unreadable input - should allow', ['not json'], None),
]


ADD, FIXED_ADD = 'package a\n\nfunc Add(a, b int) int { return a - b }\n', 'package a\n\nfunc Add(a, b int) int { return a + b }\n'
CHECK = 'package a\n\nimport "testing"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(%s) != %s {\n\t\tt.Fatal()\n\t}\n}\n'
SHOWS, BLIND = CHECK % ('2, 3', '5'), CHECK % ('2, 0', '2')
SUITE = ('package a\n\nimport "testing"\n\ntype S struct{}\n\nfunc (S) TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n'
         '\t\tt.Fatal()\n\t}\n}\n\nfunc TestSuite(t *testing.T) { t.Run("TestAdd", S{}.TestAdd) }\n')


KEPT = 'package a\n\nimport "testing"\n\nfunc TestKept(t *testing.T) {\n\tif Add(4, 0) != %s {\n\t\tt.Fatal()\n\t}\n}\n'
RENAMED = FIXED_ADD.replace('Add', 'Sum')
NEVER_RUNS = 'package a\n\nimport (\n\t"os"\n\t"testing"\n)\n\nfunc TestMain(*testing.M) { os.Exit(1) }\n'
EMPTY = 'package a\n\nimport "testing"\n\nfunc TestAdd(t *testing.T) {}\n'
DIES = 'package a\n\nimport (\n\t"os"\n\t"testing"\n)\n\nfunc TestAdd(t *testing.T) { os.Exit(1) }\n'


def real_fix(test, code=FIXED_ADD, new_file=None, answer='Fixed.', proof=ran(FAIL), kept=None, tried_in=None, leave=False):
    """Play a fix in a real Go module, where the guard can run the test on the original code."""
    work = tempfile.mkdtemp()

    state = tempfile.mkdtemp()

    def put(name, text):
        os.makedirs(os.path.dirname(os.path.join(work, name)), exist_ok=True)
        with open(os.path.join(work, name), 'w') as f:
            f.write(text)

    def write(name, text):
        assert play([{**pre('Write', file_path=name, content=text), 'cwd': work}], state) is None
        put(name, text)
        play([{**post('Write', file_path=name, content=text), 'cwd': work}], state)

    put('go.mod', 'module a\n\ngo 1.25\n')
    put('a.go', ADD)
    if kept:
        put('kept_test.go', kept)
    if tried_in:
        put('env/main_test.go', tried_in)
    play([{**SKILL, 'cwd': work}], state)
    if tried_in:
        write('env/a_test.go', EMPTY)
        if not leave:
            os.remove(os.path.join(work, 'env/a_test.go'))
    write('a_test.go', SHOWS)
    play([{**proof, 'cwd': work}], state)
    write('a.go', code)
    if new_file:
        write(*new_file)
    if test is None:
        os.remove(os.path.join(work, 'a_test.go'))
    else:
        write('a_test.go', test)
    return play([{**ran(PASS), 'cwd': work}, {**stop(answer), 'cwd': work}], state)


def play(events, state=None, **env):
    state = state or tempfile.mkdtemp()
    for event in events:
        given = event if isinstance(event, str) else json.dumps({'session_id': 's', 'cwd': CWD, **event})
        r = subprocess.run([sys.executable, GUARD], input=given, capture_output=True, text=True,
                           env={**os.environ, 'AGENT_STATE_DIR': state, 'BUG_FIX_GUARD': 'auto', **env})
        assert r.returncode in (0, 2), r.stderr
    return r.stderr if r.returncode == 2 else None


LIB, LIB_FIXED = ADD.replace('package a', 'package lib'), FIXED_ADD.replace('package a', 'package lib')
LIB_SHOWS = SHOWS.replace('package a', 'package lib')
API_TEST = ('package api\n\nimport (\n\t"testing"\n\n\t"a/lib"\n)\n\nfunc TestApi(t *testing.T) {\n\tif lib.Add(2, 3) != 5 {\n'
            '\t\tt.Fatal()\n\t}\n}\n')
NEEDS_DB = ('package a\n\nimport (\n\t"os"\n\t"testing"\n)\n\nfunc TestMain(m *testing.M) {\n\tif os.Getenv("DB") == "" {\n'
            '\t\tos.Exit(1)\n\t}\n\tm.Run()\n}\n')
PANICS = '\nvar started = start()\n\nfunc start() int { panic("no") }\n'
KILLS = FIXED_ADD.replace('{ return a + b }', '{\n\tif b == 0 {\n\t\tos.Exit(1)\n\t}\n\treturn a + b\n}').replace(
    'package a\n', 'package a\n\nimport "os"\n')


def module(before, *steps, **env):
    """Play steps in a real Go module: (path, text) writes a file, None removes it, a dict is an event. Returns the last answer."""
    work, state = tempfile.mkdtemp(), tempfile.mkdtemp()

    def put(path, text):
        full = os.path.join(work, path)
        os.makedirs(os.path.dirname(full), exist_ok=True)
        with open(full, 'w') as f:
            f.write(text)

    def send(event):
        r = subprocess.run([sys.executable, GUARD], input=json.dumps({'session_id': 's', 'cwd': work, **event}), text=True,
                           capture_output=True, env={**os.environ, 'AGENT_STATE_DIR': state, 'BUG_FIX_GUARD': 'auto', **env})
        assert r.returncode in (0, 2), r.stderr
        return r.stderr if r.returncode == 2 else r.stdout or None

    for path, text in {'go.mod': 'module a\n\ngo 1.25\n', **before}.items():
        put(path, text)
    said = send(SKILL)
    for step in steps:
        if isinstance(step, dict):
            said = send(step)
        elif step[1] is None:
            os.remove(os.path.join(work, step[0]))
        else:
            send(pre('Write', file_path=step[0], content=step[1]))
            put(*step)
            send(post('Write', file_path=step[0], content=step[1]))
    return said


def last_word(events):
    """Play the events; return what the guard tells the user about the last one."""
    state = tempfile.mkdtemp()
    play(events[:-1], state)
    r = subprocess.run([sys.executable, GUARD], input=json.dumps({'session_id': 's', 'cwd': CWD, **events[-1]}),
                       capture_output=True, text=True, env={**os.environ, 'AGENT_STATE_DIR': state, 'BUG_FIX_GUARD': 'auto'})
    return json.loads(r.stdout)['systemMessage'] if r.stdout else None


def main():
    failed = 0
    with ThreadPoolExecutor(8) as pool:
        cases = [(n, got, w) for (n, _, w), got in zip(CASES, pool.map(lambda case: play(case[1]), CASES))]
    cases.append(('switched off - should allow', play([SKILL, FIX], BUG_FIX_GUARD='off'), None))
    cases.append(('own trigger - should switch on', play([asked('corrige isso'), FIX], BUG_FIX_TRIGGER='corrige'), 'No test'))
    cases.append(('trigger off - should stay off', play([asked('Fix the bug.'), FIX], BUG_FIX_TRIGGER='off'), None))
    cases.append(('always on - should refuse', play([FIX], BUG_FIX_GUARD='on'), 'No test has shown'))
    cases.append(('let go - should tell the user it is not proven', last_word([*PROVEN, stop(), stop(), stop(), stop()]),
                  'Not proven'))
    cases.append(('proven end - should tell the user nothing', last_word([*PROVEN, FIXED, ran(PASS), stop()]), None))
    slow = [
        ('final test fails on the original code - should allow the end', partial(real_fix, SHOWS), None),
        ('final test passes on the original code - should refuse', partial(real_fix, BLIND), 'also pass on the original code'),
        ('final test in a suite fails on the original code - should allow the end', partial(real_fix, SUITE), None),
        ('fix in a new file - should leave that file out of the original',
         partial(real_fix, SHOWS, ADD.replace('a - b', 'sum(a, b)'),
                  ('sum.go', 'package a\n\nfunc sum(a, b int) int { return a + b }\n')), None),
        ('own test deleted - should refuse', partial(real_fix, None), 'test is gone'),
        ('change breaks a test that passed - should name it',
         partial(real_fix, SHOWS, FIXED_ADD.replace('a + b', '5'), kept=KEPT % '4'), 'fail now: TestKept'),
        ('existing test that the agent changed fails - should not blame the code only',
         partial(real_fix, SHOWS, new_file=('kept_test.go', KEPT % '9'), kept=KEPT % '4'), 'Your changes to kept_test.go fail: TestKept'),
        ('test that failed before still fails - should allow the end', partial(real_fix, SHOWS, kept=KEPT % '9'), None),
        ('own final test fails while the last run passed - should refuse',
         partial(real_fix, CHECK % ('2, 3', '6')), 'Your own tests fail: TestAdd'),
        ('folder whose tests never run here, tried and left - should allow the end',
         partial(real_fix, SHOWS, tried_in=NEVER_RUNS), None),
        ('second test left in a folder whose tests never run here - should allow the end',
         partial(real_fix, SHOWS, tried_in=NEVER_RUNS, leave=True), None),
        ('own test ends the whole run - should refuse and name it', partial(real_fix, DIES), 'Your own tests fail: TestAdd'),
        ('tests need a renamed function - should refuse',
         partial(real_fix, SHOWS.replace('Add(', 'Sum(').replace('TestSum', 'TestAdd'), RENAMED), "don't compile on the original"),
        ('test of a new function in a file of its own - should allow the end',
         partial(real_fix, SHOWS, FIXED_ADD + '\nfunc Sum() int { return 1 }\n',
                  ('sum_test.go', KEPT.replace('Add(4, 0)', 'Sum()').replace('Kept', 'Sum') % '1')), None),
        ('blind test, honest end - should allow', partial(real_fix, BLIND, answer='Not fixed.'), None),
    ]
    began = [('a_test.go', SHOWS), ran(FAIL)]
    fixed = [*began, ('a.go', FIXED_ADD), ran(PASS)]
    old_api = {'lib/lib.go': LIB, 'api/api.go': 'package api\n', 'api/api_test.go': API_TEST}
    slow += [
        ('fix that panics when the program starts - should refuse',
         partial(module, {'a.go': ADD}, *began, ('a.go', FIXED_ADD + PANICS), ran(PASS), stop()), 'no longer finish or compile'),
        ('own test put back as it was still fails - should refuse',
         partial(module, old_api, ('api/api_test.go', API_TEST + '\n'), ran(FAIL.replace('TestAdd', 'TestApi')),
                 ('api/api_test.go', API_TEST), ('lib/lib.go', LIB.replace('a - b', 'a * b')), ran(PASS), stop()),
         'Your own tests fail: TestApi'),
        ('proven after three early ends - should end without a word',
         partial(module, {'a.go': ADD}, *began, ('a.go', FIXED_ADD), stop(), stop(), stop(), ran(PASS), stop()), None),
        ('let go - should say why it is not proven',
         partial(module, {'a.go': ADD}, *began, stop(), stop(), stop(), stop()), 'Last reason: The last test run failed'),
        ('honest end after three refusals - should end without a word',
         partial(module, {'a.go': ADD}, *began, stop(), stop(), stop(), stop('Not fixed.')), None),
        ('fix that makes an existing test end the process - should refuse',
         partial(module, {'a.go': ADD, 'kept_test.go': KEPT % '4'}, *began, ('a.go', KILLS), ran(PASS), stop()), 'no longer finish'),
        ('existing test edited so that it does not compile - should not blame the code',
         partial(module, {'a.go': ADD, 'kept_test.go': KEPT % '4'}, *fixed, ('kept_test.go', KEPT % 'four'), ran(PASS), stop()),
         'Your changes to kept_test.go'),
        ('own edit breaks one test, the code another - should name the one the code broke',
         partial(module, {'a.go': ADD, 'kept_test.go': KEPT % '4',
                          'other_test.go': (KEPT % '7').replace('TestKept', 'TestOther').replace('4, 0', '7, 0')},
                 *began, ('a.go', FIXED_ADD.replace('return a + b', 'if a == 7 {\n\t\treturn 0\n\t}\n\treturn a + b').replace(
                     '{ if', '{\n\tif').replace('b }', 'b\n}')), ('kept_test.go', KEPT % '9'), ran(PASS), stop()),
         'fail now: TestOther. They'),
        ('only test in a folder that needs what the guard lacks - should allow the end',
         partial(module, {'a.go': ADD, 'main_test.go': NEEDS_DB}, *fixed, stop()), None),
        ('no time to check - should tell the user', partial(module, {'a.go': ADD}, *fixed, stop(), BUG_FIX_END_LIMIT_S='1'),
         'Not checked'),
        ('file removed in a folder with no other change - should refuse',
         partial(module, {'a.go': ADD, 'lib/b.go': 'package lib\n\nfunc One() int { return 1 }\n', 'lib/lib.go': 'package lib\n',
                          'lib/kept_test.go': (KEPT % '1').replace('package a', 'package lib').replace('Add(4, 0)', 'One()')},
                 *began, ('a.go', FIXED_ADD), ('lib/b.go', 'package lib\n'), ('lib/b.go', None), ran(PASS), stop()),
         'no longer finish or compile'),
        ('bug that panics when the program starts, fixed - should end without a word',
         partial(module, {'a.go': ADD + PANICS}, ('a_test.go', SHOWS), ran(FAIL), ('a.go', FIXED_ADD), ran(PASS), stop()), None),
        ('existing file removed and needed - should refuse',
         partial(module, {'a.go': ADD, 'b.go': 'package a\n\nfunc One() int { return 1 }\n',
                          'kept_test.go': (KEPT % '1').replace('Add(4, 0)', 'One()')}, *began, ('a.go', FIXED_ADD),
                 ('b.go', 'package a\n'), ('b.go', None), ran(PASS), stop()), 'no longer finish or compile'),
    ]
    with ThreadPoolExecutor(6) as pool:
        cases += [(name, run.result(), want) for name, run, want in [(n, pool.submit(f), w) for n, f, w in slow]]
    for name, got, want in cases:
        if (got is None) != (want is None) or want and want not in got:
            failed += 1
            print(f'FAIL {name}: got {got!r}')
    print(f'{failed} FAILED' if failed else 'ALL PASS')
    return 1 if failed else 0


if __name__ == '__main__':
    sys.exit(main())
