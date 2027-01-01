#!/usr/bin/env bash
# Tells an agent if the vault on the homelab can be read: "HOMELAB: ready" or "HOMELAB: down".
# It is a SessionStart hook for Claude Code and Antigravity CLI. Any other harness runs it as a normal command:
#   bash ~/.agents/hooks/homelab-state.sh </dev/null
# It reads a real file, because a connected machine can still have no vault.
# In forge mode it says nothing: forge checks the homelab itself.

input=""
[ -t 0 ] || input=$(cat)
is_agy=$(printf '%s' "$input" | jq -r 'if has("hookEventName") or has("conversationId") then "1" else "" end' 2>/dev/null)

if [ -n "${FORGE_NODE:-}" ]; then
  [ "$is_agy" = "1" ] && printf '{}\n'
  exit 0
fi

hc_bin=$(command -v hc || printf '%s' "$HOME/.local/bin/hc")
# perl sets the time limit, because macOS has no timeout command.
first=$(perl -e 'alarm shift; exec @ARGV' 5 "$hc_bin" file read --on homelab vault/agents/skills/upstream.json --limit 1 2>/dev/null)
if [ -n "$first" ]; then
  msg="HOMELAB: ready"
else
  msg="HOMELAB: down. The vault cannot be read. Follow \"Start of a session\" in ~/.agents/AGENTS.md: tell the user first, and ask what to do."
fi

if [ "$is_agy" = "1" ]; then
  jq -n --arg msg "$msg" '{injectSteps: [{systemMessage: {systemMessage: $msg}}]}'
  exit 0
fi
printf '%s\n' "$msg"
