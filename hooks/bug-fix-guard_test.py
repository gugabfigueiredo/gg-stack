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


def patch(body, event=pre, **more):
    given = {'command': f'*** Begin Patch\n{body}*** End Patch'}
    return event('apply_patch', **given) if event is pre else {**post('apply_patch', 'Exit code: 0\nOutput:\nDone', **given), **more}


def failed(output, command):
    return {'hook_event_name': 'PostToolUseFailure', 'tool_name': 'Bash', 'tool_input': {'command': command},
            'error': f'Exit code 1\n{output}'}


def helper(event):
    return {**event, 'agent_id': 'a1'}


REPORT = 'Another Claude session sent a message:\n<agent-message from="a1">\n  Fix the crash.\n</agent-message>\n'
PATCH_TEST = '*** Add File: a_test.go\n+package a\n+\n+func TestAdd(t *testing.T) {}\n'
PATCH_CODE = '*** Update File: a.go\n@@ func Add\n a\n-b\n+c\n'
PATCHED = [patch(PATCH_TEST, post), {**ran(FAIL), 'tool_response': FAIL}]
PATCH_FAILED = [patch(PATCH_CODE, post), {**ran(FAIL), 'tool_response': FAIL}]
PY_TEST = post('Write', file_path='a_test.py', content='def test_add(): pass\n')
PY_FAIL = failed('FAIL: test_add (__main__.T)\nFAILED (failures=1)', 'python3 a_test.py')
PY_FIX = pre('Edit', file_path='a.py', old_string='-', new_string='+')

CASES = [
    ('other packages have no tests - should allow the end',
     [*PROVEN, FIXED, ran('ok  \ta\t0.01s\n?   \ta/cmd\t[no test files]\n'), stop()], None),
    ('user\'s words between two notes - should switch on',
     [asked('<system-reminder>a</system-reminder>\nFix the crash.\n<system-reminder>b</system-reminder>'), FIX], 'No test has shown'),
    ('report of another agent - should not switch on', [asked(REPORT), FIX], None),
    ('report that a task ended - should not switch on', [asked('<task-notification>\nFix the bug.\n</task-notification>'), FIX], None),
    ('summary of an earlier session - should not switch on',
     [asked('This session is being continued from a previous conversation.\nFix the bug.'), FIX], None),
    ('note added to a message - should not switch on', [asked('Go on.\n<system-reminder>\nFix the bug.\n</system-reminder>'), FIX], None),
    ('message with a note added - should switch on', [asked('<system-reminder>\nx\n</system-reminder>\nFix the bug.'), FIX], 'No test has shown'),
    ('report after two failed fixes - should still count them', [*TWICE, asked(REPORT), FIX], '2 fixes in a row'),
    ('report after the end - should stay off', [*PROVEN, FIXED, ran(PASS), stop('Not fixed.'), asked(REPORT), stop('Fine.')], None),
    ('skill named as Codex does - should switch on', [asked('$bug-fix the sum is wrong'), FIX], 'No test has shown'),
    ('skill read where it is installed - should switch on',
     [pre('Read', file_path='/home/x/.local/share/gg-stack/current/skills/bug-fix/SKILL.md'), FIX], 'No test has shown'),
    ('helper of a session with a bug - should be free', [*PROVEN, *FAILED_FIX, *FAILED_FIX, helper(FIX)], None),
    ("helper's failing test - should not count for the session", [SKILL, helper(WROTE_TEST), helper(ran(FAIL)), FIX], 'No test has shown'),
    ('helper that loads the skill - should be held to it', [helper(SKILL), helper(FIX)], 'No test has shown'),
    ('patch to code before a test - should refuse', [SKILL, patch(PATCH_CODE)], 'No test has shown'),
    ('patch with the test only - should allow', [SKILL, patch(PATCH_TEST)], None),
    ('patch with test and code at once - should refuse', [SKILL, patch(PATCH_CODE + PATCH_TEST)], 'No test has shown'),
    ('patch to code after a failing test - should allow', [SKILL, *PATCHED, patch(PATCH_CODE)], None),
    ('third patch after two that failed - should refuse', [SKILL, *PATCHED, *PATCH_FAILED, *PATCH_FAILED, patch(PATCH_CODE)], '2 fixes in a row'),
    ('patch that only prints after two failed fixes - should allow',
     [SKILL, *PATCHED, *PATCH_FAILED, *PATCH_FAILED, patch('*** Update File: a.go\n@@\n+\tfmt.Println("x")\n')], None),
    ('patch that did not apply - should not count as a fix',
     [SKILL, *PATCHED, *PATCH_FAILED, {**patch(PATCH_CODE, post), 'tool_response': 'Exit code: 1\nno match'}, {**ran(FAIL)}, patch(PATCH_CODE)], None),
    ('patch that moves code - should refuse before a test',
     [SKILL, patch('*** Update File: notes.md\n*** Move to: b.go\n@@\n-a\n+b\n')], 'No test has shown'),
    ('patch that deletes code - should refuse before a test', [SKILL, patch('*** Delete File: a.go\n')], 'No test has shown'),
    ('test script that fails, run by itself - should allow the fix', [SKILL, PY_TEST, PY_FAIL, PY_FIX], None),
    ('test script that fails without a word we know - should refuse the end',
     [SKILL, PY_TEST, failed('boom', 'bash scripts/test-add.sh'), stop()], 'last test run failed'),
    ('test script that says nothing we know - should allow the end',
     [SKILL, PY_TEST, PY_FAIL, post('Bash', {'stdout': 'fine'}, command='timeout 9 ./scripts/test-add.sh'), stop()], None),
    ('test file that is only read - should not count as a run',
     [SKILL, PY_TEST, post('Bash', {'stdout': 'FAIL: test_add'}, command='cat a_test.py'), PY_FIX], "Your test hasn't run"),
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
    ('looking up a pattern with errors shown - should pass', [SKILL, shell('~/.local/share/gg-stack/current/go/scripts/find-pattern.sh --search "429" 2>&1 | head -50')], None),
    ('reading a pattern with errors hidden - should pass', [SKILL, shell('cat ~/.local/share/gg-stack/current/go/scripts/find-pattern.sh 2>/dev/null; ls ~/.local/share/gg-stack/current/go/scripts &> /dev/null')], None),
    ('looking up a pattern by words that look like a command - should pass',
     [SKILL, shell('~/.local/share/gg-stack/current/go/scripts/find-pattern.sh --search "rm fails, queue > limit" >& /dev/null')], None),
    ('a command behind a look-up - should refuse', [SKILL, shell('~/.local/share/gg-stack/current/go/scripts/find-pattern.sh --search "429"; rm -r ~/.local/share/gg-stack/current/go/scripts')], 'not part of this bug'),
    ('a command on the line after a look-up - should refuse',
     [SKILL, shell('~/.local/share/gg-stack/current/go/scripts/find-pattern.sh --search "429"\nrm -r ~/.agents/hooks')], 'not part of this bug'),
    ('a command behind an escaped quote in a look-up - should refuse',
     [SKILL, shell(r'~/.local/share/gg-stack/current/go/scripts/find-pattern.sh "a\" "; rm -r ~/.agents/hooks; echo ""')], 'not part of this bug'),
    ('overwriting a file named by a number and a dash - should refuse',
     [SKILL, shell('cd ~/.agents/hooks && echo x >&1-x')], 'not part of this bug'),
    ('a command inside the words of a look-up - should refuse',
     [SKILL, shell('~/.local/share/gg-stack/current/go/scripts/find-pattern.sh --search "$(rm -r ~/.local/share/gg-stack/current/go/scripts)"')], 'not part of this bug'),
    ('overwriting the guard through a joined redirect - should refuse',
     [SKILL, shell('echo x >&~/.agents/hooks/bug-fix-guard.py')], 'not part of this bug'),
    ('overwriting a file whose name starts with a number - should refuse',
     [SKILL, shell('cd ~/.agents/hooks && echo x >&1x.py')], 'not part of this bug'),
    ('overwriting a pattern with errors hidden - should refuse',
     [SKILL, shell('echo x > ~/.local/share/gg-stack/current/go/scripts/find-pattern.sh 2>/dev/null')], 'not part of this bug'),
    ('emptying the guard from its own folder - should refuse',
     [SKILL, shell('cd ~/.agents/hooks 2>&1 && > bug-fix-guard.py')], 'not part of this bug'),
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


def side_by_side():
    """Twelve edits whose answers arrive at the same time; each must be on record."""
    state = tempfile.mkdtemp()
    play([SKILL], state)
    with ThreadPoolExecutor(12) as pool:
        list(pool.map(lambda n: play([post('Write', file_path=f't{n}_test.go', content=TEST)], state), range(12)))
    with open(os.path.join(state, 'run', 'bug-fix-guard-s.json')) as f:
        kept = len(json.load(f)['tests'])
    return None if kept == 12 else f'{kept} of 12 are on record'


def claude(output, command='go test ./...'):
    """A command that ended well in Claude Code."""
    return post('Bash', {'stdout': output, 'stderr': '', 'interrupted': False}, command=command)


def codex(output, command='go test ./...'):
    return post('Bash', output, command=command)


def red(output=FAIL, command='go test ./...'):
    return failed(output, command)


def edited(path, event=post, new='+'):
    return event('Edit', file_path=path, old_string='-', new_string=new)


BUG = asked('Fix the crash in Add.')
TRY = [edited('a.go'), red()]
STUCK = [BUG, WROTE_TEST, red(), *TRY, *TRY]
PY = [BUG, PY_TEST]
ENDS = '\nfunc Sign(n int) int {\n\tswitch {\n\tcase n < 0:\n\t\treturn -1\n\tdefault:\n\t\treturn 1\n\t}\n}\n'
HALF = '\nfunc Half(n int) int {\n\tif n < 0 {\n\t\tn = -n\n\t}\n\tn = n / 2\n\treturn n\n}\n\nfunc Abs(n int) int {\n\tif n < 0 {\n\t\treturn -n\n\t}\n\treturn n\n}\n'
CAUSED = 'python3 /x/bug-fix-guard.py --ruled-out "Add adds" --cause "the input is cut, see the print"'


def pytest(*names):
    return red(''.join(f'FAILED a_test.py::{name} - assert\n' for name in names) + f'{len(names)} failed, 9 passed in 0.1s', 'pytest')


TS_TEST = post('Write', file_path='src/a.test.ts', content='test("x")')
LEGACY = 'PASS src/a.test.ts\nFAIL src/legacy.test.ts\nTests: 1 failed, 3 passed'


def only(name):
    return f'--- FAIL: {name} (0.00s)\nFAIL\nFAIL\ta\t0.01s\n'


def table(*rows):
    return '--- FAIL: TestCalc (0.00s)\n' + ''.join(f'    --- FAIL: TestCalc/{row} (0.00s)\n' for row in rows) + 'FAIL\n'


def line(number):
    return f'--- FAIL: TestAdd (0.00s)\n    a_test.go:{number}: wrong\nFAIL\n'


THREE = post('Write', file_path='a_test.go', content='func TestAdd(\nfunc TestSub(\nfunc TestMul(\nfunc TestCalc(')
ONLY_FIXES = [
    ('three bugs, each fixed at once - should allow',
     [BUG, THREE, red(), edited('a.go'), red(only('TestSub')), edited('a.go'), red(only('TestMul')), FIX], None),
    ('three rows of a table, each fixed at once - should allow',
     [BUG, THREE, red(table('Add')), edited('a.go'), red(table('Sub')), edited('a.go'), red(table('Mul')), FIX], None),
    ('same row of a table stays - should refuse the third',
     [BUG, THREE, *[edited('a.go'), red(table('Mul'))] * 2, FIX], '2 fixes in a row'),
    ('one test that gets further each time - should allow',
     [BUG, WROTE_TEST, red(line(5)), edited('a.go'), red(line(9)), edited('a.go'), red(line(12)), FIX], None),
    ('one test failing at the same line - should refuse the third',
     [BUG, WROTE_TEST, *[edited('a.go'), red(line(5))] * 2, FIX], '2 fixes in a row'),
    ('tests green without an edit - should allow', [*STUCK, claude(PASS), FIX], None),
    ('tests green without an edit in Codex - should allow', [*STUCK, codex(PASS), FIX], None),
    ('another test green without an edit - should refuse',
     [*STUCK, claude(PASS, 'go test -run TestOther ./...'), FIX], '2 fixes in a row'),
    ('own test green with a quoted filter - should allow', [*STUCK, claude(PASS, "go test -run '^TestAdd$' ./..."), FIX], None),
    ('runner only named in a command that ends well - should refuse', [*STUCK, claude('/usr/bin/pytest', 'which pytest'), FIX], '2 fixes in a row'),
    ('green run in json in Claude - should allow', [*STUCK, claude('{"Output":"=== RUN   TestAdd"}', 'go test -json ./...'), FIX], None),
    ('two tests failing in turn - should refuse',
     [BUG, THREE, red(), edited('a.go'), red(only('TestSub')), edited('a.go'), red(), edited('a.go'), red(only('TestSub')), FIX], '2 fixes in a row'),
    ("another file's test fails in TypeScript - should allow",
     [BUG, TS_TEST, *[edited('src/a.ts'), red(LEGACY, 'npx jest')] * 2, edited('src/a.ts', pre)], None),
    ("own file's test fails in TypeScript - should refuse the third",
     [BUG, TS_TEST, *[edited('src/a.ts'), red('FAIL src/a.test.ts\nTests: 1 failed', 'npx jest')] * 2, edited('src/a.ts', pre)], '2 fixes in a row'),
    ('type check stops before the tests - should allow',
     [BUG, TS_TEST, *[edited('src/a.ts'), red('src/a.ts(1,2): wrong', 'npx tsc --noEmit && npx jest')] * 2, edited('src/a.ts', pre)], None),
    ('test suite does not compile in TypeScript - should allow',
     [BUG, TS_TEST, *[edited('src/a.ts'), red('FAIL src/a.test.ts\nTest suite failed to run\n1 failed', 'npx jest')] * 2, edited('src/a.ts', pre)], None),
    ('tests in a folder, without words - should refuse the third',
     [BUG, TS_TEST, *[edited('src/a.ts'), red('wrong', 'cd web && npx jest')] * 2, edited('src/a.ts', pre)], '2 fixes in a row'),
    ('run moved to the background - should still count the fixes before',
     [BUG, WROTE_TEST, *TRY, edited('a.go'), post('Bash', {'stdout': '', 'backgroundTaskId': 'b1'}, command='go test ./...'), *TRY, FIX],
     '2 fixes in a row'),
    ('two failed fixes with errors in unittest - should refuse the third',
     [*PY, *[edited('a.py'), red('ERROR: test_add (a_test.T)\nFAILED (errors=1)', 'python -m unittest')] * 2, PY_FIX], '2 fixes in a row'),
    ('two failed fixes, pytest names only - should refuse the third',
     [*PY, *[edited('a.py'), claude('FAILED a_test.py::test_add - x', 'pytest | grep FAILED')] * 2, PY_FIX], '2 fixes in a row'),
    ('other pytest test each time - should allow',
     [BUG, post('Write', file_path='a_test.py', content='def test_a(\ndef test_b(\ndef test_c('), pytest('test_a'), edited('a.py'), pytest('test_b'),
      edited('a.py'), pytest('test_c'), PY_FIX], None),
    ('other file after two failed fixes - should allow', [*STUCK, edited('cmd/repro/main.go', pre)], None),
    ('one failed fix, then the shell - should allow', [BUG, WROTE_TEST, red(), *TRY, shell('sed -i s/a/b/ a.go')], None),
    ('passing run in json - should not count as a failed fix',
     [BUG, WROTE_TEST, *TRY, edited('a.go'), codex('{"Output":"=== RUN   TestAdd\\n"}', 'go test -json ./...'), FIX], None),
    ('two hanging fixes - should refuse the third',
     [BUG, WROTE_TEST, *[edited('a.go'), red(HANG)] * 2, FIX], '2 fixes in a row'),
    ('two fixes in Codex with node - should refuse the third',
     [BUG, post('Write', file_path='a.test.js', content='test("x")'), *[edited('a.js'), codex('ℹ pass 1\nℹ fail 1', 'node --test')] * 2, edited('a.js', pre)],
     '2 fixes in a row'),
    ('log line through a field after two failed fixes - should allow',
     [*STUCK, pre('Edit', file_path='a.go', old_string='', new_string='\ts.logger.Info("x")\n')], None),
    ('two failed fixes - should refuse the third', [*STUCK, FIX], '2 fixes in a row'),
    ('two failed fixes in Codex - should refuse the third patch',
     [BUG, patch(PATCH_TEST, post), codex(FAIL), *[patch(PATCH_CODE, post), codex(FAIL)] * 2, patch(PATCH_CODE)], '2 fixes in a row'),
    ('two failed fixes cut short by tail - should refuse the third',
     [BUG, WROTE_TEST, *[edited('a.go'), claude(FAIL, 'go test ./... | tail -5')] * 2, FIX], '2 fixes in a row'),
    ('two failed fixes with a command after the test - should refuse the third',
     [BUG, WROTE_TEST, *[edited('a.go'), claude(FAIL, 'go test ./...; echo done')] * 2, FIX], '2 fixes in a row'),
    ('two failed fixes, test that the user names - should refuse the third',
     [asked('TestAdd fails on main, fix it'), red(), *TRY, *TRY, FIX], '2 fixes in a row'),
    ('two failed fixes, test nobody named - should allow', [BUG, red(), *TRY, *TRY, FIX], None),
    ('two failed fixes after "fix the failing test" - should refuse the third',
     [asked('Fix the failing test TestAdd'), *TRY, *TRY, FIX], '2 fixes in a row'),
    ('two failed fixes, no bug asked for - should allow', [asked('Add a Sub function.'), *STUCK[1:], FIX], None),
    ('two failed fixes with pytest - should refuse the third',
     [*PY, pytest('test_add'), *[edited('a.py'), pytest('test_add')] * 2, PY_FIX], '2 fixes in a row'),
    ('fewer tests fail each time with pytest - should allow',
     [*PY, pytest('test_add', 'test_b', 'test_c'), edited('a.py'), pytest('test_add', 'test_b'), edited('a.py'), pytest('test_add'), PY_FIX], None),
    ('fewer tests fail each time, without names - should allow',
     [BUG, post('Write', file_path='a.test.ts', content='test("x")'), red('3 failing', 'npm test'), edited('a.ts'), red('2 failing\nFAIL', 'npm test'),
      edited('a.ts'), red('1 failing\nFAIL', 'npm test'), edited('a.ts', pre)], None),
    ('as many tests fail each time, without names - should refuse the third',
     [BUG, post('Write', file_path='a.test.ts', content='test("x")'), *[edited('a.ts'), red('2 failing', 'npm test')] * 2, edited('a.ts', pre)],
     '2 fixes in a row'),
    ('two failed fixes with a script without words - should refuse the third',
     [*PY, *[edited('a.py'), red('wrong: got 3', 'python3 a_test.py')] * 2, PY_FIX], '2 fixes in a row'),
    ('script that passes without words in between - should allow',
     [*PY, edited('a.py'), red('wrong', 'python3 a_test.py'), edited('a.py'), claude('fine', 'python3 a_test.py'),
      edited('a.py'), red('wrong', 'python3 a_test.py'), PY_FIX], None),
    ('test taken to the old code and back - should count as passed',
     [BUG, WROTE_TEST, *TRY, edited('a.go'), claude(FAIL + PASS, 'git stash push a.go; go test ./...; git stash pop && go test ./...'), FIX], None),
    ('runner only looked up - should not count',
     [BUG, WROTE_TEST, *TRY, edited('a.go'), claude(FAIL, 'grep -rn "go test" docs | head'), FIX], None),
    ('compile error in between - should not count', [BUG, WROTE_TEST, *TRY, edited('a.go'), red('FAIL a [build failed]'), FIX], None),
    ('cause recorded - should allow', [*STUCK, claude('Recorded.', CAUSED), FIX], None),
    ('cause without what it rules out - should refuse', [*STUCK, shell('bug-fix-guard.py --cause "x"')], 'needs both parts'),
    ('print after two failed fixes - should allow', [*STUCK, pre('Edit', file_path='a.go', old_string='', new_string='\tfmt.Println("x")\n')], None),
    ('test changed after two failed fixes - should allow', [*STUCK, EDIT_TEST], None),
    ('next message of the user - should allow', [*STUCK, asked('Go on.'), FIX], None),
    ('report of a helper - should still refuse', [*STUCK, asked(REPORT), FIX], '2 fixes in a row'),
    ('same file through the shell - should refuse', [*STUCK, shell('sed -i s/a/b/ a.go')], '2 fixes in a row'),
    ('other file through the shell - should allow', [*STUCK, shell('cp a.go b.go; cat > c.go <<E\nx\nE')], None),
    ('file named in a commit message - should allow', [*STUCK, shell('git commit -m "move b.go -> a.go"')], None),
    ('code before any test - should allow', [BUG, FIX], None),
    ('source through the shell - should allow', [BUG, shell('cat > b.go <<E\nx\nE')], None),
    ('end on a failing test - should allow', [*STUCK, stop('Fixed.')], None),
    ('end with changes not tested - should allow', [BUG, WROTE_TEST, red(), FIXED, stop('Fixed.')], None),
    ('hanging run - should allow the next call', [BUG, WROTE_TEST, red(HANG), shell('go test ./...')], None),
    ('new wish after a proven fix - should be off',
     [BUG, WROTE_TEST, red(), FIXED, claude(PASS), stop('Fixed. Shall I open a PR?'), asked('No. Add a flag.'), *STUCK[1:], FIX], None),
]


def real_go(*steps):
    """Play steps in a Go module on disk, where only fixes are counted; True stands for --take-back."""
    work, state = tempfile.mkdtemp(), tempfile.mkdtemp()
    record = os.path.join(state, 'run', 'bug-fix-guard-s.json')
    for name, text in (('go.mod', 'module a\n'), ('a.go', ADD), ('b/b.go', 'package b\n')):
        os.makedirs(os.path.dirname(os.path.join(work, name)), exist_ok=True)
        with open(os.path.join(work, name), 'w') as f:
            f.write(text)
    said = play([{**BUG, 'cwd': work}], state, BUG_FIX_GUARD='fixes')
    for step in steps:
        if step is True:
            command = f'python3 {GUARD} --take-back {record}'
            subprocess.run([sys.executable, GUARD, '--take-back', record], check=True, capture_output=True)
            step = claude('As before.', command)
        if isinstance(step, tuple):
            path = os.path.join(work, step[0])
            call = {'file_path': path, 'content': step[1]}
            said = play([{**pre('Write', **call), 'cwd': work}], state, BUG_FIX_GUARD='fixes')
            if said:
                continue
            with open(path, 'w') as f:
                f.write(step[1])
            step = post('Write', **call)
        said = play([{**step, 'cwd': work}], state, BUG_FIX_GUARD='fixes')
    return said


def at_lines(*numbers):
    return red('--- FAIL: TestAdd (0.00s)\n' + ''.join(f'    a_test.go:{number}: x\n' for number in numbers) + 'FAIL\n')


STEPS_TEST = 'package a\n\nfunc TestAdd(t *testing.T) {\n%s\tt.Log("start")\n\tone(t)\n\ttwo(t)\n\tthree(t)\n}\n'
SWAP = [('a.go', FIXED_ADD.replace('a + b', text)) for text in ('1', '2', '3', '4', '5')]
MY_TEST = ('a_test.go', STEPS_TEST % '')
B_PASSES = 'ok  \ta/b\t0.01s\n'
GO_STUCK = [MY_TEST, at_lines(5), SWAP[0], at_lines(5), SWAP[1], at_lines(5)]
ON_DISK = [
    ('two failed fixes on disk - should refuse the third', [*GO_STUCK, SWAP[2]], '2 fixes in a row'),
    ('line added above in the test between two fixes - should refuse the third',
     [MY_TEST, at_lines(5), SWAP[0], ('a_test.go', STEPS_TEST % '\t// one\n'), at_lines(6), SWAP[1],
      ('a_test.go', STEPS_TEST % '\t// one\n\t// two\n'), at_lines(7), SWAP[2]], '2 fixes in a row'),
    ('two lines failing in turn - should refuse',
     [MY_TEST, at_lines(5), SWAP[0], at_lines(6), SWAP[1], at_lines(5), SWAP[2], at_lines(6), SWAP[3]], '2 fixes in a row'),
    ('test that logs and gets further each time - should allow',
     [MY_TEST, at_lines(4, 5), SWAP[0], at_lines(4, 6), SWAP[1], at_lines(4, 7), SWAP[2]], None),
    ('code taken back without a cause - should refuse', [*GO_STUCK, True, SWAP[2]], '2 fixes in a row'),
    ('code taken back, then the shell - should refuse', [*GO_STUCK, True, shell('sed -i s/a/b/ a.go')], '2 fixes in a row'),
    ('code taken back, cause recorded - should allow', [*GO_STUCK, True, claude('Recorded.', CAUSED), SWAP[2]], None),
    ('green with the own package cut off - should allow', [*GO_STUCK, claude(B_PASSES, 'go test ./... 2>&1 | tail -1'), SWAP[2]], None),
    ('another package green, cut - should refuse', [*GO_STUCK, claude(B_PASSES, 'go test ./b/... 2>&1 | tail -5'), SWAP[2]], '2 fixes in a row'),
]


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
    with ThreadPoolExecutor(8) as pool:
        cases += [(f'only fixes: {n}', got, w) for (n, _, w), got in
                  zip(ONLY_FIXES, pool.map(lambda case: play(case[1], BUG_FIX_GUARD='fixes'), ONLY_FIXES))]
    with ThreadPoolExecutor(4) as pool:
        cases += [(f'on disk: {n}', got, w) for (n, _, w), got in zip(ON_DISK, pool.map(lambda case: real_go(*case[1]), ON_DISK))]
    cases.append(('switched off - should allow', play([SKILL, FIX], BUG_FIX_GUARD='off'), None))
    cases.append(('own trigger - should switch on', play([asked('corrige isso'), FIX], BUG_FIX_TRIGGER='corrige'), 'No test'))
    cases.append(('trigger off - should stay off', play([asked('Fix the bug.'), FIX], BUG_FIX_TRIGGER='off'), None))
    cases.append(('always on - should refuse', play([FIX], BUG_FIX_GUARD='on'), 'No test has shown'))
    cases.append(('let go - should tell the user it is not proven', last_word([*PROVEN, stop(), stop(), stop(), stop()]),
                  'Not proven'))
    cases.append(('proven end - should tell the user nothing', last_word([*PROVEN, FIXED, ran(PASS), stop()]), None))
    cases.append(('edits side by side - should all be on record', side_by_side(), None))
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
    ended = [(t[0], t[1] + HALF + ENDS) if isinstance(t, tuple) and t[0] == 'a.go' else t for t in tried]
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
        ('stopped, a print at the end with the return Go asks for - should allow',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended, change(ENDS, ENDS[:-2] + '\tprintln(n)\n\treturn 0\n}\n')), None),
        ('stopped, a return at the end without a print - should refuse',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended, change(ENDS, ENDS[:-2] + '\treturn 0\n}\n')), 'in a row'),
        ('stopped, a print and a return in the middle - should refuse',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended, change('\tswitch', '\tprintln(n)\n\treturn 0\n\tswitch')), 'in a row'),
        ('stopped, a print and a return above other code - should refuse',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended, change('\tn = n / 2', '\tprintln(n)\n\treturn 0\n\tn = n / 2')), 'in a row'),
        ('stopped, a print above the return that was there - should allow',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended, change('\t\treturn -n\n\t}\n', '\t\treturn -n\n\t}\n\tprintln(n)\n')), None),
        ('stopped, a print and another last return - should refuse',
         partial(module, {'a.go': lines + HALF + ENDS}, *ended,
                 change('\t\treturn -n\n\t}\n\treturn n\n', '\t\treturn -n\n\t}\n\tprintln(n)\n\treturn 0\n')), 'in a row'),
        ('stopped, another value returned below a print - should refuse',
         partial(module, {'a.go': lines}, *tried, change('\treturn a / b\n}', '\tprintln(a)\n\treturn 0\n}')), 'in a row'),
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
