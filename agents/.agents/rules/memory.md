# Memory: the decision vault

The vault keeps the decisions that the code cannot show. It is an Obsidian vault on the hc machine `homelab`, in the folder `vault` of the home folder there. I read it in the browser and on the phone.

The folder `vault/agents/` is not for notes. It has `skills/` (only the sync writes there), `lessons/` (one file per workspace, with the name of the workspace folder), and `proposals/` (what `grid` proposes).

## What goes in

- Only non-code decisions: what we decided, why, what we rejected, and the open risks.
- No file lists, no commits, no function names, no line numbers. Facts about the code come from the code.
- A recap and a plan are not saved as a file. Their non-code decisions go in the note.
- A note with the tag `migrated` came from the old plans folder. It can have code detail. When such a note and the code differ, the code is right.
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
  ticket: TEST-571
  tags: []
  ---
  ```

  - `date` and `source` are required. `source` is `claude-code` for a session and `forge` for the forge program.
  - `ticket` is optional. Leave the line out when there is no ticket.
  - `tags` are free. A nested tag such as `payment/midtrans` is fine. The list can be empty.
- Body guide: what we decided, why, what we rejected, and the open risks. Write it in English.

## When to write

- As an action of a `/brainstorming` recap. The action list of every recap has the action "write the decision note to the vault", with the path of the note. It runs with the other actions, after my yes.
- When the session made no non-code decision, the recap has no such action and says so.
- A new merged recap of the same topic has the same action, and it writes the same note file again.
- After the work in a plan is done, when a decision changed during the work: write the note again. Show the changed text first, then write after my yes.
- When I ask to put something in the vault, at any time: write one note in this format. Show the path and the text first, then write after my yes.
- Write with `hc file write --on homelab vault/<top>/<module>/<file>`. The content comes from stdin. A relative path starts in the home folder of the homelab.
- This is a shell command, so it runs through `coder` with an inline brief. Give the full note text in the brief.
- In the report, give the path of the note and its text.

## When to read

- Before the first question round of a `/brainstorming`, and before a plan for a module.
- After a compact, when the topic has a note.
- Before the first `vsearch` call in a session, run `hc exec --on homelab vsearch --help` to check the commands and flags.
- Search notes across all folders with `vsearch`: `hc exec --on homelab vsearch search "<query>"` (supports `--module`, `--tag`, `--ticket`, `--limit`, `--include-superseded`, `--json`). It skips `vault/agents/`, hides `status: superseded` by default, and flags `tags: [migrated]` notes.
- List notes of a module with `hc exec --on homelab vsearch list --module <module>`, or list folders with `hc exec --on homelab find vault -type d -not -path '*/.*'`.
- Read a note with `hc exec --on homelab vsearch read <top>/<module>/<file>` or `hc file read --on homelab vault/<top>/<module>/<file>`.
- All of these are read-only checks. Run them without asking.
- A note is a decision, not a fact about the code. When a note and the code differ, tell me.
- A note with `status: superseded` does not hold any more. Follow its link to the new note.

## A decision that replaces an older one

- Write the new note.
- In the old note, add `status: superseded` to the frontmatter, and add a link to the new note as the first line of the body. Use `hc file edit --on homelab`.
- Never delete the old note.

## When the homelab cannot be reached

- This holds for a read and for a write. Stop and tell me. I decide what to do next.
- For a write, keep the note text in the chat. Do not write the note in another place.

## Never

- Never run a git command that changes files in `~/vault` on the homelab, for example `git checkout`, `git reset`, `git clean`, or `git stash`. The sync records a missing file as a deletion on every device. A container commits the vault every 15 minutes, and pushes it to a private GitHub repo.
- Never delete, move, or rename a note or a folder without my yes.
- In forge mode, never write the vault. Read a note only as the task of a forge role says. See "Forge mode" in `~/.agents/AGENTS.md`.
