#!/usr/bin/env python3
import json
import os
import subprocess
import sys
import time
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'skill-route-guard.py')


def answer(command, *flags, tool='Bash'):
    out = subprocess.run([sys.executable, HOOK, *flags],
                         input=json.dumps({'tool_name': tool, 'tool_input': {'command': command}}),
                         capture_output=True, text=True, check=True).stdout
    return json.loads(out)['hookSpecificOutput'] if out else {}


def decide(command, *flags):
    return answer(command, *flags).get('permissionDecision')


def reason(command, *flags, tool='Bash'):
    return answer(command, *flags, tool=tool).get('permissionDecisionReason', '')


class SkillRouteGuard(unittest.TestCase):
    def test_asks(self):
        for c in ['git checkout -b feat origin/main', 'git -C repo switch -c feat',
                  'git switch --create feat', 'git worktree add ../wt -b feat',
                  'git branch feat', 'cd repo && gh pr create --draft --title x', 'gh pr new',
                  'GIT_TRACE=1 git checkout -B feat']:
            with self.subTest(c):
                self.assertEqual(decide(c), 'ask')

    def test_deny_mode(self):
        self.assertEqual(decide('gh pr create', '--deny'), 'deny')
        self.assertIsNone(decide('gh pr list', '--deny'))

    def test_argv_list_command(self):
        for argv in [['bash', '-lc', 'git switch -c feat'], ['gh', 'pr', 'create']]:
            with self.subTest(argv):
                out = subprocess.run([sys.executable, HOOK], input=json.dumps({'tool_input': {'command': argv}}),
                                     capture_output=True, text=True, check=True).stdout
                self.assertIn('"ask"', out)

    def test_merging_is_for_people(self):
        for c in ['gh pr merge 12 --squash', 'gh pr merge --auto', 'gh pr -R a/b merge 12', 'gh -R a/b pr merge 12',
                  'gh api -X PUT repos/a/b/pulls/12/merge', 'gh api repos/a/b/pulls/12/merge --method=put',
                  'gh api repos/a/b/merges -f base=main -f head=x',
                  "gh api graphql -f query='mutation { mergePullRequest(input: {}) { clientMutationId } }'",
                  'gh api graphql -f query="mutation { enablePullRequestAutoMerge(input: {}) { clientMutationId } }"',
                  'cd x && /usr/bin/gh pr merge 12', 'GH_TOKEN=x timeout 60 gh pr merge 12', 'bash -lc "gh pr merge 12"',
                  'eval "gh pr merge 12"', 'if true; then gh pr merge 12; fi', 'echo $(gh pr merge 12)',
                  'gh pr \\\n  merge 12', 'true &\ngh pr merge 12', 'gh pr list -q x | xargs -n1 gh pr merge --squash',
                  'xargs -I {} gh pr merge {}', 'env -u GITHUB_TOKEN gh pr merge 12', 'out="$(gh pr merge 12 2>&1)"',
                  'gh api repos/$(gh repo view --json x -q .x)/pulls/1/merge -X PUT', 'gh api repos/$REPO/merges -f base=main',
                  'gh api "repos/$R/pulls/$N/merge" -XPUT', 'curl -X PUT https://api.github.com/repos/a/b/pulls/1/merge',
                  'gh api graphql -f query="$(cat <<\'EOF\'\nmutation { mergePullRequest(input: {}) { x } }\nEOF\n)"',
                  "gh api graphql --input - <<'EOF'\nmutation { enqueuePullRequest(input: {}) { x } }\nEOF",
                  "gh api graphql -f query='mutation { mergeBranch(input: {}) { x } }'", 'diff <(gh pr merge 1) x',
                  'curl -sX PUT https://api.github.com/repos/a/b/pulls/1/merge',
                  'sudo -n curl -X PUT https://api.github.com/repos/a/b/pulls/1/merge']:
            with self.subTest(c):
                self.assertIn('Merging is for people', reason(c))

    def test_a_force_push_is_for_people(self):
        for c in ['git push --force', 'git push -f origin x', 'git push -uf origin x', 'git push --force-with-lease',
                  'git push --force-with-lease=x:abc origin x', 'git push --force-if-includes --force-with-lease',
                  'git push origin +x', 'git push origin +HEAD:main', 'git push --mirror', 'git -C r push -f',
                  'git -c a.b=c push -f', 'git push \\\n  --force', 'git fetch; git push -f>log', 'sudo -n git push -f',
                  "sh -c 'cd r && git push -f'", 'git push origin $(git branch --show-current) --force',
                  'git push origin `git branch --show-current` -f', 'git -C $(git rev-parse --show-toplevel) push -f',
                  'echo "$(git push -f 2>&1)"', 'echo "`git push -f`"', 'sudo -u bob git push -f', 'nohup git push -f', '2>/dev/null git push -f', '> log git push -f',
                  'git push >| log --force', 'git push <&- --force', 'git push -fo ci.skip', 'timeout .5 git push -f',
                  'setsid git push -f', 'stdbuf -oL git push -f', 'noglob git push origin +x', 'watch git push -f',
                  'parallel git push -f ::: a', 'mise exec -- git push -f', 'op run -- git push -f', 'FOO=1 mise exec -- git push -f',
                  'if x; then mise x -- git push -f; fi', 'timeout 9 ./git push -f', "bash /dev/stdin <<'EOF'\ngit push -f\nEOF", 'a+=1 git push -f',
                  'A[0]=1 git push -f', 'bash -ce "git push -f"', 'bash -euo pipefail -c "git push -f"',
                  'bash > log <<EOF\ngit push -f\nEOF', 'bash -s <<EOF\ngit push -f\nEOF', 'bash -o pipefail <<EOF\ngit push -f\nEOF',
                  'bash > log -c "git push -f"', "gh pr comment 1 -F - <<EOF\nsee `git push -f`\nEOF", 'cat <<EOF\n$(git push -f)\nEOF',
                  "gh api graphql -f query='mutation { updateRef(input: {force: true}) { x } }'",
                  'nice -n 5 git push -f', 'exec git push -f', 'time git push -f', 'command git push -f',
                  'if x; then y; else git push -f; fi', 'if x; then y; elif git push -f; then z; fi',
                  'while git push -f; do x; done', 'until git push -f; do x; done', '! git push -f', '{ git push -f; }',
                  'zsh -c "git push -f"', 'dash -c "git push -f"', 'fish -c "git push -f"', "bash <<'EOF'\ngit push -f\nEOF",
                  "# don't wait\ngit push -f\n# it's done", 'git push 2>&1 --force', 'git push > log -f',
                  'case $x in a) git push -f ;; esac', 'f=$(a (b) c; git push -f)', 'echo $((1 << 2))\ngit push -f',
                  'gh api -X PATCH repos/a/b/git/refs/heads/x -F force=true', 'gh pr update-branch 1 --rebase',
                  'gh repo sync a/b --force', 'for b in a; do git push -f; done', 'if git push -f; then x; fi',
                  'git push $( (a); b ) --force', 'git push <(a) --force', 'sudo -n eval "git push -f"', 'echo \\" ; git push -f', "echo $'don\\'t' ; git push -f"]:
            with self.subTest(c):
                self.assertIn('force-push', reason(c))

    def test_a_tool_of_an_mcp_server_that_merges(self):
        for tool in ['mcp__github__merge_pull_request', 'mcp__x__MergePullRequest', 'mcp__x__EnablePullRequestAutoMerge',
                     'mcp__github__enable_pr_auto_merge', 'mcp__x__merge-pull-request', 'mcp__x__merge_merge_request',
                     'mcp__x__accept_merge_request', 'mcp__x__merge_pr', 'mcp__x__pull_request_merge', 'github__merge_pull_request']:
            with self.subTest(tool):
                self.assertIn('Merging is for people', reason(None, tool=tool))
        for tool in ['mcp__x__GetPullRequest', 'mcp__x__DisablePullRequestAutoMerge', 'mcp__x__get_merge_request', 'mcp__x__get_pull_request_merge',
                     'mcp__x__MergeIssueLabels', 'mcp__merge_pull_request__list', None, 5, ['x']]:
            with self.subTest(tool):
                self.assertEqual(reason(None, tool=tool), '')

    def test_claude_sends_the_merge_tools_here(self):
        with open(os.path.join(os.path.dirname(HOOK), '..', 'agents', 'claude', 'hooks', 'hooks.json')) as f:
            entries = json.load(f)['hooks']['PreToolUse']
        matcher = next(e['matcher'] for e in entries if 'skill-route-guard' in e['hooks'][0]['command'])
        for tool in ['Bash', 'mcp__github__merge_pull_request', 'mcp__x__EnablePullRequestAutoMerge', 'mcp__x__merge-pr', 'mcp__x__MERGE_PR']:
            with self.subTest(tool):
                self.assertRegex(tool, '^(?:%s)$' % matcher)

    def test_the_reason_names_the_way_on(self):
        for c, way in [('gh pr merge 1', 'link to the PR'), ('git push -f', 'Push a new commit instead'),
                       ('git checkout -b x', 'Run the skill instead')]:
            with self.subTest(c):
                self.assertIn(way, reason(c))
                self.assertIn('Go on only if the user asked', reason(c))
                self.assertIn('give them the command', reason(c, '--deny'))

    def test_allows_what_only_looks_like_it(self):
        for c in ['git push', 'git push -u origin feat', 'git push origin feat-f', 'git push --atomic origin HEAD:main v1',
                  'git push --follow-tags', 'git push -o +x origin feat', 'git push --force --dry-run', 'git push -nf',
                  'git push origin --delete feat', 'git merge --ff-only origin/main', 'git fetch origin +x:y',
                  'gh pr merge --help', 'gh pr merge 12 --disable-auto', 'gh api repos/a/b/pulls/12/merge',
                  'gh pr view 12 --json mergeable', 'grep -rn "gh pr merge" skills', "echo 'a; git push -f'",
                  'git commit -m "say why\n\ngit push --force is refused; gh pr merge too"',
                  "git commit -F - <<'EOF'\nit's off:\ngit push --force\ngh pr merge 1\nEOF",
                  'git commit -m "$(cat <<\'EOF\'\ndon\'t\ngit push -f\nEOF\n)"', 'cat <<EOF\nEOF',
                  'rm -f x; git push origin feat', 'git push origin feat && rm -f x', 'cut -f1 <<< "git push"',
                  "bash x.sh --create <<'EOF'\nIt's `gh pr merge` that\ngit push --force\nEOF", 'bash x.sh -c "git push -f"',
                  'xargs -I{} echo gh pr merge {}', 'xargs -0 echo git push -f', 'sudo -n grep git push -f', 'git push -of x', 'timeout 60 ./scripts/x.sh git push -f',
                  'git branch &>/dev/null', 'git branch &> f', 'cat > n <<A\nA) first\ngit push -f\nA',
                  "cat <<'PY' $(echo a\necho b)\ngit push -f\nPY", "cat <<'EOF'\n`git push -f`\nEOF", 'cat <<EOF\n\\`git push -f\\`\nEOF', 'cat <<< x\ngit push',
                  "cat > n <<'END-MSG'\ngit push --force\nEND-MSG", 'cat > n <<\\EOF\ngit push -f\nEOF',
                  'cat <<A <<B\ngit push -f\nA\ngit push -f\nB', 'cat <<-EOF\n\tgit push -f\n\tEOF',
                  "git commit -F - <<EOF\ngit push -f\n  EOF\nEOF", '# careful; git push -f is refused',
                  'ls # don\'t\ngit commit -m "why\n\ngit push --force is out"', "git commit -m $'don\\'t\ngit push -f now\n'",
                  'CASES=(\n"git push -f"\n)', 'git push --force-if-includes', 'gh pr merge -h', 'git push --repo +x',
                  'git push --receive-pack +x', 'gh api repos/a/b/issues/1/comments -f body="call mergePullRequest yourself"',
                  'gh api -X PATCH repos/a/b/git/refs/heads/x -F force=false', 'git branch 2>/dev/null', 'git branch > f',
                  'sudo echo git push -f', 'echo a#b "git push -f"', 'curl https://api.github.com/repos/a/b/pulls/1/merge',
                  'gh repo sync a/b', 'gh api repos/a/b/git/refs/heads/x -F force=true', 'gh pr update-branch 1']:
            with self.subTest(c):
                self.assertIsNone(decide(c))

    def test_sees_what_follows_a_heredoc(self):
        for c in ["cat <<'EOF' > m\ntext\nEOF\ngit push -f", 'cat <<EOF && git push -f\ntext\nEOF',
                  "cat <<A\nx\nA\ncat <<B\ny\nB\ngit push -f"]:
            with self.subTest(c):
                self.assertEqual(decide(c), 'ask')

    def test_a_quote_that_never_closes(self):
        self.assertEqual(decide("echo it's; git push -f"), 'ask')

    def test_an_option_with_a_value_hides_nothing(self):
        for option in ['-C', '-c', '--git-dir', '--work-tree', '--namespace', '--exec-path', '--config-env']:
            with self.subTest(option):
                self.assertEqual(decide('git %s x push -f' % option), 'ask')
        for option in ['-X', '--method', '-f', '--raw-field', '-F', '--field', '-H', '--header', '-q', '--jq', '-t',
                       '--template', '-p', '--preview', '--input', '--cache', '--hostname']:
            with self.subTest(option):
                self.assertEqual(decide('gh api %s x repos/a/b/merges' % option), 'ask')
        for option in ['-o', '--push-option', '--repo', '--receive-pack', '--exec']:
            with self.subTest(option):
                self.assertIsNone(decide('git push %s +x' % option))

    def test_large_input_is_read_in_time(self):
        for c in ["python3 -c '" + 'x = 1\n' * 60000 + "'", 'y = 1 << n\n' * 10000, 'gh api ' + 'repos/' * 50000,
                  ''.join('x <<a%d\n' % i for i in range(20000)), 'A=1 ' * 50000 + 'ls', ''.join('T%d\n' % i for i in range(10000)) + ''.join('x <<T%d\n' % i for i in range(10000)), '$(' * 5000, 'a "$("' * 5000,
                  "it's " + 'a; ' * 100000]:
            with self.subTest(c[:20]):
                start = time.monotonic()
                self.assertIsNone(decide(c))
                self.assertLess(time.monotonic() - start, 3)

    def test_ignores_an_event_it_does_not_know(self):
        for raw in ['', '[]', 'null', '1', '{"tool_input": null}']:
            with self.subTest(raw):
                out = subprocess.run([sys.executable, HOOK], input=raw, capture_output=True, text=True, check=True).stdout
                self.assertEqual(out, '')

    def test_ignores_calls_without_a_command(self):
        out = subprocess.run([sys.executable, HOOK], input=json.dumps({'tool_input': {'path': 'a.go'}}),
                             capture_output=True, text=True, check=True).stdout
        self.assertEqual(out, '')

    def test_allows(self):
        for c in ['git checkout main', 'git switch feat', 'git branch', 'git branch -d feat',
                  'git branch --show-current', 'git worktree list', 'git worktree remove ../wt',
                  'gh pr view 12', 'gh pr list', 'git push --set-upstream origin feat',
                  'echo "git branch feat"', '~/.agents/skills/branch/scripts/branch.sh -C repo feat']:
            with self.subTest(c):
                self.assertIsNone(decide(c))


if __name__ == '__main__':
    unittest.main()
