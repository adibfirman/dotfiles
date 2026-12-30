# SOURCES (forge default)

Agents run in bypass mode: every tool, shell command, and MCP server they have
runs, except what is denied. The role prompt says what each agent should use.
forge denies, for each agent:

1. the deny floor (`deny-floor.json`);
2. the repo's own scripts whose names reach outside (deploy, prod, publish,
   migrate, ...): package.json scripts, `script/` and `scripts/` files, and
   Makefile targets;
3. the `- deny:` entries below, then those of `<main>/.forge/SOURCES.md`.

Format:

- `## <sections>`: role names (`questions`, `fact`, `explore`, `model`, `laws`, `proof`,
  `plan`, `code`, `review`, `commit`), or `all` (every agent). Text in parentheses is a comment.
- `- deny: a, b`: a command prefix (`kubectl delete` denies
  `kubectl delete pod x`), a tool rule (`WebFetch`, `Edit(path)`,
  `mcp__server`), or a claude.ai connector by name (`claude.ai Sentry`).
- `- !deny: a` removes `a` that an earlier layer added.
- `- read: path`, `- write: path`: folders outside the worktree, passed as
  `--add-dir`.

## all (one shared worktree: never switch its branch or stash other agents' work)
- deny: git checkout, git switch, git stash

## all (only the publish node of the program edits a PR: no agent pushes, opens, or edits one)
- deny: gh pr edit

## questions, fact, explore, model, laws, proof, plan, code, review (only the commit role commits: the others never add, commit, or merge)
- deny: git add, git commit, git mv, git rm, git merge, git cherry-pick, git revert, git reset, git tag

## commit (the commit role adds and commits, and nothing more)
- deny: git merge, git cherry-pick, git revert, git reset, git tag

## all (the decision vault is on another machine: an agent reads a note there with hc file read, and nothing more)
- deny: hc file write, hc file edit, hc exec
