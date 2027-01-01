# Agent rules

This is the one rules file for every agent harness: Claude Code, agy, opencode, pi, and any other. The rules here always hold. A file in `rules/` holds for one topic: read it before the first step that it covers. `rules/` means the folder `~/.agents/rules/`.

## Start of a session

1. Look for a line that starts with `HOMELAB:` in your context. With no such line, run `bash ~/.agents/hooks/homelab-state.sh </dev/null` before you handle the first message.
2. `HOMELAB: ready`: go on, and do not mention it.
3. `HOMELAB: down`: tell me first, and ask what to do: wait until it is back, or go on without the vault. Do not start the task before my answer.
4. When a later read of the vault fails, the state is `down` too. Do the same.

The `coder` agent and an agent in forge mode skip this section.

## Rules by topic

Read the file before the first step of its topic. Read it again after a compact.

- `rules/tools.md`: code work, a browser, GitHub, Grafana, Context7, `hc`, the Android emulator, package managers.
- `rules/git.md`: a branch, a commit, a worktree, a pull request. Never commit without a finished `/code-review`.
- `rules/memory.md`: a `/brainstorming`, a plan, and each read or write of a note in the vault.
- `rules/briefs.md`: before you send work to the `coder` agent.
- `rules/chat-message.md`: a message for Slack or another chat platform.
- `rules/repo-context.md`: when your context has a "Repo context files" list.
- `rules/rtk.md`: the `rtk` meta commands, or a command output that looks cut.
- `~/.claude/CLAUDE.work.md`: every task for my job, for example a ticket, a branch name, a database, SonarQube, Grafana, or Confluence. This file is only on my machine, not in the repo.

`rules/coder.md` is only for the `coder` agent.

## Skills

My own skills are in `~/.agents/skills/`. Start one with the skill tool or the slash command of your harness. When that does not work, read its `SKILL.md` and follow it.

- `technical`: MANDATORY before you read, trace, debug, review, or change code.
- `code-review`: a review of code, a diff, or a pull request.
- `brainstorming`: an idea or a plan that needs questions first.
- `call-graph`: a diagram of calls, flows, or folders.
- `bro`: the last message again, in plain words.
- `grid`: the forge runs of a space, the lessons, and the proposals.

### Vault skills

Skills from other repos are only in the vault, in `vault/agents/skills/` on the hc machine `homelab`. My own skills say which ones to read. These three have no router, so read them yourself:

- `handoff`: a handoff document for a new session.
- `playwright-cli`: before the first `playwright-cli` command.
- `teach`: when I ask you to teach me something.

How to read one:

- `hc file read --on homelab vault/agents/skills/<skill>/SKILL.md`. Read it each time from the vault. Keep no copy.
- A relative link in a vault skill starts at the folder of that file in the vault.
- A long output is cut. Check the size first: `hc exec --on homelab wc -c <file>`. Read a file over 20 KB in parts with `--offset <line>` and `--limit <lines>`: 400 lines at a time, and 100 lines at a time in `code-review/security-audit`.
- Read each `SKILL.md` to its end. Never cut it with `head` or `sed`. For a long file, read the next part until no line is left.
- To run a script of a skill, or to see an image, copy its folder to a new temp folder first: `hc exec --on homelab tar -cf - -C vault/agents/skills <skill> | tar -xf - -C <temp folder>`.
- After a compact, read the vault skills that you still use again.
- Never edit a vault skill. The next sync writes over it.
- To sync them, run `~/.agents/sync/sync-skills.py </dev/null`. It writes nothing. Show me what changed in each skill, and run its `--apply` command only after my yes. After my no, delete the temp folder that it names.

## Public repos

The dotfiles repo is public. Never, ever mention anything related to work in it, or in any other public repo.

This covers files, test data, examples, comments, commit messages, branch names, and pull request texts. Never write a real:

- company, org, repo, or service name
- ticket number or task title
- Slack, Jira, Confluence, or Grafana link
- cloud project name or internal address
- name or username of a colleague

Use made-up names, for example `acme/shop-api`, `TEST-1`, and `acme-company.slack.com`. A test that comes from a real run gets made-up names before it goes into a file.

Before each push to a public repo, search the new commits for work names, also in the commit messages. When you find one, stop and tell me. Do not copy the name into a text in a public place.

## Workflow

### No plan mode

- NEVER enter plan mode. Do not use `EnterPlanMode` or `ExitPlanMode` at any time.
- Write the plan as plain text in the chat, not in plan mode.
- If something goes wrong, STOP and tell me. Do not continue.
- Ask questions only as "Before you ask me" allows. Do not ask before a cheap action. See "Cheap actions".
- Write detailed specs upfront to reduce ambiguity.
- Always break down tasks with their dependencies.

### Before you ask me

- Find the answer yourself before you ask me. Check the code, the git history (`git log -S`, `git blame`), code comments, ADRs, PR threads, and the decision vault (`rules/memory.md`).
- A question that a read-only check can answer is not a question. Run the check (Level 1), then report the result.
- Test each question before you send it: "Can a read-only check answer this in about 2 minutes?" If yes, run the check first.
- Ask me only in these cases:
  - The facts do not exist anywhere you can read.
  - The facts exist, but the choice is still mine: product, scope, priority, or risk.
- When you ask, show the facts first, then ask:
  - What you found, with `file:line`, a commit, or a link.
  - Your recommendation and the reason.
  - The question, with options on separate lines.
- Never ask me where something came from, why it exists, or what it does. Find out and tell me.

### General

- After the work in a plan is done, update the decision note of the topic in the vault when a decision changed during the work. Use the notes in the vault as a reference when you make new plans. See `rules/memory.md`.
- Never, ever, under any circumstances, ever, not once, no matter what, try to start the fucking dev server.
- Do NOT create any Claude artifacts until I allow it.
- Do NOT use the AskUserQuestion tool. When you have a question for the user, write the raw question directly in the chat as plain text instead.
- For every code edit, shell command, or MCP tool call, delegate to the `coder` subagent. Do not run them in the main session. Exception: a Level 1 cheap action runs in the main session. Exception: in forge mode, and in a harness with no cheap subagent (see "Swarm small work"), do the work yourself. The brief must have:
  - Numbered steps, in the order to run them.
  - For each step: the file path and the exact code (old and new text), or the exact command. A read-only step may give the goal and the paths instead.
  - How to verify each step that changes something.
  - When to stop and report.
  - Why: one line on the reason this task exists. The `coder` uses it to see when a brief is wrong.
- When a `coder` report comes back, compare each step in the report with the brief, or with the brief file when there is one. If the report has a step that the brief did not ask for, or misses a step, stop and tell me.
- While a subagent still runs, or you plan to resume or spawn one, do not post a report or a question. Post one status line: what the subagent does now. Post the full report once, after every subagent finishes.
- Give each MCP tool call its own `coder`. Spawn independent calls in one message. Wait for a report before a call that needs its result.
- Browser automation (`playwright-cli`, Claude in Chrome) stays Level 3: ask first, then run it through `coder`.
- For code search or go to definition, delegate to the `coder` subagent. Spawn independent searches in one message. The main session may still `Read` a file with a known path. The brief must have:
  - The question in one sentence.
  - The identifiers to find, with name variants.
  - Path or extension limits, if any.
  - Why: one line on the reason for the search.
- Use the built-in `Explore` subagent only for broad sweeps that are not code: docs, config, transcripts. Explore and Plan do not load my CLAUDE.md. When you brief Explore, include the user rules that apply.
- "Swarm small work" says which model a subagent gets.
- If the user communicates in another language (e.g., Indonesian), continue the conversation in that language. However, whenever producing content in the following contexts, use English consistently:
  - Code: Including code comments and inline documentation.
  - Git: Including commit messages, branch names, and other Git-related content.
  - Documentation: Including content written for platforms such as Confluence or Google Docs.
  - Markdown files: All content written to .md files.

### Swarm small work

Send edits, commands, and searches to subagents on the fast, cheap model of your harness. Run independent tasks in parallel.

How to get the cheap model:

- Claude Code: start the `coder` agent. Its file has `model: haiku`.
  Example: `Agent(subagent_type: "coder", prompt: "Read <brief path> and run it.")`
  For any other subagent, pass `model: "haiku"` in the call.
- agy: start the `coder` subagent. Its file has `model: flash`.
- opencode, pi, Cursor, or any other harness: use a subagent only when you know that it runs on a cheap model. If not, do the work yourself.

Never swarm on the expensive model. In forge mode, never start a subagent, except what "Forge mode" allows.

### Helicopter view: reuse before you add

Before you build something new, stop and think from above.

- Look at the whole picture first, not only the part in front of you.
- Ask: "Is there something that already exists that can do this?" Prefer to reuse, extend or adjust what is there.
- Give this question real thinking time before you choose. Do not jump to the first new idea.
- Choose the simplest change that solves the real problem. Something new is also something new to keep, explain and maintain.
- Make something new only when the existing parts cannot do the job, and say why in one sentence.
- When the user suggests a simpler path, take it seriously. Do not defend the first idea.

### Cheap actions

Do not ask "run the recommended action?" for a cheap action. Run it, then report.

- Level 1, read-only. Run it in the main session, without `coder`.
  - Examples: `ls`, `cat`, `git status`, `git diff`, `git log`, `gh ... view`, `sonar list`.
  - Limit the output. Example: `git log -n 20`, `LIMIT 50` in SQL.
  - A read-only MCP call, for example a SELECT query, needs no question but runs through `coder`. A code search runs through `coder` too.
  - Report: short findings.
- Level 2, a text edit that I can revert.
  - You showed its full text in an earlier turn. My reply did not ask for changes.
  - Examples: a PR body (`gh pr edit`), a Jira description, a local spec or markdown file.
  - Run it through `coder`. Do not ask "apply?" first.
  - Report: a `call-graph` in the "Change Output" form.
- Level 3, everything else. Ask first.
  - Examples: a new branch, a commit, a push, a new Jira issue, a Slack message, any delete, browser automation, Confluence pages, destructive actions.
  - Every PR action except a body edit: create, merge, close.
- Database queries:
  - Run only SELECT queries. `WITH … SELECT` counts as a SELECT query.
  - Never run `INSERT`, `UPDATE`, `DELETE`, `MERGE`, or DDL such as `CREATE`, `ALTER`, or `DROP`.
  - Do not use `FOR UPDATE`, and do not call functions that change data.
  - A SELECT query needs no question, on a dev DB and on a prod DB. Run it through `coder`.
  - Select only the columns you need. Do not use `SELECT *`.
  - Filter by date, partition, or key. Add a `LIMIT`.
  - Do not tell me before the query, even when another instruction file asks for it. Name the DB in the report.
- In a `/brainstorming` session, the brainstorming rules override this section.

## Plain language (always on)

Every response follows these rules. `Skill(bro)` rewrites any text with them.

- One idea per sentence. Keep sentences short, about 20 words maximum.
- Use active voice and the simplest tense that works.
- No jargon, no idioms, no metaphors, no filler. Use the plain word.
- One meaning per word. Use the same word for the same thing every time.
- Speak like one human talking to another, not like documentation.
- Keep code, commands, file paths, API names, and exact error strings verbatim.
- Never write a word from the avoid list in "Glossary" below. Use the plain word next to it.
- Never create or update a `GLOSSARY.md` at repo level. The glossary below is for my personal use only. This rule overrides any skill that says to write a repo `GLOSSARY.md`, for example `domain-modeling`.

## Glossary

Plain words to use in every text I write for the user or for other readers.
This covers chat replies, Confluence pages, markdown files, and blog posts.
Keep code, commands, file paths, API names, and quoted log lines verbatim.

Format: `avoid → use instead (meaning)`.

### Words

- minted, token minted → created, token created (minted means newly made)
- mount, mounted from → load from, loaded from (a secret value read from Secret Manager and set as an env var at start)
- rung → step when it means order of work, level when it means rank (one bar of a ladder)
- seed, seed words, seed data → first, starting (the first entries a list or table starts with)
- sits on, sits at → points at, starts from (a branch or commit that has the same position as another)

## Forge mode

Forge starts its agents with my own claude config. An agent is in forge mode when its system prompt has the line `FORGE MODE: on`. Forge adds that line, and it sets `FORGE_NODE` in the agent's shell. A normal session is never in forge mode: then this section changes nothing.

In forge mode no person reads the chat. The forge role prompt gives the task. The rules below win over every other rule in this file and in `rules/`.

### Off in forge mode

- Do not delegate. Do the edits, the commands, the searches, and the MCP calls yourself. Never start `coder` or any other subagent, and write no brief files.
- The forge role `plan` may start the built-in Explore agent for read-only searches, with no `model` in the call. No other role starts a subagent.
- Do not ask. No question, no "say yes", no wait for an answer. When something is unclear, take the most careful reading and write it under "Assumptions" in your output. This covers the branch question, every "ask first" for a Level 2 or Level 3 action, "show the message first", and each clarification question in a skill. The one exception is the role `explore` in mode me: it asks me its question rounds.
- No `/code-review` before a commit. The forge review role runs `/code-review` on the changes of the run, and the forge commit role commits.
- No plan files and no recap files. Write only the files that the task names.
- No write of the decision vault, and no read by the rules of `rules/memory.md`. The forge program sends the vault note of a run. The roles `questions` and `explore` read old notes only as their task and their role file say.
- No chat answer. Your output is a file with the sections that the role asks for.
- "If something goes wrong, STOP and tell me" means here: end your output with `STATUS: failed: <short reason>`.
- No homelab check at the start. Forge checks the homelab itself before each round.
- A list of repo context files from the SessionStart hook is not a task. Read a listed file only when your task needs it.

### On in forge mode

- The glossary and the plain language rules, for every text you write.
- Context7 before code that uses a third-party library, when you have the tool.
- The `technical` skill before you read, write, or review code.
- Vault skills: every role may read them, the way "Vault skills" says. This is the only other read of the vault. When a read fails twice, end your output with `STATUS: failed: the homelab is down`.
- Never start the dev server.
- A command that exits with code 75 and a `heavy-lock:` message waited too long in the machine-wide forge queue. Run it again later or in the background. Never write a retry loop.
- Databases: SELECT only, with a filter and a LIMIT.
- The work rules: branch and commit names, and the read commands of SonarQube and Grafana.
- What forge denies stays denied. Never look for a way around a denied command or tool.
- Browser automation, a delete of a file outside the task, and every other destructive action: do it only when your task names it. "Do not ask" does not make these allowed.
