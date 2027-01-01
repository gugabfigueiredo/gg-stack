#!/usr/bin/env python3
"""Skill route guard. Asks before a command that a skill owns, or that is a person's to run.

  - starting a branch or opening a PR by hand: the `branch` and `pr` skills (or a layer over them)
    do it, with gates a hand-typed command skips
  - merging a PR, also through `gh api` or a tool of an MCP server, or setting it to merge by itself
  - a force-push: --force, --force-with-lease, --mirror, or a `+` before the branch

This PreToolUse hook sees only the command the agent types, so the skills' own scripts run these
commands freely. A match returns "ask": the user approves it, and the reason names the way on.
With --deny (for agents that don't stop at "ask": Codex, Goose and Antigravity) it denies.

Not seen: a git alias, a command inside a script or behind a variable, text piped or passed with
`<<<` into a shell or `gh api`, and what ssh, find, trap or `git submodule foreach` are told to run.
Text in quotes and in a heredoc is text, not a command, unless a shell reads the heredoc or it holds
a `$(...)` that the shell runs. The words of an array count as a command, since they usually become
one.
"""
import json
import re
import shlex
import sys

GIT_GLOBAL_WITH_ARG = {'-C', '-c', '--git-dir', '--work-tree', '--namespace', '--exec-path', '--config-env'}
PUSH_WITH_ARG = {'-o', '--push-option', '--repo', '--receive-pack', '--exec'}
API_WITH_ARG = {'-X', '--method', '-f', '--raw-field', '-F', '--field', '-H', '--header', '-q', '--jq', '-t', '--template',
                '-p', '--preview', '--input', '--cache', '--hostname'}
KEYWORDS = {'then', 'do', 'else', 'elif', 'if', 'while', 'until', '!', '{'}
WRAPPERS = {'env', 'command', 'sudo', 'exec', 'nohup', 'time', 'timeout', 'nice', 'xargs', 'setsid', 'stdbuf', 'noglob', 'watch',
            'parallel'}
RUNNERS = {'mise', 'op'}
SHELLS = {'bash', 'sh', 'zsh', 'dash', 'fish'}
PROGRAMS = {'git', 'gh', 'curl', 'eval', 'echo', 'printf', 'grep', 'rg'} | SHELLS | WRAPPERS
PLAIN = re.compile(r"""[^\s\\'"`$#;&|()<>]+""")
PLAIN_QUOTED = re.compile(r'[^"\\`$]+')
ANSI_QUOTED = re.compile(r"\$'((?:[^'\\]|\\.)*)'", re.S)
BACKTICKS = re.compile(r'`((?:[^`\\]|\\.)*)`', re.S)
HEREDOC = re.compile(r"""<<(-?)[ \t]*((?:'[^'\n]*'|"[^"\n]*"|\\.|[^\s;&|<>()'"\\`])+)""")
MERGE_TOOL = re.compile(r'(?!disable|get|list|check).*(?:merge(?:pull|merge)request|acceptmergerequest|mergepr$|(?:pullrequest|pr)(?:auto)?merge$|'
                        r'automerge)')
MERGE_QUERY = re.compile(r'\b(?:mergePullRequest|enablePullRequestAutoMerge|enqueuePullRequest|mergeBranch)\b')

BRANCH = ('Starting a branch is the `branch` skill (or a layer over it)', 'Run the skill instead')
PR = ('Opening a PR is the `pr` skill (or a layer over it)', 'Run the skill instead')
MERGE = ('Merging is for people', 'Give the user the link to the PR, and say what is still open on it')
FORCE = ('A force-push replaces commits that others may have',
         'Push a new commit instead. If the history has to change, tell the user which commits would go')


class Unclosed(ValueError):
    pass


class Command:
    def __init__(self):
        self.argv, self.stdin = [], []


class Reader:
    """Splits shell text into commands. What `$(...)` holds is a command of its own, and stays one word outside."""

    def __init__(self, text):
        self.text, self.found, self.waiting = text, [], []
        self.last, start = {}, 0
        for line in text.split('\n') if '<<' in text else []:
            self.last[line.split(')')[0].strip()] = start
            start += len(line) + 1
        self.read(0, False)

    def read(self, i, inside):
        """Read from i to the end, or with inside to the `)` that closes it. Returns where it stopped."""
        text, command, word = self.text, Command(), None
        outer, self.waiting = self.waiting, []
        self.found.append(command)
        while i < len(text):
            char, start = text[i], i
            plain = PLAIN.match(text, i)
            if plain:
                word, i = (word or '') + plain.group(), plain.end()
                continue
            if char == '#' and word is None:
                i = text.find('\n', i)
                if i < 0:
                    break
                continue
            if char == '|' and text[i - 1:i] == '>':
                i += 1
                continue
            if char in ' \t\r\n;|()' or char == '&' and text[i - 1:i] not in ('<', '>') and text[i + 1:i + 2] != '>':
                if word is not None:
                    command.argv.append(word)
                    word = None
                i += 1
                if char == '(' and inside:
                    i = self.read(i, True)
                elif char == ')' and inside:
                    self.waiting = outer
                    return i
                elif char == '\n':
                    i = self.heredocs(i, inside)
                if char not in ' \t\r':
                    command = Command()
                    self.found.append(command)
                continue
            heredoc = char == '<' and HEREDOC.match(text, i)
            if heredoc:
                self.waiting.append((heredoc, command))
                i = heredoc.end()
                continue
            if text.startswith('<<<', i):
                word, i = (word or '') + '<<<', i + 3
                continue
            if char == '\\':
                word, i = word if text[i + 1:i + 2] == '\n' else (word or '') + text[i + 1:i + 2], i + 2
                continue
            if char == "'":
                i = text.find("'", i + 1) + 1
                if not i:
                    raise Unclosed
                word = (word or '') + text[start + 1:i - 1]
                continue
            if char == '"':
                said, i = self.quoted(i + 1)
            else:
                said, i = self.special(i)
            word = (word or '') + said
        if inside:
            raise Unclosed
        if word is not None:
            command.argv.append(word)
        return i

    def quoted(self, i):
        text, parts = self.text, []
        while i < len(text):
            plain = PLAIN_QUOTED.match(text, i)
            if plain:
                said, i = plain.group(), plain.end()
            elif text[i] == '"':
                return ''.join(parts), i + 1
            elif text[i] == '\\':
                said, i = text[i + 1:i + 2] if text[i + 1:i + 2] in ('"', '\\', '$', '`') else text[i:i + 2], i + 2
            else:
                said, i = self.special(i, True)
            parts.append(said)
        raise Unclosed

    def special(self, i, in_quotes=False):
        """A substitution, a $'...' or a character that means nothing more here."""
        text = self.text
        if text.startswith('$(', i) or not in_quotes and text[i:i + 2] in ('<(', '>('):
            end = self.read(i + 2, True)
            return text[i:end], end
        if text[i] == '`':
            inner = BACKTICKS.match(text, i)
            if not inner:
                raise Unclosed
            self.found += Reader(re.sub(r'\\([`\\$])', r'\1', inner.group(1))).found
            return inner.group(), inner.end()
        ansi = None if in_quotes else ANSI_QUOTED.match(text, i)
        if ansi:
            return ansi.group(1), ansi.end()
        return text[i], i + 1

    def heredocs(self, i, inside):
        """Step over the bodies that start at this line, and give each to its command."""
        waiting, self.waiting = self.waiting, []
        for heredoc, command in waiting:
            tag = re.sub(r"""['"\\]""", '', heredoc.group(2))
            if self.last.get(tag.strip(), -1) < i:
                continue
            line = r'^%s%s(?=\n|\Z%s)' % (r'\t*' if heredoc.group(1) else '', re.escape(tag), r'|[ \t]*\)' if inside else '')
            end = re.compile(line, re.M).search(self.text, i)
            if not end:
                continue
            command.stdin.append(self.text[i:end.start()])
            if tag == heredoc.group(2):
                self.substitutions(i, end.start())
            i = end.end()
        return i

    def substitutions(self, i, end):
        """The shell runs these in the body of a heredoc whose tag has no quotes."""
        while True:
            at = re.compile(r'\\.|`|\$\(', re.S).search(self.text, i, end)
            if not at:
                return
            i = at.end() if at.group()[0] == '\\' else self.special(at.start(), True)[1]


def commands(text):
    try:
        return Reader(text).found
    except (Unclosed, RecursionError):
        found = []
        for part in re.split(r'&&|\|\||[;|&()`\n]', text):
            found.append(Command())
            found[-1].argv = part.split()
        return found


def strip_prefix(argv):
    """Drop what stands before the program: FOO=x, `then`, `sudo -u bob`."""
    i, wrapped = 0, False
    while i < len(argv):
        name = argv[i].rsplit('/', 1)[-1]
        if name in RUNNERS and '--' in argv[i:]:
            i = argv.index('--', i)
        elif name in WRAPPERS:
            wrapped = True
        elif not (name in KEYWORDS or re.match(r'\w+(?:\[[^]]*\])?\+?=|\d*[<>]|&>', argv[i])
                  or i and re.fullmatch(r'[\d&]*[<>]+', argv[i - 1]) or wrapped and re.match(r'-|\.?\d', argv[i])
                  or wrapped and argv[i - 1].startswith('-') and name not in PROGRAMS):
            break
        i += 1
    return argv[i:]


def without_options(argv, with_arg):
    """The words that aren't options or the value of one."""
    words, skip = [], False
    for word in argv:
        if skip:
            skip = False
        elif word.startswith('-'):
            skip = word in with_arg
        else:
            words.append(word)
    return words


def without_redirects(argv):
    """The words without `>log`, `2>&1` and `> log`."""
    words, target = [], False
    for word in argv:
        said = re.split(r'^[\d&]*[<>]|[<>]', word)[0]
        if said and not target:
            words.append(said)
        target = word[-1:] in ('<', '>')
    return words


def git_subcommand(argv):
    i = 1
    while i < len(argv) and argv[i].startswith('-'):
        i += 2 if argv[i] in GIT_GLOBAL_WITH_ARG else 1
    return argv[i:]


def forces(rest):
    """Whether these arguments of git push replace what is on the remote."""
    if any(a == '--dry-run' or re.fullmatch(r'-[46dfquv]*n[46dfnquv]*', a) for a in rest):
        return False
    return (any(a.startswith('--forc') and not a.startswith('--force-i') or a == '--mirror'
                or re.fullmatch(r'-[46dquv]*f[46dfquv]*(?:o.*)?', a) for a in rest)
            or any(w.startswith('+') for w in without_options(rest, PUSH_WITH_ARG)))


def api_owner(argv, routes):
    """Who owns a call of GitHub's API, by gh or curl."""
    text = ' '.join(argv)
    method = re.search(r'(?:^| )(?:-[a-zA-Z]*X|--method|--request)[ =]?(\w+)', text)
    method = method.group(1).upper() if method else ''
    for route in (r.split('?')[0].rstrip('/') for r in routes):
        if (method == 'PUT' and 'pulls/' in route and route.endswith('/merge') or 'repos/' in route and route.endswith('/merges')
                or route.endswith('graphql') and MERGE_QUERY.search(text)):
            return MERGE
        if (method == 'PATCH' and '/git/refs/' in route or route.endswith('graphql') and 'updateRef' in text) and re.search(r'\bforce\W+true\b', text):
            return FORCE
    return None


def gh_owner(command):
    argv = command.argv
    words = without_options(argv[1:], {'-R', '--repo'})
    if words[:2] in (['pr', 'create'], ['pr', 'new']):
        return PR
    if words[:2] == ['pr', 'merge'] and not {'--help', '-h', '--disable-auto'} & set(argv):
        return MERGE
    if words[:2] == ['pr', 'update-branch'] and '--rebase' in argv or words[:2] == ['repo', 'sync'] and '--force' in argv:
        return FORCE
    if words[:1] != ['api']:
        return None
    return api_owner(argv + command.stdin, without_options(argv[1:], API_WITH_ARG)[1:2])


def git_owner(argv):
    sub = git_subcommand(argv)
    if not sub:
        return None
    cmd, rest = sub[0], without_redirects(sub[1:])
    if cmd == 'push' and forces(rest):
        return FORCE
    if (cmd == 'checkout' and any(a in ('-b', '-B') for a in rest)
            or cmd == 'switch' and any(a in ('-c', '-C', '--create', '--force-create') for a in rest)
            or cmd == 'worktree' and rest[:1] == ['add']
            or cmd == 'branch' and rest and not rest[0].startswith('-')):
        return BRANCH
    return None


def scripts_of(command):
    """What a shell is told to run: the text after -c, or its stdin. A script file is not read."""
    skip = False
    for i, word in enumerate(command.argv[1:], 2):
        if skip or re.match(r'[\d&]*[<>]', word):
            skip = not skip and word[-1:] in ('<', '>')
        elif re.fullmatch(r'-[a-z]*c[a-z]*', word):
            return command.argv[i:i + 1]
        elif word in ('-', '-s', '/dev/stdin'):
            break
        elif word[:1] not in ('-', '+'):
            return []
        else:
            skip = bool(re.fullmatch(r'[-+][a-zA-Z]*[oO]|--rcfile|--init-file', word))
    return command.stdin


def owners(text, depth=0):
    found = set()
    for command in commands(text):
        argv = command.argv = strip_prefix(command.argv)
        if not argv:
            continue
        name, inner = argv[0].rsplit('/', 1)[-1], []
        if name == 'gh':
            found.add(gh_owner(command))
        elif name == 'git':
            found.add(git_owner(argv))
        elif name == 'curl':
            found.add(api_owner(argv + command.stdin, argv[1:]))
        elif name == 'eval':
            inner = [' '.join(argv[1:])]
        elif name in SHELLS:
            inner = scripts_of(command)
        if depth < 3:
            for script in inner:
                found |= owners(script, depth + 1)
    return found - {None}


def shell_text(tool_input):
    command = tool_input.get('command') if isinstance(tool_input, dict) else None
    if isinstance(command, list):
        return shlex.join(map(str, command))
    return command if isinstance(command, str) else ''


def merges(tool):
    """Whether a tool of an MCP server merges a PR, by its name."""
    return bool(MERGE_TOOL.match(re.sub('[_-]', '', str(tool).rsplit('__', 1)[-1]).lower()))


def main():
    try:
        event = json.load(sys.stdin)
    except ValueError:
        return 0
    if not isinstance(event, dict):
        return 0
    found = owners(shell_text(event.get('tool_input')))
    if merges(event.get('tool_name')):
        found.add(MERGE)
    if not found:
        return 0
    deny = '--deny' in sys.argv[1:]
    last = ('If the user wants exactly this, give them the command to run by hand.' if deny
            else 'Go on only if the user asked for exactly this.')
    json.dump({'hookSpecificOutput': {
        'hookEventName': 'PreToolUse',
        'permissionDecision': 'deny' if deny else 'ask',
        'permissionDecisionReason': ' '.join('%s. %s.' % owner for owner in sorted(found)) + ' ' + last,
    }}, sys.stdout)
    return 0


if __name__ == '__main__':
    sys.exit(main())
