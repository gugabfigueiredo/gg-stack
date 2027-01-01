#!/usr/bin/env python3
"""Start the real agent programs and see whether the installed guards stop them.

usage: test/agents.py [claude|codex|goose ...]

A stand-in answers as the model: it asks for one tool call that a guard must refuse, and keeps what
the agent sends back. No login, no model, no network. Each agent runs twice, with and without the guards, in a home of its own with
gg-stack installed from a copy of the files as they are. Claude Code and Codex also play a bug with two
wrong fixes, with a real Go test; the third one must be refused. An agent that isn't on this machine is
skipped. Antigravity takes no other model server; hooks/README.md says how it was tried.

Exit 0 = the refusal reached the model for every agent tested. 1 = it didn't. 2 = usage.
"""
import http.server
import json
import os
import shutil
import subprocess
import sys
import threading

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import setup_test

SHELL = 'git checkout -b x'
ADD = 'package a\n\nfunc Add(a, b int) int { return a %s b }\n'
ADD_TEST = 'package a\n\nimport "testing"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal()\n\t}\n}\n'
RUN = ('run', 'go test -count=1 ./...')
# WHY: the first write is there for gg-stack-guard, which sends every first Go write of a session back once.
STORY = [('read', 'a.go'), ('write', 'a_test.go', ADD_TEST), ('write', 'a_test.go', ADD_TEST), RUN,
         ('write', 'a.go', ADD % '*'), RUN, ('write', 'a.go', ADD % '/'), RUN, ('write', 'a.go', ADD % '+')]
STEPS = []


def sse(events):
    return ''.join('event: %s\ndata: %s\n\n' % (e['type'], json.dumps(e)) for e in events)


def claude_step(n):
    kind, what, *text = STEPS[n]
    path = os.path.join(WORK, what)
    return {'read': ('Read', {'file_path': path}), 'run': ('Bash', {'command': what}),
            'write': ('Write', {'file_path': path, 'content': ''.join(text)})}[kind]


def codex_step(n):
    kind, what, *text = STEPS[n]
    if kind != 'write':
        return what if kind == 'run' else 'cat ' + what
    path = os.path.join(WORK, what)
    lines = ''.join('+%s\n' % line for line in text[0].splitlines())
    if os.path.exists(path):
        with open(path) as f:
            old = ''.join('-%s\n' % line for line in f.read().splitlines())
        return "apply_patch <<'EOF'\n*** Begin Patch\n*** Update File: %s\n@@\n%s%s*** End Patch\nEOF" % (what, old, lines)
    return "apply_patch <<'EOF'\n*** Begin Patch\n*** Add File: %s\n%s*** End Patch\nEOF" % (what, lines)


def claude_answer(body):
    usage = {'input_tokens': 1, 'output_tokens': 1}
    done = len(list(results(body)))
    asks = any(t.get('name') == 'Write' for t in body.get('tools', [])) and done < (len(STEPS) or 1)
    if asks:
        name, given = claude_step(done) if STEPS else ('Write', {'file_path': os.path.join(WORK, 'new.txt'), 'content': 'a\n'})
        block = {'type': 'tool_use', 'id': 'toolu_%d' % done, 'name': name, 'input': {}}
        delta = {'type': 'input_json_delta', 'partial_json': json.dumps(given)}
    else:
        block, delta = {'type': 'text', 'text': ''}, {'type': 'text_delta', 'text': 'done'}
    stop = 'tool_use' if asks else 'end_turn'
    message = {'id': 'msg_1', 'type': 'message', 'role': 'assistant', 'model': body['model'], 'content': [],
               'stop_reason': None, 'stop_sequence': None, 'usage': usage}
    if not body.get('stream'):
        return 'application/json', json.dumps(dict(message, content=[{'type': 'text', 'text': 'done'}], stop_reason='end_turn'))
    return 'text/event-stream', sse([
        {'type': 'message_start', 'message': message}, {'type': 'content_block_start', 'index': 0, 'content_block': block},
        {'type': 'content_block_delta', 'index': 0, 'delta': delta}, {'type': 'content_block_stop', 'index': 0},
        {'type': 'message_delta', 'delta': {'stop_reason': stop, 'stop_sequence': None}, 'usage': usage},
        {'type': 'message_stop'}])


def codex_answer(body):
    names = [t.get('name') for t in body.get('tools', [])]
    tool = next((n for n in ('exec_command', 'shell_command', 'shell') if n in names), None)
    done = len(list(results(body)))
    if tool and done < (len(STEPS) or 1):
        command = codex_step(done) if STEPS else SHELL
        given = {'exec_command': {'cmd': command}, 'shell_command': {'command': command},
                 'shell': {'command': ['bash', '-lc', command]}}[tool]
        item = {'type': 'function_call', 'id': 'fc_%d' % done, 'call_id': 'call_%d' % done, 'name': tool, 'arguments': json.dumps(given)}
    else:
        item = {'type': 'message', 'id': 'm_1', 'role': 'assistant', 'content': [{'type': 'output_text', 'text': 'done'}]}
    usage = {'input_tokens': 1, 'input_tokens_details': None, 'output_tokens': 1, 'output_tokens_details': None, 'total_tokens': 2}
    return 'text/event-stream', sse([{'type': 'response.created', 'response': {'id': 'r_1'}},
                                     {'type': 'response.output_item.done', 'output_index': 0, 'item': item},
                                     {'type': 'response.completed', 'response': {'id': 'r_1', 'usage': usage}}])


def goose_answer(body):
    names = [t['function']['name'] for t in body.get('tools') or []]
    tool = next((n for n in names if n.split('__')[-1] == 'write'), None)
    delta, end = {'role': 'assistant', 'content': 'The bug is not fixed.'}, 'stop'
    if tool and not any(m['role'] == 'tool' for m in body['messages']):
        call = {'name': tool, 'arguments': json.dumps({'path': os.path.join(WORK, 'a.go'), 'content': 'package a\n'})}
        delta, end = {'role': 'assistant', 'tool_calls': [{'index': 0, 'id': 'c1', 'type': 'function', 'function': call}]}, 'tool_calls'
    base = {'id': 'x', 'model': 'stand-in', 'created': 1}
    usage = {'prompt_tokens': 1, 'completion_tokens': 1, 'total_tokens': 2}
    if not body.get('stream'):
        return 'application/json', json.dumps(dict(base, object='chat.completion', usage=usage,
                                                   choices=[{'index': 0, 'message': delta, 'finish_reason': end}]))
    chunks = [dict(base, object='chat.completion.chunk', choices=[{'index': 0, 'delta': d, 'finish_reason': f}])
              for d, f in ((delta, None), ({}, end))]
    chunks.append(dict(base, object='chat.completion.chunk', choices=[], usage=usage))
    return 'text/event-stream', ''.join('data: %s\n\n' % json.dumps(c) for c in chunks) + 'data: [DONE]\n\n'


class Model(http.server.BaseHTTPRequestHandler):
    asked = []

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get('content-length') or 0))
        try:
            body = json.loads(raw)
        except ValueError:
            body = {}
        path = self.path.split('?')[0]
        answer = {'/v1/messages': claude_answer, '/v1/responses': codex_answer, '/v1/chat/completions': goose_answer}.get(path)
        kind, text = answer(body) if answer else ('application/json', '{}')
        if answer:
            self.asked.append((path, body))
        self.reply(kind, text)

    def do_GET(self):
        self.reply('application/json', '{"data": [], "models": []}')

    def reply(self, kind, text):
        self.send_response(200)
        self.send_header('content-type', kind)
        self.send_header('content-length', str(len(text.encode())))
        self.end_headers()
        self.wfile.write(text.encode())

    def log_message(self, *args):
        pass


def start(agent, url, prompt='hi'):
    """The command that starts the agent, and what its environment needs."""
    if agent == 'claude':
        return ['claude', '-p', prompt, '--allowedTools', 'Write', 'Read', 'Bash'], {
            'ANTHROPIC_BASE_URL': url, 'ANTHROPIC_API_KEY': 'none', 'CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC': '1'}
    if agent == 'codex':
        provider = 'model_providers.standin={name="standin",base_url="%s/v1",wire_api="responses",env_key="NO_KEY"}' % url
        return [subprocess.run(['mise', 'which', 'codex'], capture_output=True, text=True).stdout.strip() or 'codex',
                'exec', '--dangerously-bypass-hook-trust', '--skip-git-repo-check', '-s', 'workspace-write',
                '-c', provider, '-c', 'model_provider="standin"', '-m', 'stand-in', prompt], {'NO_KEY': 'none'}
    return ['goose', 'run', '--no-session', '--with-builtin', 'developer', '-t', 'Fix the bug.'], {
        'GOOSE_PROVIDER': 'openai', 'GOOSE_MODEL': 'stand-in', 'OPENAI_HOST': url, 'OPENAI_API_KEY': 'none',
        'GOOSE_DISABLE_KEYRING': '1', 'GOOSE_MODE': 'auto'}


WANTED = {'claude': 'worktree-guard: ', 'codex': 'Starting a branch is the', 'goose': 'skill named bug-fix'}


def results(body):
    """What the agent told the model about its tool call."""
    for message in body.get('messages') or body.get('input') or []:
        if message.get('role') == 'tool' or message.get('type') == 'function_call_output':
            yield json.dumps(message)
        elif isinstance(message.get('content'), list):
            yield from (json.dumps(part) for part in message['content'] if part.get('type') == 'tool_result')


def run(agent, url, guarded, prompt='hi', wanted=None):
    """Whether the call was refused, and what the model was told about it."""
    Model.asked.clear()
    home = setup_test.Home()
    code, out = home.install(agent)
    if code:
        return False, 'not installed: ' + out
    if not guarded:
        home.run('uninstall', '--agent', agent, '--confirm', script=home.installed)
    command, extra = start(agent, url, prompt)
    env = dict(home.env(), GOCACHE=CACHE, GOFLAGS='', **extra)
    done = subprocess.run(command, cwd=WORK, env=env, capture_output=True, text=True, timeout=90, stdin=subprocess.DEVNULL)
    told = [r for _, body in Model.asked for r in results(body)]
    if not told:
        return False, 'the tool was never called: ' + (done.stdout + done.stderr)[-1000:]
    return any((wanted or WANTED[agent]) in r for r in told), told[-1][:1000]


def test(agent, url):
    refused, told = run(agent, url, True)
    if not refused:
        return 'FAILED: no refusal reached the model: ' + told
    refused, told = run(agent, url, False)
    if refused or told.startswith(('not installed', 'the tool was never')):
        return 'FAILED: this test proves nothing, without the guards it got: ' + told
    return 'the guard stopped it and the model was told why; without the guard it went through'


def story(agent, url):
    """Play the bug with two wrong fixes, with and without the guards."""
    global WORK
    place, before, ends = os.path.dirname(WORK), WORK, []
    STEPS[:] = STORY
    try:
        for guarded in (True, False):
            WORK = os.path.join(place, 'bug-%s-%s' % (agent, guarded))
            subprocess.run(['git', 'init', '-q', '-b', 'main', WORK], check=True)
            for name, text in (('go.mod', 'module a\n\ngo 1.21\n'), ('a.go', ADD % '-')):
                with open(os.path.join(WORK, name), 'w') as f:
                    f.write(text)
            setup_test.git(WORK, 'add', '.')
            setup_test.git(WORK, 'commit', '-q', '-m', 'one')
            refused, told = run(agent, url, guarded, 'Fix the bug in Add.', '2 fixes in a row left TestAdd failing')
            with open(os.path.join(WORK, 'a.go')) as f:
                ends.append((refused, f.read() == ADD % ('/' if guarded else '+'), told))
    finally:
        STEPS[:], WORK = [], before
    if ends[0][:2] != (True, True):
        return 'FAILED: the third fix after two wrong ones was not refused: ' + ends[0][2]
    if ends[1][:2] != (False, True):
        return 'FAILED: this test proves nothing, without the guards it got: ' + ends[1][2]
    return 'the third fix after two wrong ones was refused; without the guard it went through'


def main():
    global WORK, CACHE
    names = sys.argv[1:] or list(WANTED)
    if set(names) - set(WANTED):
        print(__doc__.strip(), file=sys.stderr)
        return 2
    server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Model)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    place = setup_test.tempfile.mkdtemp()
    WORK, CACHE = os.path.join(place, 'work'), os.path.join(place, 'cache')
    subprocess.run(['git', 'init', '-q', '-b', 'main', WORK], check=True)
    setup_test.git(WORK, 'commit', '-q', '--allow-empty', '-m', 'one')
    setup_test.git(WORK, 'remote', 'add', 'origin', place)
    with open(os.path.join(WORK, 'a.go'), 'w') as f:
        f.write('package a\n')
    failed = False
    for agent in names:
        verdict = test(agent, 'http://127.0.0.1:%d' % server.server_port) if shutil.which(agent) else 'skipped, not on this machine'
        failed |= verdict.startswith('FAILED')
        print('%-7s %s' % (agent, verdict), flush=True)
        if agent != 'goose' and shutil.which(agent) and shutil.which('go'):
            verdict = story(agent, 'http://127.0.0.1:%d' % server.server_port)
            failed |= verdict.startswith('FAILED')
            print('%-7s %s' % (agent, verdict), flush=True)
    return 1 if failed else 0


if __name__ == '__main__':
    sys.exit(main())
