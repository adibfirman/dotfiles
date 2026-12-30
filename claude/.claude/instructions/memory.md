# Memory: the decision vault

The vault keeps the decisions that the code cannot show. It is an Obsidian vault on the hc machine `homelab`, in the folder `vault` of the home folder there. I read it in the browser and on the phone.

## What goes in

- Only non-code decisions: what we decided, why, what we rejected, and the open risks.
- No file lists, no commits, no function names, no line numbers. Facts about the code come from the code.
- The recap file and the plans of a session stay in `~/.claude/plans/`. They do not go in the vault.
- Never put a secret, a token, or personal data in a note.

## Note format

- Path: `vault/<top>/<module>/YYYY-MM-DD-<topic>.md`.
  - `<top>` is `__WORK__` for work and `__PERSONAL__` for everything else.
  - `<module>` is a folder. Use a folder that exists when one fits. Make a new folder when none fits. Start with one level, and add a deeper level only when a folder gets crowded.
  - `<topic>` is a few lower case words joined by `-`.
- One file per decision topic.
- A decision that touches two modules goes in the main module, with a `[[link]]` to a note of the other module.
- The file starts with the frontmatter, then one `#` title, then free text:

  ```yaml
  ---
  date: 2026-12-30
  source: claude-code
  ticket: INT-571
  tags: []
  ---
  ```

  - `date` and `source` are required. `source` is `claude-code` for a session and `forge` for the forge program.
  - `ticket` is optional. Leave the line out when there is no ticket.
  - `tags` are free. A nested tag such as `payment/midtrans` is fine. The list can be empty.
- Body guide: what we decided, why, what we rejected, and the open risks. Write it in English.

## When to write

- At the end of a `/brainstorming`, after the recap file is saved. Do not ask first.
- When the session made no non-code decision, write no note and say so.
- A new merged recap of the same topic writes the same note file again.
- When I ask to put something in the vault, at any time: write one note in this format. Show the path and the text first, then write after my yes.
- Write with `hc file write --on homelab vault/<top>/<module>/<file>`. The content comes from stdin. A relative path starts in the home folder of the homelab.
- This is a shell command, so it runs through `coder` with an inline brief. Give the full note text in the brief.
- In the report, give the path of the note and its text.

## When to read

- Before the first question round of a `/brainstorming`, and before a plan for a module.
- List the folders: `hc exec --on homelab find vault -type d -not -path '*/.*'`.
- Read the notes of each module that the topic touches: `hc file read --on homelab vault/<top>/<module>/<file>`.
- Both are Level 1 cheap actions.
- A note is a decision, not a fact about the code. When a note and the code differ, tell me.
- A note with `status: superseded` does not hold any more. Follow its link to the new note.

## A decision that replaces an older one

- Write the new note.
- In the old note, add `status: superseded` to the frontmatter, and add a link to the new note as the first line of the body. Use `hc file edit --on homelab`.
- Never delete the old note.

## When the homelab cannot be reached

- Stop and tell me. Keep the note text in the chat.
- Do not write the note in another place.

## Never

- Never run a git command that changes files in `~/vault` on the homelab, for example `git checkout`, `git reset`, `git clean`, or `git stash`. The sync records a missing file as a deletion on every device. A container commits the vault every 15 minutes.
- Never delete, move, or rename a note or a folder without my yes.
- In forge mode, never read or write the vault. See `forge-mode.md`.
