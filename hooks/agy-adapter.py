#!/usr/bin/env python3
"""Antigravity hook adapter. Bridges Antigravity's protojson hook contract to the shared hooks.

Usage: agy-adapter.py <SessionStart|PreInvocation|PreToolUse|Stop> <hook-script> [args...]

Translates Antigravity's camelCase hook payloads (conversationId, toolCall, lastUserInput,
continuationActive) into the common hook payload read by ~/.agents/hooks/*, runs the hook,
and translates exit-2 denials, permission decisions, and stdout context back into strict
Antigravity protojson on stdout (exiting 0 so denials are honored rather than failing open).
"""
import json
import os
import subprocess
import sys

WRITE_TOOLS = {'write_file', 'write_to_file'}
EDIT_TOOLS = {'edit_file', 'replace_file_content', 'multi_replace_file_content'}
SHELL_TOOLS = {'run_command'}
READ_TOOLS = {'read_file', 'view_file'}


def workspace_dir(data):
    cwd = data.get('cwd') or ''
    if cwd:
        return cwd
    paths = data.get('workspacePaths') or []
    return paths[0] if paths and isinstance(paths[0], str) else ''


def translate_tool(tc):
    name = tc.get('name') or ''
    args = tc.get('args') if isinstance(tc.get('args'), dict) else {}
    path = args.get('Path') or args.get('TargetFile') or args.get('AbsolutePath') or args.get('file_path') or ''
    if name in WRITE_TOOLS:
        content = args.get('Content') if 'Content' in args else args.get('CodeContent', args.get('content', ''))
        return 'Write', {'file_path': path, 'content': content}
    if name in EDIT_TOOLS:
        raw_edits = args.get('Edits') or args.get('ReplacementChunks')
        if isinstance(raw_edits, list):
            edits = [
                {
                    'old_string': e.get('Target') if 'Target' in e else e.get('TargetContent', ''),
                    'new_string': e.get('Replacement') if 'Replacement' in e else e.get('ReplacementContent', ''),
                }
                for e in raw_edits if isinstance(e, dict)
            ]
            return 'MultiEdit', {'file_path': path, 'edits': edits}
        old_s = args.get('Target') if 'Target' in args else args.get('TargetContent', '')
        new_s = args.get('Replacement') if 'Replacement' in args else args.get('ReplacementContent', '')
        return 'Edit', {'file_path': path, 'old_string': old_s, 'new_string': new_s}
    if name in SHELL_TOOLS:
        cmd = args.get('CommandLine') if 'CommandLine' in args else args.get('command', '')
        return 'Bash', {'command': cmd}
    if name in READ_TOOLS:
        return 'Read', dict(args, file_path=path)
    return name, args


def resolve_cmd(cmd):
    if cmd and not os.access(cmd[0], os.X_OK):
        if cmd[0].endswith('.py'):
            return [sys.executable, *cmd]
        if cmd[0].endswith('.sh'):
            return ['bash', *cmd]
    return cmd


def run_child(cmd, payload, cwd, sid):
    env = dict(os.environ, AGENT_NAME='antigravity')
    if sid:
        env['AGENT_SESSION_ID'] = sid
    if cwd:
        env['CLAUDE_PROJECT_DIR'] = cwd
    run_cwd = cwd if cwd and os.path.isdir(cwd) else None
    return subprocess.run(
        resolve_cmd(cmd),
        input=json.dumps(payload),
        capture_output=True,
        text=True,
        env=env,
        cwd=run_cwd,
    )


def inject_system(text):
    text = text.strip()
    if not text:
        return {}
    return {'injectSteps': [{'systemMessage': {'systemMessage': text}}]}


def handle_pre_tool_use(data, cmd):
    sid = data.get('conversationId') or ''
    cwd = workspace_dir(data)
    tc = data.get('toolCall') if isinstance(data.get('toolCall'), dict) else {}
    tool_name, tool_input = translate_tool(tc)
    payload = {'session_id': sid, 'cwd': cwd, 'tool_name': tool_name, 'tool_input': tool_input}
    r = run_child(cmd, payload, cwd, sid)
    if r.returncode == 2:
        return {'decision': 'deny', 'reason': (r.stderr or r.stdout).strip()}
    if r.returncode == 0 and r.stdout.strip():
        try:
            out = json.loads(r.stdout)
        except ValueError:
            return {'decision': 'allow'}
        hso = out.get('hookSpecificOutput') if isinstance(out, dict) else None
        if isinstance(hso, dict) and hso.get('permissionDecision') in ('allow', 'deny', 'ask', 'force_ask'):
            res = {'decision': hso['permissionDecision']}
            if hso.get('permissionDecisionReason'):
                res['reason'] = hso['permissionDecisionReason']
            return res
    return {'decision': 'allow'}


def handle_session_start(data, cmd):
    sid = data.get('conversationId') or ''
    cwd = workspace_dir(data)
    r = run_child(cmd, {'session_id': sid, 'cwd': cwd}, cwd, sid)
    return inject_system(r.stdout) if r.returncode == 0 else {}


def handle_pre_invocation(data, cmd):
    if data.get('invocationNum', 0) != 0:
        return {}
    sid = data.get('conversationId') or ''
    cwd = workspace_dir(data)
    payload = {'session_id': sid, 'cwd': cwd, 'prompt': data.get('lastUserInput') or ''}
    r = run_child(cmd, payload, cwd, sid)
    return inject_system(r.stdout) if r.returncode == 0 else {}


def handle_stop(data, cmd):
    reason = data.get('terminationReason') or ''
    if reason and reason != 'NO_TOOL_CALL':
        return {}
    sid = data.get('conversationId') or ''
    cwd = workspace_dir(data)
    payload = {'session_id': sid, 'cwd': cwd, 'stop_hook_active': bool(data.get('continuationActive'))}
    r = run_child(cmd, payload, cwd, sid)
    if r.returncode == 2:
        return {'decision': 'continue', 'reason': (r.stderr or r.stdout).strip()}
    return {}


HANDLERS = {
    'PreToolUse': handle_pre_tool_use,
    'SessionStart': handle_session_start,
    'PreInvocation': handle_pre_invocation,
    'Stop': handle_stop,
}


def main():
    if len(sys.argv) < 3 or sys.argv[1] not in HANDLERS:
        sys.exit(__doc__)
    event, cmd = sys.argv[1], sys.argv[2:]
    try:
        data = json.load(sys.stdin)
    except ValueError:
        data = {}
    try:
        result = HANDLERS[event](data if isinstance(data, dict) else {}, cmd)
    except OSError:
        result = {'decision': 'allow'} if event == 'PreToolUse' else {}
    json.dump(result, sys.stdout)
    return 0


if __name__ == '__main__':
    sys.exit(main())
