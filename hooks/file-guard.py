#!/usr/bin/env python3
"""File guard. One session at a time in a file, and no write from an old version.

  linked worktree        reading or writing a file claims it; others wait to read or write it
  any other checkout     reading is free; writing claims the file
  ignored, outside Git   reading is free; a write holds the file for that one call

A write needs the file to be opened first, and unchanged since. The session holds the claim,
so its helpers share it. A claim ends when:

  the session commits    every file of that checkout with nothing left to commit
  file-guard.py done     the same without a commit; [--uncommitted] [path ...]
  the session closes     it says so, or its process is gone

A quiet session keeps its claims: nobody can tell from outside whether it is finished.
Whoever needs the file waits inside the hook, which costs no turn, and is then told which
session holds it. When two sessions would wait for each other, the second is told at once.

Wire it on PreToolUse, PostToolUse and PostToolUseFailure for file and shell tools, and on
Stop, UserPromptSubmit and SessionEnd. The hook's time limit must be well above the wait.

usage: file-guard.py                                  hook payload on stdin
       file-guard.py done [--uncommitted] [path ...]  release this session's files
       file-guard.py status                           who holds what

FILE_GUARD=off turns it off. FILE_GUARD_WAIT is the wait in seconds (120).

Not seen: files a shell command doesn't name, and shell writes outside a linked worktree;
both are noticed at the next write, which is refused. Another machine isn't seen at all.
Fails open on any error, and keeps it in $AGENT_STATE_DIR/file-guard/errors.log. Exit 0 = allow. Exit 2 = deny, reason on stderr.
"""
import contextlib
import fcntl
import hashlib
import json
import os
import shlex
import subprocess
import sys
import time
import traceback

WRITE_TOOLS = {'Write', 'Edit', 'MultiEdit', 'NotebookEdit'}
SHELLS = {'sh', 'bash', 'zsh', 'dash', 'fish', 'env'}
POLL = 0.2
STATE = os.path.join(os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state'), 'file-guard')


def git(directory, *args):
    r = subprocess.run(['git', '-C', directory, *args], capture_output=True, text=True, timeout=5)
    return r.stdout.strip() if r.returncode == 0 else None


def process(pid):
    """Return (name, parent, start) of a running process, or None."""
    try:
        with open('/proc/%d/stat' % pid) as f:
            raw = f.read()
        rest = raw[raw.rindex(')') + 2:].split()
        return None if rest[0] == 'Z' else (raw[raw.index('(') + 1:raw.rindex(')')], int(rest[1]), rest[19])
    except FileNotFoundError:
        if os.path.isdir('/proc/self'):
            return None
    r = subprocess.run(['ps', '-o', 'ppid=,lstart=,comm=', '-p', str(pid)], capture_output=True, text=True)
    parts = r.stdout.split(None, 6)
    if len(parts) < 7:
        return None
    return os.path.basename(parts[6].strip()), int(parts[0]), ' '.join(parts[1:6])


def agent_process():
    pid = os.getppid()
    while pid > 1:
        found = process(pid)
        if not found:
            return None
        if found[0].lstrip('-') not in SHELLS:
            return {'pid': pid, 'start': found[2], 'name': found[0]}
        pid = found[1]
    return None


def running(p):
    found = process(p['pid'])
    return bool(found) and found[2] == p['start']


def digest(path):
    try:
        with open(path, 'rb') as f:
            return hashlib.sha256(f.read()).hexdigest()
    except OSError:
        return None


def place(path):
    """Return (kind, top of the checkout); kind is worktree, checkout or outside."""
    d = os.path.dirname(path)
    while not os.path.isdir(d):
        d = os.path.dirname(d)
    out = git(d, 'rev-parse', '--path-format=absolute', '--show-toplevel', '--git-dir', '--git-common-dir')
    if not out:
        return 'outside', None
    top, own, common = out.split('\n')
    if git(top, 'check-ignore', '-q', '--no-index', path) is not None:
        return 'outside', None
    return ('checkout' if own == common else 'worktree'), top


def uncommitted(path, top):
    return bool(top) and git(top, 'status', '--porcelain', '--', path) != ''


@contextlib.contextmanager
def state():
    """The shared state, for one process at a time. Closed sessions are gone from it."""
    os.makedirs(STATE, mode=0o700, exist_ok=True)
    name = os.path.join(STATE, 'state.json')
    with open(os.path.join(STATE, 'lock'), 'w') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        try:
            with open(name) as f:
                s = json.load(f)
        except FileNotFoundError:
            s = {'sessions': {}, 'claims': {}, 'left': {}}
        for sid, session in list(s['sessions'].items()):
            if session['process'] and not running(session['process']):
                close(s, sid)
        yield s
        with open(name + '.new', 'w') as f:
            json.dump(s, f, indent=1)
        os.replace(name + '.new', name)


def close(s, sid):
    for path in [p for p, c in s['claims'].items() if c['session'] == sid]:
        release(s, path)
    s['sessions'].pop(sid, None)


def release(s, path):
    claim = s['claims'].pop(path)
    if claim['kind'] == 'work' and uncommitted(path, claim['top']):
        s['left'][path] = claim['session']


def session_in(s, sid, cwd=None):
    session = s['sessions'].setdefault(sid, {'process': None, 'cwd': cwd, 'seen': {}, 'waits': {}, 'shell': {}})
    session['process'] = agent_process() or session['process']
    session['last'] = time.time()
    return session


def waits_for_us(s, holder, us):
    """Whether the holder waits, through any number of sessions, for a file of ours."""
    todo, done = [holder], set()
    while todo:
        sid = todo.pop()
        if sid == us:
            return True
        if sid in done or sid not in s['sessions']:
            continue
        done.add(sid)
        for w in s['sessions'][sid]['waits'].values():
            if w['path'] in s['claims'] and running(w['process']):
                todo.append(s['claims'][w['path']]['session'])
    return False


def clock(t):
    return time.strftime('%d %b %H:%M', time.localtime(t))


def who(s, sid):
    session = s['sessions'][sid]
    p = session['process']
    return 'session %s (%s, in %s, last tool call %s)' % (
        sid, '%s, process %d' % (p['name'], p['pid']) if p else 'process unknown', session['cwd'], clock(session['last']))


class Refused(Exception):
    pass


def wait_for(sid, call, path, claim=None):
    """Wait until nobody else holds the file, then claim it if asked. Returns (was ours, left by)."""
    end = time.monotonic() + float(os.environ.get('FILE_GUARD_WAIT') or 120)
    me = {'pid': os.getpid(), 'start': process(os.getpid())[2]}
    while True:
        with state() as s:
            session = session_in(s, sid)
            session['waits'].pop(call, None)
            held = s['claims'].get(path)
            if not held or held['session'] == sid:
                left = s['left'].pop(path, None) if claim else None
                if claim and not held:
                    s['claims'][path] = dict(claim, session=sid, since=time.time())
                return bool(held), left if left != sid else None
            holder = who(s, held['session'])
            if waits_for_us(s, held['session'], sid):
                ours = sorted(p for p, c in s['claims'].items() if c['session'] == sid)
                raise Refused('%s is held by %s, which waits for a file you hold. Waiting would never end.\n'
                              'You hold:\n  %s\nCommit what is finished, or release it with `%s done <path>`, then try again.'
                              % (path, holder, '\n  '.join(ours), os.path.realpath(__file__)))
            if time.monotonic() >= end:
                raise Refused('%s has been held since %s by %s.\n'
                              'That session is still open, so its work may not be finished. Tell the user which session '
                              'holds the file. Go on with work that does not need it; do not read or change it another way.'
                              % (path, clock(held['since']), holder))
            session['waits'][call] = {'path': path, 'process': me}
        time.sleep(POLL)


def file_target(payload):
    ti = payload.get('tool_input') or {}
    path = next((ti[k] for k in ('file_path', 'path', 'notebook_path') if isinstance(ti.get(k), str)), None)
    if not path:
        return None
    return os.path.realpath(os.path.join(payload.get('cwd') or os.getcwd(), os.path.expanduser(path)))


def before_file(payload, sid, call, path):
    kind, top = place(path)
    writes = payload['tool_name'] in WRITE_TOOLS
    claim = {'kind': 'call' if kind == 'outside' else 'work', 'top': top, 'call': call,
             'head': git(top, 'rev-parse', 'HEAD') if top else None}
    ours, left = True, None
    if writes or kind == 'worktree':
        ours, left = wait_for(sid, call, path, claim)
    now = digest(path)
    with state() as s:
        session = session_in(s, sid)
        if not writes:
            session['seen'][path] = now
        elif now and session['seen'].get(path) != now:
            if not ours:
                s['claims'].pop(path, None)
                if left:
                    s['left'][path] = left
            raise Refused('%s %s. Read it, then write.' % (
                path, 'changed after you opened it' if session['seen'].get(path) else 'was not opened in this session'))
    if left:
        print(json.dumps({'hookSpecificOutput': {'hookEventName': 'PreToolUse', 'additionalContext':
              'file-guard: session %s closed or let go of %s and left changes in it that are not committed. '
              'Keep them, and tell the user.' % (left, path)}}))


def named(command, cwd, paths):
    """The paths a shell command names, from the current folder or a folder it names."""
    try:
        tokens = shlex.split(command, comments=True)
    except ValueError:
        tokens = command.split()
    tokens = [os.path.expanduser(t.strip(';&|()<>')) for t in tokens]
    folders = [cwd] + [os.path.join(cwd, t) for t in tokens if t and os.path.isdir(os.path.join(cwd, t))]
    full = {os.path.realpath(os.path.join(d, t)) for d in folders for t in tokens if t}
    return sorted(full & set(paths))


def before_shell(payload, sid, call):
    command, cwd = (payload.get('tool_input') or {}).get('command') or '', payload.get('cwd') or os.getcwd()
    with state() as s:
        others = [p for p, c in s['claims'].items() if c['session'] != sid]
    for path in named(command, cwd, others):
        if place(path)[0] == 'worktree':
            wait_for(sid, call, path)
    with state() as s:
        session = session_in(s, sid)
        session['shell'][call] = [p for p, h in session['seen'].items() if digest(p) == h]


def after(payload, sid, call):
    path = file_target(payload) if payload['tool_name'] in WRITE_TOOLS else None
    with state() as s:
        session = session_in(s, sid)
        if path:
            if payload.get('hook_event_name') == 'PostToolUse':
                session['seen'][path] = digest(path)
            if s['claims'].get(path, {}).get('kind') == 'call':
                s['claims'].pop(path)
            return
        others = [x['seen'] for other, x in s['sessions'].items() if other != sid]
        for p in session['shell'].pop(call, []):
            now = digest(p)
            if now != session['seen'].get(p) and not any(now and seen.get(p) == now for seen in others):
                session['seen'][p] = now
        for p, c in list(s['claims'].items()):
            if c['session'] == sid and c['kind'] == 'work':
                head = git(c['top'], 'rev-parse', 'HEAD')
                if head != c['head']:
                    c['head'] = head
                    if not uncommitted(p, c['top']):
                        s['claims'].pop(p)


def hook():
    payload = json.load(sys.stdin)
    sid = payload.get('session_id') or os.environ.get('AGENT_SESSION_ID')
    if not sid:
        return
    event, tool = payload.get('hook_event_name'), payload.get('tool_name')
    call = payload.get('tool_use_id') or str(os.getpid())
    with state() as s:
        if event == 'SessionEnd':
            close(s, sid)
            return
        session = session_in(s, sid, payload.get('cwd'))
        session['cwd'] = payload.get('cwd') or session['cwd']
        if event in ('Stop', 'UserPromptSubmit'):
            for path in [p for p, c in s['claims'].items() if c['session'] == sid and c['kind'] == 'call']:
                s['claims'].pop(path)
            session['shell'] = {}
            return
    if event == 'PreToolUse' and tool == 'Bash':
        before_shell(payload, sid, call)
    elif event == 'PreToolUse' and (tool == 'Read' or tool in WRITE_TOOLS):
        path = file_target(payload)
        if path:
            before_file(payload, sid, call, path)
    elif event in ('PostToolUse', 'PostToolUseFailure') and (tool == 'Bash' or tool in WRITE_TOOLS):
        after(payload, sid, call)


def done(args):
    sid = os.environ.get('AGENT_SESSION_ID') or os.environ.get('CLAUDE_CODE_SESSION_ID')
    if not sid:
        print('file-guard: no AGENT_SESSION_ID, so no telling whose files to release', file=sys.stderr)
        return 1
    anyway = '--uncommitted' in args
    wanted = {os.path.realpath(a) for a in args if a != '--uncommitted'}
    kept = []
    with state() as s:
        ours = [p for p, c in s['claims'].items() if c['session'] == sid and (not wanted or p in wanted)]
        for path in ours:
            if not anyway and uncommitted(path, s['claims'][path]['top']):
                kept.append(path)
            else:
                release(s, path)
    print('file-guard: released %d' % (len(ours) - len(kept)))
    if kept:
        print('Still held, because they have changes that are not committed. Commit them, or add --uncommitted '
              'if the user wants them left that way:\n  ' + '\n  '.join(sorted(kept)), file=sys.stderr)
    return 1 if kept else 0


def status():
    with state() as s:
        for path, c in sorted(s['claims'].items()):
            print('%s\n  since %s by %s' % (path, clock(c['since']), who(s, c['session'])))
        if not s['claims']:
            print('file-guard: no file is held')
    return 0


if __name__ == '__main__':
    if sys.argv[1:2] == ['done']:
        sys.exit(done(sys.argv[2:]))
    if sys.argv[1:2] == ['status']:
        sys.exit(status())
    if len(sys.argv) > 1:
        sys.exit(__doc__)
    try:
        if os.environ.get('FILE_GUARD') != 'off':
            hook()
    except Refused as e:
        print('file-guard: %s' % e, file=sys.stderr)
        sys.exit(2)
    except Exception:
        with contextlib.suppress(OSError), open(os.path.join(STATE, 'errors.log'), 'a') as f:
            f.write('%s\n%s\n' % (clock(time.time()), traceback.format_exc()))
        sys.exit(0)
