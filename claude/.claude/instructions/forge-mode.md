# Forge mode

Forge starts its agents with my own claude config. An agent is in forge mode when its system prompt has the line `FORGE MODE: on`. Forge adds that line, and it sets `FORGE_NODE` in the agent's shell. A normal session is never in forge mode: then this file changes nothing.

In forge mode no person reads the chat. The forge role prompt gives the task. The rules below win over every other file here.

## Off in forge mode

- Do not delegate. Do the edits, the commands, the searches, and the MCP calls yourself. Never start `coder` or any other subagent, and write no brief files.
- The forge role `plan` may start the built-in Explore agent for read-only searches. No other role starts a subagent.
- Do not ask. No question, no "say yes", no wait for an answer. When something is unclear, take the most careful reading and write it under "Assumptions" in your output. This covers the branch question, every "ask first" for a Level 2 or Level 3 action, "show the message first", and each clarification question in a skill. The one exception is the role `explore` in mode me: it asks me its question rounds.
- No `/code-review` before a commit. The forge review role runs `/code-review` on the changes of the run, and the forge commit role commits.
- No plan files and no recap files. Write only the files that the task names.
- No write of the decision vault, and no read by the rules of `memory.md`. The forge program sends the vault note of a run. The roles `questions` and `explore` read old notes only as their task and their role file say.
- No ADHD response shape and no "next action" line. Your output is a file with the sections that the role asks for.
- "If something goes wrong, STOP and tell me" means here: end your output with `STATUS: failed: <short reason>`.
- A list of repo context files from the SessionStart hook is not a task. Read a listed file only when your task needs it.

## On in forge mode

- The glossary and the plain language rules, for every text you write.
- Context7 before code that uses a third-party library, when you have the tool.
- The `technical` skill before you read, write, or review code.
- Never start the dev server.
- A command that exits with code 75 and a `heavy-lock:` message waited too long in the machine-wide forge queue. Run it again later or in the background. Never write a retry loop.
- Databases: SELECT only, with a filter and a LIMIT.
- The work rules: branch and commit names, and the read commands of SonarQube and Grafana.
- What forge denies stays denied. Never look for a way around a denied command or tool.
- Browser automation, a delete of a file outside the task, and every other destructive action: do it only when your task names it. "Do not ask" does not make these allowed.
