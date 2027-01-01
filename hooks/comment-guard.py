#!/usr/bin/env python3
"""Comment guard. Denies new comments at write time, and sweeps at turn end.

Code expresses intent through naming; a comment cannot compete with a good name
and goes stale where a name does not. A comment earns its place only when it
carries context that lives OUTSIDE the code - a third-party constraint, an
upstream bug, a spec or protocol rule - written as "WHY: <reason> <link>". It
provides context, never narration.

Allowed, and nothing else: toolchain directives, C code above import "C", generated/licence banners,
shebangs, a <=2 line doc comment on an exported identifier starting with that
identifier's name, and a <=3 line WHY:.

What is a comment is decided by Pygments, for the whole file: a # inside a string,
a here-document or ${#name} isn't one. Which comments are allowed is decided here.

Three entry points, one rule set, which compares the file before and after:
  PreToolUse Write|Edit|MultiEdit  - applies the edit in memory, so the comment
             or Codex's apply_patch  never reaches disk and what was already in
                                     the file is never flagged.
  Stop (--stop)                    - compares changed files with HEAD, catching
                                     edits made through Bash that no tool
                                     matcher sees.
  UserPromptSubmit (--start)       - notes what is there when a turn starts, so
                                     Stop reports only what the turn added.

Pygments is the pinned wheel next to this file, unpacked once into
$AGENT_STATE_DIR/pygments. Without it nothing is judged, and --stop says so.
"""
import collections
import glob
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import zipfile

CODE = {'.go', '.ts', '.tsx', '.js', '.jsx', '.java', '.rs', '.kt', '.c', '.h', '.cc', '.cpp', '.scala',
        '.py', '.sh', '.bash', '.zsh', '.rb', '.sql'}
MAX_BYTES = 1_000_000
SWEEP_SECONDS = 20
START_SECONDS = 2

DIRECTIVE = re.compile(
    r'^(//(go:|nolint|lint:|line |export |\+build|sys |cgo )'
    r'|(//|/\*+)\s*(eslint-|@ts-|prettier-|biome-|istanbul |[#@]__PURE__)'
    r'|/\*\+'
    r'|#\s*(noqa|type:|pylint:|mypy:|fmt:|pragma:|ruff:|requires-cli:|requires-env:|!)'
    r'|--\s*noqa)'
)
OPENING = re.compile(r'^(?:/{2,}!?|/\*+|#+|-{2,}|=begin\b)')
CLOSING = re.compile(r'(?:\*+/|^=end)\s*$')
GENERATED = re.compile(r'^(//|#|--|/\*+)\s*Code generated .* DO NOT EDIT\.')
BANNER = re.compile(r'^(//|#|--|/\*+!?)[\s*]*(Copyright|SPDX-License|Licensed under)')
WHY = re.compile(r'^WHY:')
EXPORTED_DECL = re.compile(
    r'^\s*(?:func\s+(?:\([^)]*\)\s*)?|type\s+|var\s+|const\s+)([A-Z]\w*)'
)
CGO_IMPORT = re.compile(r'^import\s+"C"')
PACKAGE_DECL = re.compile(r'^package\s+(\w+)')
MAX_WHY_LINES = 3


Comment = collections.namedtuple('Comment', 'line text trailing')


def state_dir():
    return os.environ.get('AGENT_STATE_DIR') or os.path.expanduser('~/.agents/state')


def load_pygments():
    """Import the wheel next to this file, unpacked: from the wheel itself it takes 0.7 s, every time."""
    wheel = sorted(glob.glob(os.path.join(os.path.dirname(os.path.realpath(__file__)), 'pygments-*.whl')))[-1]
    home = os.path.join(state_dir(), 'pygments')
    unpacked = os.path.join(home, os.path.basename(wheel)[:-len('.whl')])
    if not os.path.isdir(unpacked):
        try:
            os.makedirs(home, exist_ok=True)
            fresh = tempfile.mkdtemp(dir=home)
            with zipfile.ZipFile(wheel) as z:
                z.extractall(fresh)
            os.rename(fresh, unpacked)
        except OSError:
            pass
    sys.path.insert(0, unpacked if os.path.isdir(unpacked) else wheel)
    from pygments import lexers, token
    return lexers, token


def is_comment(token, kind, text):
    if kind in token.String.Doc:
        return text.startswith(('//', '/*'))
    return kind in token.Comment and not any(
        kind in other for other in (token.Comment.Hashbang, token.Comment.Preproc, token.Comment.PreprocFile))


def comments(path, code):
    """List the comments in a whole file, as Comment(line, text, trailing)."""
    if not code or len(code) > MAX_BYTES:
        return []
    code = code.rstrip('\n') + '\n'
    lexers, token = load_pygments()
    pieces = []
    for start, kind, text in lexers.get_lexer_for_filename(os.path.basename(path)).get_tokens_unprocessed(code):
        if not is_comment(token, kind, text):
            continue
        if pieces and sum(map(len, pieces[-1][1:])) + pieces[-1][0] == start and not is_whole(pieces[-1][1:]):
            pieces[-1].append(text)
        else:
            pieces.append([start, text])
    found = []
    for start, *texts in pieces:
        head = code[code.rfind('\n', 0, start) + 1:start]
        found.append(Comment(code.count('\n', 0, start) + 1, ''.join(texts).strip(), bool(head.strip())))
    return found


def is_whole(texts):
    text = ''.join(texts)
    if text.startswith('/*'):
        return text.count('/*') <= text.count('*/')
    return text.endswith('\n')


def body(text):
    """Return a comment's lines without its markers."""
    text = CLOSING.sub('', OPENING.sub('', text))
    return [line.strip().removeprefix('* ').strip() for line in text.strip().splitlines() or ['']]


def next_code(lines, i):
    for line in lines[i:]:
        if line.strip():
            return line
    return ''


def is_doc_comment(run_text, follower):
    """A <=2 line comment naming the exported identifier it documents."""
    if len(run_text) > 2:
        return False
    words = run_text[0].split()
    if not words:
        return False
    m = PACKAGE_DECL.match(follower)
    if m:
        return words[:1] == ['Package'] and words[1:2] == [m.group(1)]
    m = EXPORTED_DECL.match(follower)
    return bool(m) and words[0].rstrip('.,') == m.group(1)


def is_allowed(text):
    return DIRECTIVE.match(text) or GENERATED.match(text) or BANNER.match(text)


def mark_new(after, before):
    """Pair each comment with whether it is new: there are more of it than there were."""
    known = collections.Counter(c.text for c in before)
    for c in after:
        yield c, known[c.text] <= 0
        known[c.text] -= 1


def violations(path, code, before=''):
    """Return [(lineno, [text, ...]), ...] for the disallowed comments that `before` didn't have."""
    if code == before or len(before) > MAX_BYTES:
        return []
    lines, out, runs = code.splitlines(), [], []
    for c, new in mark_new(comments(path, code), comments(path, before)):
        if is_allowed(c.text):
            continue
        if c.trailing:
            if new:
                out.append((c.line, ['(trailing) ' + c.text]))
            continue
        run = runs[-1] if runs else None
        if not run or run['end'] != c.line:
            run = {'start': c.line, 'texts': [], 'new': False}
            runs.append(run)
        run['texts'] += body(c.text)
        run['new'] = run['new'] or new
        run['end'] = c.line + c.text.count('\n') + 1
    for run in runs:
        texts = run['texts']
        follower = next_code(lines, run['end'] - 1)
        explains = WHY.match(texts[0]) and len(texts) <= MAX_WHY_LINES
        if run['new'] and not (explains or CGO_IMPORT.match(follower) or is_doc_comment(texts, follower)):
            out.append((run['start'], texts))
    return sorted(out)


def judge(path, code, before):
    return violations(path, code, before) if os.path.splitext(path)[1] in CODE else []


PATCH_FILE = re.compile(r'\*\*\* (Add|Update|Delete) File: (.+)')
MOVED = '*** Move to: '
SKIP_DIRS = ('.claude/worktrees/', 'vendor/', 'node_modules/')


def advice(found, where):
    shown = '\n'.join(
        f'  {loc}: ' + ' / '.join(t[:90] for t in texts[:4])
        for loc, texts in found[:8]
    )
    extra = '' if len(found) <= 8 else f'  ...and {len(found) - 8} more\n'
    return (
        f'DENIED - {len(found)} new comment(s) in {where}:\n{shown}\n{extra}\n'
        'Comments are denied by default. Delete these and re-apply. Do NOT '
        'shorten them - a shorter narration is still narration. Put the meaning '
        'in the code: rename the variable/function/type, extract a named helper, '
        'introduce a named constant, or let a test name state the behaviour.\n\n'
        'A comment is ONLY for context the code cannot hold, because it lives '
        'outside the code: a third-party constraint or quirk, a documented '
        'external requirement, an upstream bug, a spec or protocol rule that '
        'explains why the procedure looks the way it does. Write it as '
        '"WHY: <one-line reason> <link to the doc/ticket>" - a link plus the '
        'shortest overview that makes the constraint understandable, at most 3 '
        'lines. It provides context; it never narrates what the next lines do.\n'
        'Also allowed: a <=2 line doc comment on an EXPORTED identifier starting '
        'with that identifier name. Nothing else. If you cannot name an external '
        'source for the comment, the answer is better naming, not a comment.\n'
    )


def read(path):
    try:
        with open(path, encoding='utf-8', errors='replace') as f:
            return f.read()
    except OSError:
        return ''


def find(lines, wanted, start):
    """Find the lines as Codex does: exact, else without the spaces at the end, else without those around."""
    for same in (str, str.rstrip, str.strip):
        sought = [same(w) for w in wanted]
        for i in range(start, len(lines) - len(sought) + 1):
            if same(lines[i]) == sought[0] and [same(n) for n in lines[i:i + len(sought)]] == sought:
                return i
    return None


def applied(lines, hunks):
    """Return the lines after the hunks. One that fits nowhere ends it: Codex refuses such a patch itself."""
    at = 0
    for anchor, old, new in hunks:
        place = find(lines, [anchor], at) if anchor else None
        at = at if place is None else place + 1
        place = find(lines, old, at) if old else len(lines)
        if place is None:
            break
        lines[place:place + len(old)] = new
        at = place + len(new) if old else at
    return lines


def patched(patch, cwd):
    """Read a patch as Codex sends it: the path, the text before and the text after of each file it writes."""
    files = []
    for line in patch.replace('\r\n', '\n').split('\n*** End Patch')[0].split('\n'):
        header = PATCH_FILE.match(line)
        if header:
            files.append({'how': header[1], 'from': header[2].strip(), 'to': header[2].strip(), 'hunks': [('', [], [])]})
        elif files and line.startswith(MOVED):
            files[-1]['to'] = line[len(MOVED):].strip()
        elif not files or line.startswith('*** '):
            continue
        elif line.startswith('@@'):
            files[-1]['hunks'].append((line[2:].strip(), [], []))
        else:
            _, old, new = files[-1]['hunks'][-1]
            old += [line[1:]] * (line[:1] != '+')
            new += [line[1:]] * (line[:1] != '-')
    gone = [f['from'] for f in files if f['how'] == 'Delete']
    for f in files:
        if f['how'] == 'Delete':
            continue
        before = read(os.path.join(cwd, f['from']))
        lines = [] if f['how'] == 'Add' else before.removesuffix('\n').split('\n')
        if f['how'] == 'Add':
            before = '\n'.join([before] + [read(os.path.join(cwd, g)) for g in gone if same_kind(g, f['to'])])
        yield f['to'], before, '\n'.join(applied(lines, f['hunks'])) + '\n'


def same_kind(path, other):
    return os.path.splitext(path)[1] == os.path.splitext(other)[1]


def hook_pre(data):
    ti = data.get('tool_input') or {}
    if data.get('tool_name') != 'apply_patch':
        return judge_input(data, ti)
    patch = str(ti.get('command') or ti.get('input') or '')
    found = [(path, judge(path, after, before)) for path, before, after in patched(patch, data.get('cwd') or os.getcwd())]
    return '\n'.join(advice([(f'L{ln}', t) for ln, t in new], os.path.basename(path)) for path, new in found if new) or None


def judge_input(data, ti):
    path = ti.get('file_path') or ''
    before = read(os.path.join(data.get('cwd') or os.getcwd(), path))
    after, apart = before, []
    if 'content' in ti:
        after = ti['content']
    for e in ti.get('edits') or [ti] * ('new_string' in ti):
        old, new = e.get('old_string') or '', e.get('new_string') or ''
        if old and old in after:
            after = after.replace(old, new, -1 if e.get('replace_all') else 1)
        elif not old and not after:
            after = new
        else:
            apart += judge(path, new, old)
    found = judge(path, after, before) + apart
    if not found:
        return None
    return advice([(f'L{ln}', t) for ln, t in found], os.path.basename(path))


def git(cwd, *args):
    try:
        return subprocess.run(('git',) + args, cwd=cwd, capture_output=True, encoding='utf-8',
                              errors='replace', timeout=10).stdout
    except Exception:
        return ''


def ledger_path(data):
    run = os.path.join(state_dir(), 'run')
    try:
        os.makedirs(run, exist_ok=True)
    except Exception:
        return None
    return os.path.join(run, 'comment-guard-%s.json' % data.get('session_id', 'x'))


def load(path):
    try:
        with open(path) as f:
            return json.load(f).get('roots') or {}
    except Exception:
        return {}


def changed(root):
    """Yield the path and the HEAD text of each code file that differs from HEAD.

    A new file is held against the deleted ones of its kind, because a file that was renamed and
    edited is one of each.
    """
    deleted = [g for g in git(root, 'diff', '--name-only', '--no-renames', '--diff-filter=D', '-z', 'HEAD').split('\0') if g]
    for entry in git(root, 'status', '--porcelain', '--no-renames', '-z', '-uall').split('\0'):
        code, rel = entry[:2], entry[3:]
        if len(entry) < 4 or 'D' in code or os.path.splitext(rel)[1] not in CODE or any(d in rel for d in SKIP_DIRS):
            continue
        new = code in ('??', 'A ', 'AM', ' A')
        names = [g for g in deleted if same_kind(g, rel)] if new else [rel]
        yield rel, lambda names=names: git(root, 'show', *(f'HEAD:{n}' for n in names)) if names else ''


def sweep(data, seconds, starts=False):
    """Return the comments that are new in the working tree since the last sweep of this session, and remember them.

    The first sweep of a repo only remembers, and so do files the last one had no time for:
    nobody can tell then whether this session wrote them. A worktree made since the last sweep
    is this session's. A turn without an end was interrupted, and the next one answers for it.
    """
    path = ledger_path(data)
    root = git(data.get('cwd') or os.getcwd(), 'rev-parse', '--show-toplevel').strip()
    if not root:
        return []
    roots = load(path) if path else {}
    known = roots.get(root) or {}
    if starts and known.get('open'):
        return []
    if not known and roots and os.path.isfile(os.path.join(root, '.git')):
        last = max(r['at'] for r in roots.values())
        known = {'at': last} if os.path.getmtime(os.path.join(root, '.git')) > last else {}
    seen, floor, unread = set(known.get('seen', [])), known.get('at'), set(known.get('unread', []))
    began, fresh, left = time.time(), [], set()
    for rel, before in changed(root):
        full = os.path.join(root, rel)
        try:
            if floor is not None and rel not in unread and os.path.getmtime(full) <= floor:
                continue
        except OSError:
            continue
        if time.time() > began + seconds:
            left.add(rel)
            continue
        for ln, texts in violations(rel, read(full), before()):
            key = f'{rel}\t{" ".join(texts)}'
            if key not in seen and floor is not None and rel not in unread:
                fresh.append((f'{rel}:{ln}', texts))
            seen.add(key)
    if path:
        roots[root] = {'seen': sorted(seen), 'at': began, 'unread': sorted(left), 'open': starts}
        for other in roots.values():
            other['open'] = starts and other.get('open', False)
        try:
            with open(path, 'w') as f:
                json.dump({'roots': roots}, f)
        except OSError:
            pass
    return fresh


def hook_start(data):
    """At each message of the user: what is there now was not written in the turn that starts."""
    sweep(data, START_SECONDS, starts=True)


def hook_stop(data):
    fresh = sweep(data, SWEEP_SECONDS)
    if data.get('stop_hook_active') or not fresh:
        return None
    return advice(fresh, 'the working tree') + (
        '\nThese files changed during your turn, but somebody else may work in this checkout too: '
        'remove only the comments you wrote.\n')


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    stop = '--stop' in sys.argv
    try:
        msg = hook_start(data) if '--start' in sys.argv else hook_stop(data) if stop else hook_pre(data)
    except Exception as err:
        if stop:
            print(json.dumps({'systemMessage': f'comment-guard is off, no comment was checked: {err!r}'}))
        return
    if msg:
        sys.stderr.write(msg)
        sys.exit(2)
    sys.exit(0)


if __name__ == '__main__':
    main()
