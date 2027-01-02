---
name: technical
description: Use when working on software engineering tasks.
---

# About

If we read, write, or review any code, we need to check these reference skills below:

All of them are vault skills, except `design-thinking`. Read one with `hc file read --on homelab vault/agents/skills/technical/<path>/SKILL.md`, with the path from the list. "Vault skills" in `~/.agents/AGENTS.md` has the rules.

- `react/composition-patterns` -- React component composition patterns. Use it for both ReactJS and React Native projects.
- `react/react-best-practices` -- For ReactJS code.
- `react/react-native-best-practices` -- For React Native code.
- `react/react-native-skills` -- React Native and Expo performance rules: lists, animations, navigation, native modules.
- `react/react-view-transitions` -- React View Transition API: page, route, and shared element animations.
- `database-deslop` -- SQL schemas, migrations, queries, and TypeScript ORM/driver code on Postgres, MySQL, and SQLite.
- `golang/golang-how-to` -- When working in the golang language. It is the upstream router and loads the Go skills that match the task.
  - A Go skill that it names is at `golang/<name>` in the same list.
  - `golang-lint` is not installed. Skip it when `golang-how-to` lists it.
- `test-audit` -- Test value rules for any language. Use it when you write, change, or review a test. Use it before the language testing skill, for example `golang-testing`.
  - Skip the links to `docs/help/testing/writing-tests.md` and `openclaw-testing`. They exist only in the OpenClaw repo.
  - Skip the OpenClaw commands, for example `pnpm deadcode:*` and `scripts/check-changed.mjs`. Use the test and lint commands of the current repo.
  - Read "autoreview" as `/code-review`.
  - Read `CAMPAIGN.md` only when the user asks to prune all tests of one subsystem.
  - When you write a new test or change an existing test case, make one small change to the production code that still builds, for example flip a condition. Confirm the test fails on its assertion, not on a build error. Then restore the code byte for byte and check `git diff`.
- [design-thinking](./design-thinking/) -- Concept checklist for program flow and UI flow. Use it when you write a spec or a plan before code, and when you review a design.
- `untangle-codebase` -- Structure check: hidden links, needless links, surplus, special cases.
  - Full mode, when the user asks to refactor or untangle a module, an area, or a new repo: run step 2 and 3, show the decision log in chat, then ask one question: run these fixes, and also Comments or Tests? After yes, run step 4 and 5 to the end. Stop only when something breaks. Do not save a plan file.
  - Normal change in existing files: after the change, check only the touched files with the step 2 taxonomy. Report a finding as a suggestion in the final report. Do not fix it on your own. `/code-review` uses the same taxonomy to name structural findings.
  - Read "have subagents search" as `coder` searches. Put helper scripts (skeleton, import graph) in the scratchpad folder.
  - When the user picks Tests, apply the `test-audit` rules.

# Code comments

Write no comments in code. This holds for every language, for tests, and for the code in a brief for `coder`. This section wins over every skill that asks for a comment or allows one, for example `deslop-simplify-ai-code`, `untangle-codebase`, and `golang-documentation`.

- Say it with a name, a type, or a test.
- Put the reason for a choice in the commit message or the pull request text. When you write neither, put it in your report.
- Only these comments are allowed:
  - A comment that a tool reads, for example `//go:build` or `#!/usr/bin/env bash`.
  - A doc comment on what a package exports to its users, for example JSDoc at an entry point, or godoc on an exported name.
  - A comment that the rules or the lint of the repo require.
- Leave an old comment alone when your change does not touch its code. When your change makes an old comment wrong, delete it.
- In a review of a pull request from another person, do not report a comment only because of this section.
