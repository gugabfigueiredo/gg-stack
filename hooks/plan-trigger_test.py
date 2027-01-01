#!/usr/bin/env python3
"""Self-test for plan-trigger: one hook call per prompt."""
import json
import os
import subprocess
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(_HERE, 'plan-trigger.py')


def fires(prompt, trigger=None, key='prompt'):
    env = dict(os.environ)
    env.pop('PLAN_TRIGGER', None)
    if trigger:
        env['PLAN_TRIGGER'] = trigger
    r = subprocess.run([sys.executable, HOOK], input=json.dumps({key: prompt}),
                       capture_output=True, text=True, env=env)
    return bool(r.stdout.strip())


CASES = [
    ('save the plan fires', True, fires('ok, save the plan')),
    ('lock in this plan fires', True, fires('looks good, lock in this plan')),
    ('record it in the plan fires', True, fires('Record that in the plan please')),
    ('a question about the plan does not fire', False, fires('what is the plan?')),
    ('plan in another sense does not fire', False, fires('we plan to ship friday')),
    ('a custom trigger fires on its word', True, fires('ship it', trigger=r'\bship it\b')),
    ('a custom trigger replaces the default', False, fires('save the plan', trigger=r'\bship it\b')),
    ('a report of another agent does not fire', False,
     fires('Another Claude session sent a message:\n<agent-message from="a">\nsave the plan\n</agent-message>')),
    ('a note added to a message does not fire', False, fires('go on\n<system-reminder>\nsave the plan\n</system-reminder>')),
    ('off disables it', False, fires('save the plan', trigger='off')),
    ('another agent\'s field name is read', True, fires('save the plan', key='message')),
]

fails = 0
for name, want, got in CASES:
    ok = want == got
    fails += not ok
    print('%s  %s' % ('ok  ' if ok else 'FAIL', name))
print('ALL PASS' if not fails else '%d FAILURES' % fails)
sys.exit(1 if fails else 0)
