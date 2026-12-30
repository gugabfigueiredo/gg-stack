# WHY: each agent names its session differently; skills read only AGENT_*, so a new agent is one block here.
if [ -n "${CLAUDE_CODE_SESSION_ID:-}" ]; then
	export AGENT_NAME=claude AGENT_SESSION_ID="$CLAUDE_CODE_SESSION_ID"
	export AGENT_PROJECTS_DIR="${AGENT_PROJECTS_DIR:-$HOME/.claude/projects}"
elif [ -n "${CODEX_THREAD_ID:-}" ]; then
	export AGENT_NAME=codex AGENT_SESSION_ID="$CODEX_THREAD_ID"
fi
export AGENT_STATE_DIR="${AGENT_STATE_DIR:-$HOME/.agents/state}"
export GG_STACK_DIR="${GG_STACK_DIR:-$HOME/.local/share/gg-stack/current}"
case ":$PATH:" in *":$HOME/.agents/bin:"*) ;; *) export PATH="$HOME/.agents/bin:$PATH" ;; esac
