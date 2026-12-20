#!/usr/bin/env bash
# SessionStart hook: list repo-root context files for Claude Code and Antigravity CLI.
# - Claude Code runs with --setting-sources user, so it skips CLAUDE.md, AGENTS.md, CLAUDE.local.md.
# - Antigravity CLI auto-loads GEMINI.md and AGENTS.md, so it only needs CLAUDE.md and CLAUDE.local.md.
# Print paths only: hook output is capped at 10,000 characters.

input=$(cat)
is_agy=$(printf '%s' "$input" | jq -r 'if has("hookEventName") or has("conversationId") then "1" else "" end' 2>/dev/null)
cwd=$(printf '%s' "$input" | jq -r '.cwd // empty' 2>/dev/null)
[ -n "$cwd" ] || cwd=$PWD
root=$(git -C "$cwd" rev-parse --show-toplevel 2>/dev/null) || root=$cwd

if [ "$is_agy" = "1" ]; then
  files=(CLAUDE.md CLAUDE.local.md)
else
  files=(CLAUDE.md AGENTS.md CLAUDE.local.md)
fi

found=""
for f in "${files[@]}"; do
  [ -f "$root/$f" ] || continue
  found="${found}- $root/$f ($(wc -l < "$root/$f" | tr -d ' ') lines)
"
done

if [ "$is_agy" = "1" ]; then
  if [ -z "$found" ]; then
    printf '{}\n'
    exit 0
  fi
  msg="Repo context files at the repo root (not auto-loaded, see 'Repo context files' in ~/.claude/instructions/repo-context.md):
${found}"
  jq -n --arg msg "$msg" '{injectSteps: [{systemMessage: {systemMessage: $msg}}]}'
  exit 0
fi

[ -n "$found" ] || exit 0

echo "Repo context files at the repo root (not auto-loaded, see 'Repo context files' in ~/.claude/instructions/repo-context.md):"
printf '%s' "$found"
