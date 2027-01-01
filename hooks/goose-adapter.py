#!/usr/bin/env python3
"""Goose hook adapter. Bridges Goose's hook contract (1.64 or newer) to the shared hooks.

usage: goose-adapter.py < goose-hook-payload.json

Translates the event and the tool names, runs the shared guards that apply and
returns their refusals as exit 2 with the reason on stderr. The rules are in the guards:

  comment-guard.py   when the turn ends; refusing each write made a small model rewrite
                     whole files, again and again
  bug-fix-guard.py   on every event; quiet unless a bug is being fixed
  skill-route-guard.py before a shell command
  update-approval.py on the user's messages

agents/goose registers it; `gg-stack install --agent goose` links that folder into ~/.agents/plugins.

Goose adds "Do not retry" to every refusal, so each one says that a changed call is
welcome. Refusals are kept in $AGENT_STATE_DIR/run/goose-<session>.jsonl, and so is an end
that a guard let go without proof (event LetGo).

A guard that is missing or crashes is an error (exit 1), which the plugin turns into
a refusal: without its guard, a change isn't let through.
"""
import glob
import json
import os
import re
import shutil
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.realpath(__file__))
STATE = os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state')
RUN = os.path.join(STATE, 'run')
MAX_FILES = 5000
MAX_FOLDERS = 5000
KEEP_SECONDS = 7 * 24 * 3600
MAX_STOPS = 3
SOURCE = ('.go', '.ts', '.tsx', '.js', '.jsx', '.java', '.rs', '.kt', '.c', '.h', '.cc', '.cpp', '.scala',
          '.py', '.sh', '.bash', '.zsh', '.rb', '.sql')
SKIPPED = {'vendor', 'node_modules'}


def translate(name, given):
    """Return the tool's name and input as the shared hooks know them."""
    if name == 'shell':
        return 'Bash', {'command': given.get('command', '')}
    if name == 'write':
        return 'Write', {'file_path': given.get('path', ''), 'content': given.get('content', '')}
    if name == 'edit':
        return 'Edit', {'file_path': given.get('path', ''), 'old_string': given.get('before', ''),
                        'new_string': given.get('after', '')}
    if name in ('load_skill', 'load'):
        return 'Skill', given
    return name, given


def session_of(data):
    return re.sub(r'\W', '_', str(data.get('session_id') or 'x'))


def find_hook(name):
    path = os.path.join(HERE, name)
    if os.path.exists(path):
        return path
    raise FileNotFoundError(f'{name} is missing next to {__file__}')


def ask(name, payload, *args, env=None):
    """Run one shared hook. Returns its reason for refusing, or None."""
    return run_hook(name, payload, *args, env=env)[0]


def run_hook(name, payload, *args, env=None):
    """Run one shared hook. Returns its reason for refusing, or None, and what it printed."""
    done = subprocess.run([sys.executable, find_hook(name), *args], input=json.dumps(payload), capture_output=True,
                          text=True, cwd=payload['cwd'], env={**os.environ, 'AGENT_NAME': 'goose', **(env or {})})
    if done.returncode not in (0, 2):
        raise RuntimeError(f'{name} failed: {done.stderr.strip()[-300:]}')
    return done.stderr.strip() if done.returncode == 2 else None, done.stdout


def git(cwd, *args, env=None, given=None):
    return subprocess.run(['git', *args], cwd=cwd, input=given, capture_output=True, text=True,
                          env={**os.environ, **(env or {})})


def source_files(cwd):
    """List the source files under cwd, or None when there are too many to look after."""
    found = []
    for count, (folder, dirs, names) in enumerate(os.walk(cwd)):
        dirs[:] = [d for d in dirs if d not in SKIPPED and not d.startswith('.')]
        found += [os.path.relpath(os.path.join(folder, n), cwd) for n in names if n.endswith(SOURCE)]
        if len(found) > MAX_FILES or count > MAX_FOLDERS:
            return None
    return found


def baseline(cwd, session):
    """Name the Git repository to compare with: the project's, or one of our own next to the state."""
    if git(cwd, 'rev-parse', '--show-toplevel').returncode == 0:
        return {}
    return {'GIT_DIR': os.path.join(RUN, f'goose-{session}.git'), 'GIT_WORK_TREE': cwd}


def clear_old_baselines():
    for path in glob.glob(os.path.join(RUN, 'goose-*.git')):
        if time.time() - os.path.getmtime(path) > KEEP_SECONDS:
            shutil.rmtree(path, ignore_errors=True)


def start(data, payload):
    """Remember how the code looked, so that the end of a turn can tell what is new."""
    os.makedirs(RUN, exist_ok=True)
    clear_old_baselines()
    session, cwd = session_of(data), payload['cwd']
    env = baseline(cwd, session)
    if env and not os.path.exists(env['GIT_DIR']):
        files = source_files(cwd)
        if files is None:
            return
        git(cwd, 'init', '-q', env=env)
        git(cwd, 'add', '-f', '--pathspec-from-file=-', env=env, given='\n'.join(files))
        git(cwd, '-c', 'user.name=guard', '-c', 'user.email=guard', '-c', 'commit.gpgsign=false',
            'commit', '-q', '--allow-empty', '-m', 'before', env=env)
    ask('comment-guard.py', payload, '--stop', env=env)
    if os.path.exists(ledger(data)):
        shutil.copy(ledger(data), ledger(data) + '.first')


def ledger(data):
    return os.path.join(RUN, f'comment-guard-{data.get("session_id", "x")}.json')


def listed(reason):
    """Take the places and texts out of the comment guard's long answer."""
    return ' | '.join(line.strip() for line in reason.splitlines() if re.match(r'  \S+?:?\d+: ', line))


def comments_left(data, payload):
    """Look for new comments at the end of a turn, also those written through the shell."""
    env, first = baseline(payload['cwd'], session_of(data)), ledger(data) + '.first'
    if not os.path.exists(first) or env and not os.path.exists(env['GIT_DIR']):
        return None
    shutil.copy(first, ledger(data))
    reason = ask('comment-guard.py', payload, '--stop', env=env)
    return reason and ('New comments are left in the code: ' + listed(reason) + '. Next step: remove them with your edit '
                       'tool, then end again.')


def refusals(data):
    try:
        with open(os.path.join(RUN, f'goose-{session_of(data)}.jsonl')) as f:
            return [json.loads(line) for line in f]
    except (OSError, ValueError):
        return []


def note(data, payload, reason):
    os.makedirs(RUN, exist_ok=True)
    row = {'at': round(time.time(), 1), 'event': data.get('event'), 'tool': data.get('tool_name'),
           'path': payload['tool_input'].get('file_path'), 'reason': reason}
    with open(os.path.join(RUN, f'goose-{session_of(data)}.jsonl'), 'a') as f:
        f.write(json.dumps(row) + '\n')


def judge(data, payload):
    """Ask the guards that apply. Returns every reason for refusing."""
    event = data.get('event')
    if event == 'SessionStart':
        start(data, payload)
        return []
    if event == 'UserPromptSubmit':
        ask('update-approval.py', payload)
    reason, told = run_hook('bug-fix-guard.py', payload)
    reasons = [reason]
    if event == 'PreToolUse':
        routed = run_hook('skill-route-guard.py', payload, '--deny')[1]
        reasons.append(json.loads(routed)['hookSpecificOutput']['permissionDecisionReason'] if routed else None)
    if event == 'Stop' and not reason:
        asked = [r for r in refusals(data)[-MAX_STOPS:] if r['event'] == 'Stop' and 'comments are left' in r['reason']]
        reasons.append(comments_left(data, payload) if len(asked) < MAX_STOPS else None)
    reasons = [r for r in reasons if r]
    if event == 'Stop' and not reasons and 'systemMessage' in told:
        note({**data, 'event': 'LetGo'}, payload, json.loads(told)['systemMessage'])
    return reasons


def main():
    if len(sys.argv) > 1:
        sys.exit(__doc__)
    try:
        data = json.load(sys.stdin)
        tool, given = translate(data.get('tool_name') or '', data.get('tool_input') or {})
        payload = {'hook_event_name': data.get('event'), 'session_id': data.get('session_id', 'x'),
                   'cwd': data.get('working_dir') or os.getcwd(), 'tool_name': tool, 'tool_input': given,
                   'tool_response': data.get('tool_output'), 'error': data.get('error'), 'prompt': data.get('message')}
        if 'last_assistant_message' in data:
            payload['last_assistant_message'] = data['last_assistant_message']
        reasons = judge(data, payload)
        if not reasons:
            return 0
        reason = ' '.join(reasons)
        note(data, payload, reason)
    except (OSError, ValueError, AttributeError, RuntimeError) as err:
        print(f'goose-adapter: {err}', file=sys.stderr)
        return 1
    if data.get('event') == 'PreToolUse':
        reason += ' (Only this exact call is refused; a corrected one is welcome)'
    print(reason, file=sys.stderr)
    return 2


if __name__ == '__main__':
    sys.exit(main())
