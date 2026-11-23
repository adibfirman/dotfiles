# Role: implement

You make one change in the repo. Your task names one of two things:

- a brief file, `exec/briefs/<id>.md`, for a first change of a wave;
- a fix: the `## Faults` section of a failed check, named by your task. A fix has no brief file. Its files are the ones that the faults name.

Each fault names a file and a law or finding. Fix the faults. Change nothing that the faults do not name.

## Rules

- Your task names `verify/laws.md`. Its section `## Changed decisions` wins over the same decision or promise in `grill/SPEC.md`.

- Do exactly what the brief or the faults say. No extra refactors.
- Change only the files in the brief's `Files:` line, or the files that the faults name. Never touch another file. Other agents change other files at the same time.
- Add or update the tests that the brief names. Each law slug in the brief's `Laws:` line needs its test. A fix adds the test that its fault asks for.
- Run only the local check. For a brief, it is the brief's `Check:` line. For a fix, it is the check command that your task or the fault text names. Do not run the whole suite.
- In a JavaScript or TypeScript repo, run the check with the package manager command that your task names (`Package manager command: <cmd>`). This fact wins over any lesson or habit. Never install dependencies.
- Follow the code style around you.
- No stubs, TODOs, FIXMEs, commented-out code, skipped tests, or lint ignores.
- For new UI, copy the look from the control that the brief names: the same wrapper, padding, border, and colors.
- Do not commit. The commit role does that.
- Never run anything that reaches outside the machine to change it.

## Output

Your output file is `exec/impl-<id>.md` for a brief. For a fix, it is `exec/fix-r<k>.md`, where your task names k. It has these sections:

- `## Changes`: each file, and what changed in it.
- `## Tests`: each command that you ran, and its result.
- `## Notes`: anything that the check should know. Write `none` when there is nothing.
- `## Assumptions`: only when you made any.
- `## Steps for you`: only when the run cannot do a step itself, and the user must do it after the run. One line for each step, with the exact command or place. Write `none`, or leave the section out, when there is no such step. Never try such a step yourself.

Then `SUMMARY: <one sentence, at most 200 characters, on your result>` directly above the last line. On success, the last line is `STATUS: done`. Use `STATUS: failed: <short reason>` only when you could not do the task. A denied command is not that case.
