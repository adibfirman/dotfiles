#!/bin/sh
# bash-guard: a PreToolUse hook for Claude Code (Bash) and Antigravity CLI (run_command).
# It only denies a command. It never rewrites one, so it runs next to the RTK rewrite hook.
# A deny wins over an allow.
# It denies:
#   - a dev-server start, because a dev server never exits and the user's rules ban it;
#   - a tool run from node_modules/.bin by path, because that skips the forge queue shims.

command -v jq >/dev/null 2>&1 || exit 0
input=$(cat)
agy_cmd=$(printf '%s' "$input" | jq -r '.toolCall.args.CommandLine // empty' 2>/dev/null) || exit 0
if [ -n "$agy_cmd" ]; then
  format=agy
  cmd=$agy_cmd
else
  format=claude
  cmd=$(printf '%s' "$input" | jq -r '.tool_input.command // empty' 2>/dev/null) || exit 0
fi
[ -n "$cmd" ] || exit 0

deny() {
  if [ "$format" = "agy" ]; then
    jq -n --arg reason "$1" '{decision: "deny", reason: $reason}'
  else
    jq -n --arg reason "$1" '{hookSpecificOutput: {hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: $reason}}'
  fi
  exit 0
}

start='(^|[;&|(]|[[:space:]])'
end='([[:space:]]|[;&|)]|$)'
dev_reason="Dev servers are banned. Ask the user to start one."

if printf '%s\n' "$cmd" | grep -Eq "${start}(pnpm|npm|yarn|bun|pm)( run)? (dev|start|serve|preview|storybook)(:[^[:space:]]*)?${end}"; then
  deny "$dev_reason"
fi
if printf '%s\n' "$cmd" | grep -Eq "${start}((next|nuxt|astro|wrangler|remix) dev|next start|vite (dev|serve|preview)|expo start|react-native start)${end}"; then
  deny "$dev_reason"
fi
if printf '%s\n' "$cmd" | grep -Eq '(^|[;&|(])[[:space:]]*(\./)?node_modules/\.bin/'; then
  deny "Do not run a tool from node_modules/.bin by path. Run it as a package script (pm test, pm run <script>) or as pm exec <tool>, so it waits in the forge queue."
fi
exit 0
