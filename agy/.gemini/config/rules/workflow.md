---
trigger: always_on
---

@[workflow](~/.claude/instructions/workflow.md)

## Antigravity override

- When spawning the `coder` subagent with `invoke_subagent`, always pass `Model: "Gemini Helium (Medium)"` unless the user asks for another model. This overrides the "Never pass the `model` parameter" rule above, because Antigravity agent frontmatter only accepts tier names (`inherit`, `flash`, `pro`).
