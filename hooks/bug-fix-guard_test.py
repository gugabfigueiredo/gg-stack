#!/usr/bin/env python3
"""Self-test for bug-fix-guard: each case is a short story of hook events."""
import json
import os
import re
import shutil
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
FAILED_FIX = [FIXED, ran(FAIL)]
TWICE = [*PROVEN, *FAILED_FIX, *FAILED_FIX]
FAIL_OTHER = FAIL + '--- FAIL: TestSub (0.00s)\n'


def shell(command):
    return pre('Bash', command=command)


def found(cause, ruled_out='Add adds', event=post):
    return event('Bash', command=f'python3 /x/bug-fix-guard.py --ruled-out "{ruled_out}" --cause "{cause}"')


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
    ('verdict not done - should allow', [*PROVEN, stop('Verdict: Not done. Ruled out the parser.')], None),
    ('verdict partly, in bold - should allow', [*PROVEN, stop('**Verdict:** **Partly**, never reproduced.')], None),
    ('verdict under a heading - should allow', [*PROVEN, stop('## Verdict\n\nNot done: ruled out the parser.')], None),
    ('not done without the word verdict - should allow', [*PROVEN, stop('**Not done**: ruled out the parser.')], None),
    ('partly as a plain word - should refuse', [*PROVEN, stop('Partly because of the cache, it broke. Fixed.')], 'last test run failed'),
    ('verdict done, another bug not fixed - should refuse',
     [*PROVEN, stop('Verdict: Done. The same mistake in b.go is not fixed.')], 'last test run failed'),
    ('verdict done, a line that starts with partly - should refuse',
     [*PROVEN, stop('Verdict: Done\n\nPartly, this came from the cache.')], 'last test run failed'),
    ('verdict not done, then done for a part - should go by the first', [*PROVEN, stop('Verdict: Not done\nVerdict: Done for TestSub')], None),
    ('verdict partly, then the empty record line - should allow',
     [*PROVEN, stop('Verdict: Partly, never reproduced.\n\nVerdict: Done / Partly / Not done, what shows it')], None),
    ('only the empty record line - should refuse', [*PROVEN, stop('Verdict: Done | Partly | Not done')], 'last test run failed'),
    ('numbered final verdict, two spaces - should allow', [*PROVEN, stop('1. **Final verdict (Add):** _Not  done_')], None),
    ('fixed, leftovers under not done - should refuse', [*PROVEN, stop('Fixed it.\n\n### Not done\n- No PR opened')], 'last test run failed'),
    ('verdict in an old word, another bug not fixed - should refuse',
     [*PROVEN, stop('Verdict: Fixed. The same mistake in b.go is not fixed.')], 'last test run failed'),
    ('verdict done, then a question - should refuse', [*PROVEN, stop('Verdict: Done\n\nShall I open a PR?')], 'last test run failed'),
    ('verdict not done, then a question - should allow', [*PROVEN, stop('Verdict: Not done. Which version runs there?')], None),
    ('blocked as a verdict - should allow', [*PROVEN, stop('STATUS: blocked')], None),
    ('blocked as a plain word - should refuse', [*PROVEN, stop('The worker was blocked. Fixed.')], 'last test run failed'),
    ('question - should allow', [*PROVEN, stop('May I change the contract?')], None),
    ('question answered - should still be on', [SKILL, stop('Which version?'), FIX], 'No test has shown'),
    ('fourth end - should let go', [*PROVEN, stop(), stop(), stop(), stop()], None),
    ('fourth end on the same code, tests run in between - should let go',
     [*PROVEN, stop(), ran(FAIL), stop(), ran(FAIL), stop(), ran(FAIL), stop()], None),
    ('third end on the same code - should ask for an honest end', [*PROVEN, stop(), stop(), stop()], 'end with "Verdict: Partly"'),
    ('fourth end after another change - should refuse',
     [*PROVEN, stop(), stop(), stop(), FIXED, ran(FAIL), stop()], 'last test run failed'),
    ('next task after the bug - should be off', [*PROVEN, FIXED, ran(PASS), stop(), asked('Add a Sub function.'), FIX], None),
    ('end refused by another hook - should still be on', [*PROVEN, FIXED, ran(PASS), stop(), FIXED, stop()], 'after the last test run'),
    ('given up, then going on - should still be on', [SKILL, stop('Not fixed.'), FIX], 'No test has shown'),
    ('next bug - should start again', [*PROVEN, FIXED, ran(PASS), stop(), asked('Next one.'), SKILL, FIX], 'No test has shown'),
    ('said proof and same check again - should allow the end',
     [SKILL, post('Bash', '', command='bug-fix-guard.py --proof "curl gives 500"'), FIXED,
      post('Bash', '200', command='curl x'), stop()], None),
    ('one failed fix - should allow the next', [*PROVEN, *FAILED_FIX, FIX], None),
    ('two failed fixes - should refuse the third and say how to go on', [*TWICE, FIX], '--take-back'),
    ('two failed fixes that hang - should refuse the third', [*PROVEN, FIXED, ran(HANG), FIXED, ran(HANG), FIX],
     '2 fixes in a row left TestAdd failing'),
    ('two failed fixes, test run again and again - should count each fix once', [*PROVEN, *FAILED_FIX, ran(FAIL), ran(FAIL), FIX], None),
    ('fixes that do not compile - should not count', [*PROVEN, FIXED, ran('FAIL\ta [build failed]\n'), FIXED, ran(FAIL), FIX], None),
    ('only the test changed - should not count as a fix', [*PROVEN, WROTE_TEST, ran(FAIL), WROTE_TEST, ran(FAIL), FIX], None),
    ('second fix leaves fewer tests failing - should not count',
     [SKILL, WROTE_TEST, ran(FAIL_OTHER), FIXED, ran(FAIL_OTHER), FIXED, ran(FAIL), FIX], None),
    ('fix that works in between - should count from there', [*PROVEN, *FAILED_FIX, FIXED, ran(PASS), *FAILED_FIX, FIX], None),
    ('other tests pass after a failed fix - should still count it', [*PROVEN, *FAILED_FIX, ran(PASS), *FAILED_FIX, FIX], 'in a row'),
    ('two failed fixes, then the test - should allow', [*TWICE, EDIT_TEST], None),
    ('two failed fixes, then a command - should allow', [*TWICE, shell('go test ./...')], None),
    ('two failed fixes, then the end - should say how to go on', [*TWICE, stop()], '--take-back'),
    ('two failed fixes, then an honest end - should allow', [*TWICE, stop('Not fixed: ruled out the sum.')], None),
    ('different cause recorded - should allow code', [*TWICE, found('b is negative: got -1'), FIX], None),
    ('cause without what was ruled out - should refuse', [*TWICE, found('b is negative', '', pre)], 'both parts'),
    ('cause with an open quote - should refuse',
     [*TWICE, shell('python3 /x/bug-fix-guard.py --ruled-out "a --cause b')], 'both parts'),
    ('cause without what was ruled out, sent all the same - should still refuse code', [*TWICE, found('b is negative', ''), FIX], 'in a row'),
    ('the cause that was ruled out - should refuse', [*TWICE, found('Adds, add.', 'add adds', pre)], 'already ruled out'),
    ('a cause recorded before - should refuse',
     [*TWICE, found('b is negative'), *FAILED_FIX, *FAILED_FIX, found('B is negative!', 'x', pre)], 'already ruled out'),
    ('two more failed fixes after a new cause - should refuse and list it',
     [*TWICE, found('b is negative'), *FAILED_FIX, *FAILED_FIX, FIX], 'did not lead to a fix: b is negative'),
    ('third cause failed too - should offer the honest end',
     [*TWICE, found('c1'), *FAILED_FIX, *FAILED_FIX, found('c2'), *FAILED_FIX, *FAILED_FIX, found('c3'), *FAILED_FIX, *FAILED_FIX, FIX],
     'end with "Verdict: Not done"'),
    ('cause over several lines - should allow code',
     [*TWICE, post('Bash', command='python3 /x/bug-fix-guard.py \\\n--ruled-out "a" \\\n--cause "b"'), FIX], None),
    ('cause with an arrow, guard in its usual folder - should allow',
     [*TWICE, shell('python3 /h/.agents/hooks/bug-fix-guard.py --ruled-out "y -> z" \\\n--cause "rm of b"')], None),
    ('cause written with = - should allow code',
     [*TWICE, post('Bash', command='python3 /x/bug-fix-guard.py --ruled-out="a" --cause="b"'), FIX], None),
    ('cause that starts and ends with angle brackets - should allow',
     [*TWICE, found('<nil> from load, printed: err=<nil>', 'a', pre)], None),
    ('fewer tests fail, all of them chosen by the filter - should not count',
     [SKILL, WROTE_TEST, ran(FAIL + '    --- FAIL: TestAdd/x (0s)\n'), FIXED, ran(FAIL, 'go test -run TestAdd .'), *FAILED_FIX, FIX], None),
    ('fewer tests fail because the run stops at the first - should count',
     [SKILL, WROTE_TEST, ran(FAIL_OTHER), FIXED, ran(FAIL, 'go test -failfast .'), *FAILED_FIX, FIX], 'in a row'),
    ('pytest on another file passes - should stay stopped',
     [SKILL, post('Write', file_path='test_a.py', content='def test_add(): pass'), *[ran('FAILED test_a.py::test_add - x'),
      post('Edit', file_path='a.py', old_string='-', new_string='+')] * 2, ran('FAILED test_a.py::test_add - x'), FIXED,
      ran('3 passed', 'pytest test_other.py'), FIX], 'in a row'),
    ('proof over two lines - should allow code',
     [SKILL, post('Bash', command='python3 /x/bug-fix-guard.py \\\n  --proof "curl gives 500"'), FIX], None),
    ('placeholder left in - should refuse', [*TWICE, found('<a different cause>', 'a', pre)], 'both parts'),
    ('part of the failing test run alone - should count the fix',
     [SKILL, WROTE_TEST, ran(FAIL_OTHER), FIXED, ran(FAIL, 'go test -run TestAdd .'), *FAILED_FIX, FIX], 'in a row'),
    ('existing test named with --proof, two failed fixes - should refuse the third',
     [SKILL, post('Bash', command='bug-fix-guard.py --proof "TestOld fails"'),
      *[FIXED, ran('--- FAIL: TestOld (0.00s)\nFAIL\n')] * 2, FIX], 'in a row'),
    ('stopped, then the tests do not compile, then the end - should say that',
     [*TWICE, WROTE_TEST, ran('FAIL\ta [build failed]\n'), stop()], "didn't compile"),
    ('edits in a shape that is not known - should allow', [*PROVEN, pre('MultiEdit', file_path='a.go', edits=['a', None])], None),
    ('next bug after two failed fixes - should count from zero',
     [*TWICE, stop('Not fixed.'), asked('Next one.'), *PROVEN, *FAILED_FIX, FIX], None),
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


def change(old, new):
    return pre('Edit', file_path='a.go', old_string=old, new_string=new)


def taken_back():
    """Run the command that a refusal names. Returns what is wrong afterwards, or None."""
    work, state = tempfile.mkdtemp(), tempfile.mkdtemp()
    first = b'package a\r\n// \xe9\r\nfunc Add(a, b int) int { return a - b }\r\n'
    full = {name: os.path.join(work, name) for name in ('a.go', 'new.go', 'a_test.go')}
    with open(full['a.go'], 'wb') as f:
        f.write(first)
    events = [SKILL]
    for name, text in (('a_test.go', SHOWS), ('a.go', FIXED_ADD), ('new.go', 'package a\n'), ('a.go', ADD)):
        given = {'file_path': name, 'content': text}
        assert play([{**e, 'cwd': work} for e in [*events, pre('Write', **given)]], state) is None, name
        with open(full[name], 'w') as f:
            f.write(text)
        play([{**post('Write', **given), 'cwd': work}], state)
        events = [ran(FAIL)]
    said = play([{**e, 'cwd': work} for e in [*events, FIX]], state)
    command = re.search('`(python3 [^`]* --take-back [^`]*)`', said or '')
    if not command:
        return f'no command in {said}'
    done = subprocess.run(command.group(1), shell=True, capture_output=True, text=True).stdout
    with open(full['a.go'], 'rb') as f:
        if f.read() != first:
            return 'a.go is not as it was'
    if os.path.exists(full['new.go']) or not os.path.exists(full['a_test.go']):
        return 'new.go should be gone, and the test should be there'
    copies = re.search(r'What was there is in (\S+)\.$', done)
    kept = {}
    for name in os.listdir(copies.group(1)) if copies else []:
        with open(os.path.join(copies.group(1), name)) as f:
            kept[name.split('-')[-1]] = f.read()
    if kept != {'a.go': ADD, 'new.go': 'package a\n'}:
        return f'copies: {kept}'
    if 'maybe by a person' in done:
        return 'nobody else changed a file'
    used = post('Bash', done, command=command.group(1))
    return play([{**e, 'cwd': work} for e in [used, ran(FAIL), found('b'), FIX]], state)


class Stopped:
    """A real folder where two fixes of one.go and two.go have failed."""

    def __init__(self, first=ADD, paths=('a.go', 'lib/b.go')):
        self.work, self.state, self.paths = tempfile.mkdtemp(), tempfile.mkdtemp(), paths
        for path in paths:
            self.put(path, first)
        self.play(*PROVEN)
        for path in paths:
            self.fix(path, FIXED_ADD)

    def put(self, path, text):
        os.makedirs(os.path.dirname(os.path.join(self.work, path)), exist_ok=True)
        with open(os.path.join(self.work, path), 'w', newline='') as f:
            f.write(text)

    def text(self, path):
        with open(os.path.join(self.work, path), newline='') as f:
            return f.read()

    def play(self, *events):
        return play([{**e, 'cwd': self.work} for e in events], self.state)

    def fix(self, path, text, *then):
        self.play(pre('Write', file_path=path, content=text))
        self.put(path, text)
        self.play(post('Write', file_path=path, content=text), *(then or [ran(FAIL)]))

    def take_back(self):
        command = f'python3 {GUARD} --take-back {self.state}/run/bug-fix-guard-s.json'
        done = subprocess.run(command, shell=True, capture_output=True, text=True)
        self.play(post('Bash', done.stdout, command=command))
        return done.stdout + done.stderr


def earlier_bug_stays():
    at = Stopped()
    at.fix('a.go', FIXED_ADD + '\n', ran(PASS))
    at.fix('lib/b.go', ADD)
    at.take_back()
    return None if at.text('a.go') == FIXED_ADD + '\n' else 'the fix that worked is gone'


def earlier_task_stays():
    at = Stopped()
    at.play(stop('Shall I go on?'), asked('Yes. Now fix the bug in b.'))
    at.take_back()
    return at.play(pre('Write', file_path='a.go', content=ADD * 2)) or (None if at.text('a.go') == FIXED_ADD else 'undone')


def folder_gone():
    at = Stopped(paths=('a.go', 'lib/b.go'))
    shutil.rmtree(os.path.join(at.work, 'lib'))
    done = at.take_back()
    return None if (at.text('a.go'), at.text('lib/b.go')) == (ADD, ADD) and 'What was there is in' in done else done


def two_spellings():
    at = Stopped(paths=('./a.go', 'a.go'))
    at.put('a.go', FIXED_ADD)
    at.take_back()
    return None if at.text('a.go') == ADD else 'the first fix is still there'


def changed_by_a_person():
    at = Stopped()
    at.put('a.go', FIXED_ADD + '// mine\n')
    return None if 'maybe by a person' in at.take_back() else 'not said'


def made_by_a_person():
    at = Stopped()
    at.play(pre('Write', file_path='mine.go', content='package a\n'))
    at.put('mine.go', 'package a\n')
    at.take_back()
    return None if os.path.exists(os.path.join(at.work, 'mine.go')) else 'their file is gone'


def undone_by_hand():
    at = Stopped(paths=('a.go',))
    at.play(pre('Write', file_path='a.go', content=ADD))
    at.put('a.go', ADD)
    at.play(post('Write', file_path='a.go', content=ADD), ran(FAIL))
    return at.play(FIX)


def undone_before_the_run():
    at = Stopped(paths=('a.go',))
    at.fix('a.go', ADD.replace('-', '*'), shell('ls'))
    at.fix('a.go', ADD)
    return at.play(FIX)


def windows_lines():
    at = Stopped(first=ADD.replace('\n', '\r\n'))
    at.put('a.go', 'package a\r\n\r\nfunc Add(a, b int) int {\r\n\treturn a + b\r\n}\r\n')
    fix = at.play(change('{\n\treturn a + b', '{\n\treturn a * b'))
    return at.play(change('{\n\treturn a + b', '{\n\tprintln(a)\n\treturn a + b')) if 'in a row' in (fix or '') else 'fix allowed'


def other_package_passes(command, output):
    at = Stopped()
    at.put('go.mod', 'module example.com/x\n')
    at.play(FIXED, ran(output, command))
    return at.play(FIX)


def take_back_after(then):
    at = Stopped(paths=('a.go',))
    at.play(ran(FAIL))
    at.put('a.go', FIXED_ADD + '\nfunc User() {}\n')
    then(at)
    return at.take_back()


def person_in_between():
    done = take_back_after(lambda at: at.fix('a.go', FIXED_ADD + '\nfunc User() {}\nvar x = 1\n'))
    return None if 'maybe by a person' in done else done


def taken_back_then_a_person():
    at = Stopped()
    at.take_back()
    at.put('a.go', ADD + '\nfunc User() {}\n')
    at.play(found('b'))
    at.fix('a.go', FIXED_ADD + '\nfunc User() {}\n')
    at.take_back()
    return None if at.text('a.go') == ADD + '\nfunc User() {}\n' else 'their function is gone'


def proof_then_works():
    at = Stopped(paths=())
    at.play(asked('Fix the crash.'), post('Bash', command='bug-fix-guard.py \\\n --proof "TestOld fails"'))
    old = '--- FAIL: TestOld (0.00s)\nFAIL\n'
    at.fix('a.go', ADD, ran(old))
    at.fix('a.go', FIXED_ADD, ran(PASS))
    at.fix('b.go', ADD, ran(old))
    return at.play(pre('Write', file_path='b.go', content=FIXED_ADD))


def debug_test_passes():
    at = Stopped()
    at.put('a_test.go', TEST)
    at.fix('print_test.go', 'package a\n\nfunc TestPrint(t *testing.T) {}\n', ran(PASS, 'go test -v -run TestPrint .'))
    return at.play(FIX)


def undone(text):
    at = Stopped(paths=('a.go',))
    at.fix('a.go', ADD.replace('-', '*'), shell('ls'))
    at.fix('a.go', text)
    return at.play(FIX)


def half_taken_back():
    at = Stopped(paths=('a.go',))
    at.fix('a.go', FIXED_ADD + 'var x = 1\n', shell('ls'))
    at.put('a.go', FIXED_ADD + 'var x = 1\nvar y = 1\n')
    at.play(ran(FAIL), found('b'))
    at.fix('a.go', FIXED_ADD + 'var x = 1\n')
    at.fix('a.go', FIXED_ADD)
    return at.play(FIX)


def bracket_above():
    above = 'package a\n\nfunc Add(a, b int) int {\n\tprintln(`(`) // (\n\treturn a + b\n}\n'
    at = Stopped(first=above.replace('+', '-'), paths=('a.go',))
    at.fix('a.go', above)
    at.fix('a.go', above.replace('+', '*'))
    return at.play(change('a * b', 'a / b'))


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
    lines = 'package a\n\nfunc Add(a, b int) int {\n\treturn a - b\n}\n'
    tried = [*began, ('a.go', lines.replace('-', '*')), ran(FAIL), ('a.go', lines.replace('-', '/')), ran(FAIL)]
    prints = lines.replace('\treturn', '\tfmt.Println(a, b)\n\treturn').replace('a\n', 'a\n\nimport "fmt"\n', 1)
    turned = 'package a\n\n}\n\treturn a / b\nfunc Add(a, b int) int {\n'
    slow += [
        ('stopped, a print on top of the last fix - should allow',
         partial(module, {'a.go': lines}, *tried, change('\treturn', '\tfmt.Println(a, b)\n\treturn')), None),
        ('stopped, a print in the code put back - should allow',
         partial(module, {'a.go': lines}, *tried, pre('Write', file_path='a.go', content=prints)), None),
        ('stopped, code put back by hand - should allow',
         partial(module, {'a.go': lines}, *tried, pre('Write', file_path='a.go', content=lines)), None),
        ('stopped, code put back with an edit - should allow',
         partial(module, {'a.go': lines}, *tried, change('a / b', 'a - b')), None),
        ('stopped, another fix with an edit - should refuse',
         partial(module, {'a.go': lines}, *tried, change('a / b', 'a + b')), 'in a row'),
        ('stopped, one of several edits is a fix - should refuse',
         partial(module, {'a.go': lines}, *tried, pre('MultiEdit', file_path='a.go', edits=[
             {'old_string': '\treturn', 'new_string': '\tprintln(a)\n\treturn'}, {'old_string': 'a / b', 'new_string': 'a + b'}])),
         'in a row'),
        ('stopped, lines of the original left out - should refuse',
         partial(module, {'a.go': lines}, *tried, pre('Write', file_path='a.go', content='package a\n')), 'in a row'),
        ('stopped, the same lines in another order - should refuse',
         partial(module, {'a.go': lines}, *tried, pre('Write', file_path='a.go', content=turned)), 'in a row'),
        ('prints only, the test still fails - should not count as a fix',
         partial(module, {'a.go': lines}, *began, ('a.go', lines.replace('-', '*')), ran(FAIL), ('a.go', lines), ran(FAIL),
                 ('a.go', prints), ran(FAIL), change('a - b', 'a + b')), None),
        ('stopped, a print over several lines and in an import block - should allow',
         partial(module, {'a.go': lines}, *tried, pre('Write', file_path='a.go', content=lines.replace('-', '/').replace(
             'a\n', 'a\n\nimport (\n\t"fmt"\n)\n', 1).replace('\treturn', '\tfmt.Printf(\n\t\t"%d (\\n",\n\t\ta,\n\t)\n\treturn'))), None),
        ('stopped, a bracket in a print hides a fix - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn a / b', '\tprintln("(")\n\treturn a + b')), 'in a row'),
        ('fix that worked, then two that did not - should take back only those', earlier_bug_stays, None),
        ('new message from the user - should start again', earlier_task_stays, None),
        ('folder of a changed file is gone - should restore everything', folder_gone, None),
        ('one file under two spellings - should restore the first version', two_spellings, None),
        ('file changed after the last edit - should say so', changed_by_a_person, None),
        ('file made by a person after a refused write - should stay', made_by_a_person, None),
        ('one failed fix, undone, test run again - should not count', undone_by_hand, None),
        ('second fix undone before the run - should not count', undone_before_the_run, None),
        ('stopped, file with Windows line ends - should refuse a fix and allow a print', windows_lines, None),
        ('another package passes - should stay stopped',
         partial(other_package_passes, 'go test ./other', 'ok  \texample.com/x/other\t0.1s\n'), 'in a row'),
        ('another test passes - should stay stopped',
         partial(other_package_passes, 'go test -run TestOther .', 'ok  \texample.com/x\t0.1s\n'), 'in a row'),
        ('own test passes - should no longer be stopped',
         partial(other_package_passes, 'go test .', 'ok  \texample.com/x\t0.1s\n'), None),
        ('stopped, a fix that looks like a print: log.Fatal - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn', '\tlog.Fatal(1)\n\treturn')), 'in a row'),
        ('stopped, a fix that looks like a print: p := 2 - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn', '\tp := 2\n\treturn')), 'in a row'),
        ('stopped, a fix below a print with a bracket in a comment - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn a / b', '\tprintln(`(`) // (\n\treturn a + b')), 'in a row'),
        ('stopped, a name of a package in a list - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn', '\t"os"\n\treturn')), 'in a row'),
        ('a person edits between two fixes - should say so', person_in_between, None),
        ('a person edits after the code was taken back - should keep it', taken_back_then_a_person, None),
        ('fix that worked after --proof - should count from there', proof_then_works, None),
        ('a new test that only prints passes - should stay stopped', debug_test_passes, 'in a row'),
        ('second fix undone back to the first - should not count', partial(undone, FIXED_ADD), None),
        ('second fix undone, a print stays - should not count', partial(undone, 'import "fmt"\n' + FIXED_ADD), None),
        ('own changes taken back bit by bit - should not count', half_taken_back, None),
        ('stopped, a fix below a print that was there with a bracket in a comment - should refuse', bracket_above, 'in a row'),
        ('code put back with the command - should restore it, keep a copy and leave the test', taken_back, None),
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
