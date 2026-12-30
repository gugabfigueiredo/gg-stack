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

Two entry points, one rule set, both compare the file before and after:
  PreToolUse Write|Edit|MultiEdit  - applies the edit in memory, so the comment
                                     never reaches disk and what was already in
                                     the file is never flagged.
  Stop (--stop)                    - compares changed files with HEAD, catching
                                     edits made through Bash that no tool
                                     matcher sees.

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
    if code == before:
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


def hook_pre(data):
    ti = data.get('tool_input') or {}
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


def hook_stop(data):
    """Report only comments this session introduced.

    A sweep of everything dirty vs HEAD re-flags uncommitted work the turn never
    touched, every turn until it is committed. So the first Stop of a session
    records what was already there and reports nothing; later ones report only
    what is new, and an mtime floor keeps the scan to files since touched.
    """
    path = ledger_path(data)
    seen, floor = set(), None
    if path and os.path.exists(path):
        try:
            blob = json.load(open(path))
            seen, floor = set(blob.get('seen', [])), blob.get('at')
        except Exception:
            pass
    first = floor is None
    cwd = data.get('cwd') or os.getcwd()
    root = git(cwd, 'rev-parse', '--show-toplevel').strip()
    if not root:
        return None
    found, deadline = [], time.time() + SWEEP_SECONDS
    for entry in git(cwd, 'status', '--porcelain', '-z', '-uall').split('\0'):
        if len(entry) < 4 or time.time() > deadline:
            continue
        code, rel = entry[:2], entry[3:]
        if code[0] == 'D' or code[1] == 'D' or os.path.splitext(rel)[1] not in CODE:
            continue
        if any(d in rel for d in SKIP_DIRS):
            continue
        full = os.path.join(root, rel)
        try:
            if not first and os.path.getmtime(full) <= floor:
                continue
        except Exception:
            continue
        before = '' if code == '??' else git(root, 'show', f'HEAD:{rel}')
        found += [(f'{rel}:{ln}', t) for ln, t in violations(rel, read(full), before)]
    fresh = [(loc, t) for loc, t in found
             if f'{loc.split(":")[0]}\t{" ".join(t)}' not in seen]
    if path:
        keys = [f'{loc.split(":")[0]}\t{" ".join(t)}' for loc, t in found]
        try:
            json.dump({'seen': sorted(seen | set(keys)), 'at': time.time()},
                      open(path, 'w'))
        except Exception:
            pass
    if first or data.get('stop_hook_active') or not fresh:
        return None
    return advice(fresh, 'the working tree')


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    stop = '--stop' in sys.argv
    try:
        msg = hook_stop(data) if stop else hook_pre(data)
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
