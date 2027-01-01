# forge

forge takes a request and turns it into committed code. A Go program moves the work through 4 steps in a fixed order. Agents do the work of each step. The program checks each result. A coordinator (one model call) is asked only when a node fails, when a result would stop the round, and when a case has no rule.

This file describes the flow as it is now. It holds no history.

## Words

- **run**: one request, with its folder, its branch, and its rounds.
- **round**: one pass through the steps. Round 1 starts at EXPLORE. A follow-up starts a new round.
- **step**: EXPLORE, PROVE, PLAN, or EXECUTE.
- **node**: one unit of work in a step. An agent or the program does it.
- **try**: one attempt of a node. A failed node gets a new try with more context.
- **coordinator**: a headless `claude -p` call. It reads and decides. It never edits a file.
- **driver**: the process `forge drive`. One driver per run. It is the only writer of `round.json`.

## Layout

```
~/.config/forge/                 forge home ($FORGE_HOME)
  SPEC.md                        this file
  models.json                    the model and the effort of each role, for every run
  vault.json                     the hc machine and the folder of the decision vault. With no file, the vault is off
  deny-floor.json                commands and tools that no agent can use
  SOURCES.md                     extra deny lines
  roles/                         one prompt file for each role, and _common.md
  src/                           the Go module `forge`
  bin/forge                      the built program (not in git)
~/.local/bin/forge               launcher: builds bin/forge when it is missing, then runs it
~/.local/state/forge/runs.jsonl  the list of runs ($FORGE_REGISTRY)
```

## The run folder

```
<main>/.forge/runs/<run-id>/
  run.json            the run record
  request.md          the request text
  SPEC.md             the spec. One file for the whole run. Later rounds change it.
  explore/
    questions-r<k>.md   the questions of fact round k: one line each, Q<n> [fact] or Q<n> [choice]
    facts/r<k>-q<n>.md  the answer of fact question n in fact round k: ANSWER, REF, ## Detail
    answers.md          mode me: each choice question and the user's answer. The chat of the run writes it
    questions-for-you.md  mode me: the open choice questions of the explore node, for the user
  laws/
    laws.md           the list of laws (slug, title, rule ids), the test lines, and the risks
    facts.json        the label of each fact of the spec: own, outside, or unknown
    MODEL.bend        the shared model
    proved.json       for each proved law: the hashes of MODEL.bend, LAWS.bend, PROOF.bend, and the round
    gaps.json         for each proof gap: the hashes of MODEL.bend and LAWS.bend, the reason, and the round
    <slug>/           LAWS.bend, NOTE.md, pbt.mjs, pbt.json, PROOF.bend, result.md, mutant/, cex/, bend.out
    tables/           the conformance tables: index.json, and <def>.json for each operation of the model with a table
  followups.jsonl     follow-ups, one JSON object per line
  refs/               the references: tickets, pages, and files, fetched once and read-only
    INDEX.md          one line per reference: the file, its title, its source
  conform/
    tests/<repo>/<path>  the copy of each conformance test, at its path in the repo. One copy for the whole run
    out/<repo>.txt       the output of the last `forge conform` of the repo
  driver.lock         the pid of the live driver
  rounds/<NNN>/
    round.json        the state of the round (written by the driver only)
    log.jsonl         what happened, one JSON object per line
    tasks/<node>-t<try>.md    the task text of each try
    out/<node>.md             the output of an agent node (the newest try)
    out/<node>-t<try>.md      the output of an earlier try
    spawn/                    per try: prompt, settings, MCP file, saved screen
    plan.impl.md      the plan (PLAN writes it)
    tests/<repo>.txt  the output of the test run
    PR.md             the pull request text
    report.md         the report
```

`<main>` is the main checkout of a repo, or the root folder of a workspace. A workspace is a folder that holds several repos as sub-folders.

### run.json

```json
{
  "format": 3,
  "id": "test-639",
  "title": "Show the update notice once",
  "branch": "fix/TEST-639",
  "main": "/path/to/main-or-workspace",
  "mode": "repo | workspace",
  "worktree": "/path (mode repo: the code worktree; mode workspace: the workspace root)",
  "repos": [ { "name": "app", "path": "/ws/app", "worktree": "/ws/worktrees/test-639/app", "branch": "fix/TEST-639", "base": "main", "baseCommit": "<sha at the start of the run>" } ],
  "explore": "auto | me",
  "space": "",
  "from": "",
  "created": "<ISO time>"
}
```

- Mode repo: `repos` has one entry, and its `worktree` equals `worktree`.
- Mode workspace: `repos` starts empty or with the repos named at the start. PLAN can name more repos. The program adds a worktree for each repo that a task names.
- `from` is the folder of an old run, when this run was started from one.
- An entry of `repos` can have `pr`, the number of a pull request that `forge pr add` recorded, and `fromPr`, which is true when `forge pr add` made the entry. See "Pull requests of a run".
- The run id comes from the branch: lower case, each group of other characters than `a-z0-9` becomes one `-`. With no branch, it is `local-<slug of the title>`.

### round.json

```json
{
  "n": 1,
  "start": "explore",
  "followup": { "id": 1, "text": "...", "start": "explore" },
  "step": "explore | prove | plan | execute | done",
  "status": "running | done | stopped",
  "stopReason": "",
  "reproved": false,
  "baseCommits": { "<repo>": "<sha at the start of the round>" },
  "nodes": [ ]
}
```

A node:

```json
{
  "id": "proof-draft-file-keeps-row",
  "step": "prove",
  "kind": "questions | fact | explore | laws | pbt | proof | plan | code | tests | fix | review | commit | report",
  "title": "Prove: a draft file keeps its row",
  "law": "draft-file-keeps-row",
  "task": "T1",
  "repo": "app",
  "deps": ["laws"],
  "status": "waiting | running | done | failed | stopped",
  "tries": 2,
  "lastError": "",
  "hint": "",
  "summary": "",
  "terminal": "",
  "nudged": false,
  "decisions": [ { "at": "<ISO>", "try": 1, "kind": "retry | change | stop", "reason": "...", "hint": "..." } ],
  "started": "", "ended": ""
}
```

`title` is a plain sentence for people. The graph shows `title`, never `id`.

## The steps

```
1. EXPLORE   questions                           explore/questions-r1.md
             fact-r1-q<n>, one per fact question, up to 4 at a time   explore/facts/r1-q<n>.md
             explore                             SPEC.md, or explore/questions-r2.md and MORE: facts
             fact-r2-q<n>                        explore/facts/r2-q<n>.md
             explore, again                      SPEC.md
2. PROVE     model                               laws/MODEL.bend, laws/model.md
             audit                               the findings, kept in laws/audit.json
             laws                                laws/laws.md, <slug>/LAWS.bend
             pbt-<slug>, one per law             pbt.mjs, and pbt.json with the result
             the approval of the user            laws/proposal.md, laws/approved.json
             proof-<slug>, one per law           PROOF.bend, mutant/, result.md
3. PLAN      plan                                plan.impl.md
4. EXECUTE   code-<task>, in the order of the deps (see below)
             tests (program)
             review
             commit, one per repo with changes
             report (program)
```

A step ends when every node of the step is done. Then the next step starts. After `report`, the round is `done`.

At most `parallel` agent nodes run at the same time: the number comes from `loops.json`, and it is 4 when the file does not change it. The PBT nodes run in parallel, and so do the proof nodes. The code nodes run in parallel when neither needs the other (see "3. PLAN" and "4. EXECUTE"). Every other node runs alone.

### 1. EXPLORE

Each file of this step is in the run folder under `explore/`. The working folder of each agent is the run's `worktree`.

1. **questions**. It lists the questions of the request in `explore/questions-r1.md`, one line for each question:
   - `Q<n> [fact]: <text>`: a question that the code, the git history, the docs, the references, or a tool can answer.
   - `Q<n> [choice]: <text>`: a question of product, scope, priority, or risk.

   When the request changes how the code treats a signal (a status, a code, an error, a flag, an event, or an empty result), the first questions ask which places send that signal, also a library or another system, and which of them send it for a real failure. The program does not check this.

   It answers none of them. Its check: the file exists and parses, with no problem. Zero fact questions is allowed.
2. **fact-r<k>-q<n>**, one node for each fact question, up to 4 at a time. It finds the answer and writes `explore/facts/r<k>-q<n>.md`:
   - a line `ANSWER: <one or two sentences>`;
   - a line `REF: <source>`, one for each source, in the forms of "The label of a fact" below. `REF: none: <why>` when nothing can show it;
   - a section `## Detail` (optional), then `SUMMARY:` and `STATUS:`.

   Its check: the file has an `ANSWER:` line and at least one `REF:` line, and the program can read and find each source. Its deps are `questions`.
3. **explore**. Its deps are every fact node of round 1, or `questions` when there is none. Its task names the questions file and the facts folder. It does no deep code search of its own. Its output ends in one of two ways:
   - `SPEC.md` is written. The old spec check below applies.
   - `explore/questions-r2.md` holds only new `[fact]` questions, and the output has the line `MORE: facts`.

   `MORE: facts` is accepted while the fact round is below `explore.factRounds` of `loops.json`. That number is 2 when the file does not change it, so `MORE: facts` is then accepted only in fact round 1. Then the program adds the `fact-r2-q<n>` nodes. They depend on `questions`, not on `explore`. When they are done, `explore` runs again as a new try, not a failure. Its task says: "This is the last fact round. Write the spec now. An open fact goes under `## Assumptions`." `MORE: facts` in fact round 2, or with no parsable `questions-r2.md`, is a failed try.
4. Mode `auto`: no agent asks the user. The explore agent decides each choice with the most careful reading. It records each decision with its reason under `## Decisions`.
5. Mode `me`: no agent asks in its terminal. The `explore` node reads `explore/answers.md` first. When a choice is open that the file does not answer, it writes `explore/questions-for-you.md` (the facts first, then at most 5 choice questions, each with 2 to 4 options and a recommendation), writes no spec, and puts the line `MORE: answers` in its output. The program then stops the round with the reason `the questions wait for your answers`. The user answers in the chat of the run. The chat adds the questions and the answers to `explore/answers.md` and runs `forge answer`. Then `explore` runs again as a new try, not a failure. `forge answer` is refused when the answers file is missing, or older than the questions file. A plain `forge resume` is refused on such a round. `MORE: answers` in mode `auto`, or with no text in the questions file, is a failed try. The `questions` and `fact` nodes never ask. A follow-up round is in mode `auto`, also on a run that started in mode `me`, unless the follow-up has `--explore me`.
6. A follow-up round that starts at EXPLORE runs the same flow. The questions task carries the follow-up text.

The graph titles of these nodes are `List the questions`, `Find: <the question text, at most 10 words, cut with …>`, and `Write the spec`.

Output: `<run>/SPEC.md` with these sections, in this order:

```
# <title>
## Goal
## Facts            F1, F2, ...: each fact with its sources (see "The label of a fact" below)
## Rules            R1, R2, ...: one testable sentence each
## Decisions        D1, D2, ...: the decision and its reason. A decision of the user has the mark (user).
## Accepted risks   written by the program: F<n>: a risk about a fact that the user accepted with the approval. A<n>: a risk of a review that the user accepted
## Vault note       only when the vault is on: a Folder line, then the decisions that the code cannot show
## Out of scope
## Assumptions
## Follow-ups       the program adds a dated note here for each follow-up
```

The program checks: the file exists, `## Rules` has at least one `R<n>` line, every `(user)` decision of the earlier spec is still there with the same text, and each fact has sources that the program can read and find. It keeps the lines of `## Accepted risks` for each fact that is still in the spec, and each `A<n>` line. A laws try cannot change that section: the program puts it back.

**The label of a fact.** A fact is one list line: `- F3: <fact>. REF: <source>; <source>`. A source is the full path of a file with its lines, `commit <hash>`, a link, a ticket id, `request`, or `outside: <what it is>`. `REF: none: <reason>` says that no source exists. A path starts at the root of its repo, and with the name of the repo when the run has more than one. A path with no repo name that is in more than one repo gets the most strict label of them. A note in parentheses is not read. No agent chooses a label. The program takes the first line of this table that fits, and it saves the labels in `laws/facts.json`:

| The sources of the fact | Result |
|---|---|
| no `REF`, a source with another form, a file that is not there, or a commit that is in no repo of the run | the spec is refused |
| `none` with a reason | `unknown` |
| at least one source from outside: a link, a ticket, the request, a reference of the run, `outside:`, a file that git does not track, a file that is in no repo of the run, or a file in a folder that `outside` of `<main>/.forge/config.json` names | `outside` |
| only files that git tracks in the repos of the run, and commits of these repos | `own` |

A workspace run can have no repo at the explore step. Then each repo folder of the workspace counts as a repo of the run. `outside` of the config is a list of folders, for example `["vendor", "app/lib/copied"]`: code from outside that git tracks.

A label looks only at the source, never at the sentence. So the **audit** reads each `own` fact, and raises it to `outside` when the fact is about something that the code of the run cannot show. The user can raise a fact too, with `forge resume --raise F3,F5`. Nobody lowers a label: a raised fact stays `outside` for as long as its id is in the spec.

Each `outside` fact must end in a law line, a test line, or a risk line of `laws/laws.md`. Each `unknown` fact must end in a test line or a risk line, because a law would take it as true. The laws try fails when one of them has no line. A run whose spec was written before the labels has no `facts.json`, and its facts are not checked until the next explore step. The same holds for a finished spec that `forge start --explore skip` takes as it is.

When a follow-up starts at EXPLORE, the explore task lists each fact of the spec that the program refuses, so that the agent repairs it. A spec from before the labels has such facts.

### 2. PROVE

**model** reads `SPEC.md` and the code that the rules touch, and writes:

- `laws/MODEL.bend`: one shared model with the state, one pure def for each operation, the events `Ev`, `init`, `step`, and `run`. It has no side effect.
- `laws/model.md`: the map of the model. Under `## Defs` and `## States`, each def and each constructor names its source: a `path:line` of the code, a rule id `R<n>`, or the word `model` for a helper. Under `## Left out`, each state of the code that the model does not have, with its place in the code and the reason, and each view reader that a rule names, with a reason that starts with `view:` (see "A deciding reader and a view reader" below). An optional section `## Values` names the numbers to test for a `Nat` or `U32` parameter of an operation: `- <def>.<parameter> | 0, 1, 100`.

The program checks, with no model involved: no `@unsafe` (also not as `def name?(`), no `F32`, and no import other than `import Base` in the model, each def and each constructor has a map line, each `path:line` exists in a worktree of the run, each rule id is in `SPEC.md`, and `bend MODEL.bend --check-only` prints `ALL PROOFS CHECK`. Then it keeps a copy of the model in the round folder. Only the model node writes the model: when a laws try changes `MODEL.bend`, the program puts the copy back, and the try fails. Each time the laws node is queued again (a note of the user, or a mismatch from the review), the model node runs first with the same input, and the laws node waits for it.

**audit** reads `laws/MODEL.bend`, `laws/model.md`, and the code: each place that writes or reads a value of the state of the model. It writes `## Findings` in its output: one line `- kind | name | path:line | value of the model` for each part of the code that the model lacks, or the one line `- none`. The kind is `copy`, `writer`, `reader`, `state`, or `other`. A `reader` finding is a deciding reader that the model lacks. The audit also judges each `view:` reason under `## Left out`: a reason that does not hold is a finding of the kind `other`, and the model node then adds the def. It also writes `## Raised facts`, one line `- F<n> | <why>` or the one line `- none`, when the spec has `own` facts (see "The label of a fact"). The program checks, with no model involved, that each line has this form and that each `path:line` exists in a worktree of the run. It keeps the findings in `laws/audit.json`, with a hash of the model and its map. With a finding, the model node runs again with the findings in its task, and then the audit node runs again. `audit.rounds` in `loops.json` is the limit of audit passes in one round. At the limit the round goes on, and `laws/proposal.md` lists the open findings under `## Open findings of the audit`. The audit node starts no agent when the model and its map did not change since the last audit. The laws node starts when the audit node is done.

**laws** reads `SPEC.md` and writes:

- `laws/laws.md`: a section `## Laws` with one line per law, `- <slug> | <title> | R1, R3 | <CLASS>`, a section `## Tests` with one line per rule that has no law, `- R2 | <what the test must show>`, and a section `## Risks` with one line per fact that no law and no test shows, `- F7 | <what goes wrong when the fact is wrong>`. A law line and a test line can name facts next to rules: `R2, F4`. Every new law requires a 4th-field class tag: `SEC`, `RACE`, `SYNC`, `STATE`, or `USER` (old 3-field laws from earlier rounds stay readable and pass when unchanged). Any other 4th field is a problem.
- `laws/<slug>/LAWS.bend` for each law. It uses the model as `M.<name>`. A law is an equation on defs of the model, or an invariant def of the law file over `M.run`.

The model, audit, laws, PBT, proof, and commit nodes, and the coordinator, start claude with `--safe-mode`. They load no CLAUDE.md, skills, hooks, or user settings. The model, audit, laws, PBT, proof, and commit nodes get the rules of `roles/_bare.md` in their prompt. The other nodes start with the user settings.

Rules default to `## Tests`. A rule gets a formal law only when it belongs to one of 5 classes: `SEC` (access, auth, tenant isolation, privilege boundaries, secret/error redaction, untrusted/external data checks), `RACE` (async races, retries, cancellations, stale reloads, multi-actor order, idempotence), `SYNC` (one fact kept in 2+ copies), `STATE` (money, hard quotas/caps, irreversible transitions, persist-only-when-valid), or `USER` (explicit user ask). Single-step UI state, animations, scroll thresholds, formatting, screen text, layout, view readers, log formats, and calls to an outside service become test lines with the reason. The number of laws has no limit.

**A deciding reader and a view reader.** The model has a def for a read of the state only when the read is a deciding reader. A read is a deciding reader when one of 4 points is true: the value has more than one copy; the result is a guard in the code that runs an action (a send, a call, a save, a change of the state); its rule is about access; or it checks data from outside the app before the user can open or use that data. Every other read that a screen uses is a view reader: it maps a value that the model already has to what the screen draws, for example a component, a text, a skeleton, or a control that shows or hides. A read that applies a count or an amount of a rule is never a view reader. A view reader has no def, so it has no law and no conformance table. Its rule is a test line with the reason `(view)`, and a task of the plan covers it with a normal test. For each view reader that a rule names, the map has one line under `## Left out` with a reason that starts with `view:`, and the audit judges that reason. A rule with a state part and a view part gets a law line for the state part and a test line `(view)` for what the screen draws. A def that the model of a run already has stays: these rules hold for a read that is new in a round. All of this is text in the role files of the model, the audit, and the laws. The program does not check it.

The shared model has no size limit. Each rule with no law is a line under `## Tests`. A spec can have 0 laws: then PROVE has no proof node. For a SEC law, the model holds the actors and their rights in the state, and an event for a call by an actor without the right. A SEC rule that the model cannot show becomes a test line, and the agent writes the reason under `## Assumptions`.

The program checks, with no model involved:

1. Bend accepts each `LAWS.bend`: `bend LAWS.bend` exits 0, or its only `Error:` line is `Error: <n> TODO found.`
2. Each law uses at least one `M.<name>`, comments not counted.
3. No used invariant is always true: a `def ... -> Bool:` whose body is only `True{}` is refused.
4. No proved law of an earlier round is deleted. An unproved law may leave `## Laws` when each of its rules has a line under `## Tests`. A law can change.
5. Each fact with the label `outside` or `unknown` has its line, and each fact id in `laws.md` is in the spec.

When the laws pass these checks, the program takes each def out of the model that no law uses. So the PBT nodes, the proof nodes, and the user read a smaller model. A def is in use when the text of a law, its proof, its random test, or the `Defs:` line of its note names it, or when a def in use calls it. `init`, `step`, and `run` are always in use, so each operation of an event stays. A def that gets a conformance table stays too, also when no law uses it. A type and its constructors always stay. A def from the code or from a rule gets a line under `## Left out` of the map, with a reason that starts with `unused:`. The audit writes no finding for it, and the model node adds the def again when a later round needs it. `laws/proposal.md` names these defs in one line. The model stays as it is in 2 cases: the user approved a law with this model, or a law is proved with it. When Bend refuses the smaller model, the program puts the model back, and the log says so.

Each law has a file `laws/<slug>/NOTE.md` with 3 lines. `Intent:` and `Why:` are for the user, in plain words. `Defs:` names the defs of the model that keep the law. The program refuses a law with no note, a note that lacks a line, a def that is not in the model, and defs that have nothing to break.

**pbt-<slug>**: the property-based test (PBT) of one law, on random inputs. Each law has one after each laws run, before the approval. So the user sees a law that is false before anyone tries to prove it. The agent writes `laws/<slug>/pbt.mjs`, a script for `fast-check`. Its imports are `./model.mjs` (the defs of `MODEL.bend`), `./law.mjs` (the defs of `LAWS.bend`), and `./forge.mjs` (`RUNS`, the number of inputs, and `hit()`, which the script calls for each input that reaches the condition of the law). The program compiles these files itself from the Bend files. It refuses a script that does not call each def that the statement of the law names: a script with its own copy of the law can differ from the law.

The program judges the script. The agent's word does not count:

| The program checks | Result |
|---|---|
| The script passes on `pbt.runs` inputs, at least `pbt.minHits` of them reach the condition, and the script fails on at least one broken copy of the model | strong |
| The script fails for an input, and Bend accepts the proof of that input in `cex/`. The output has `## Use case` | counterexample |
| Anything else: too few inputs, too few hits, a script that passes on every broken copy, or a failing input that Bend does not confirm | weak |

A broken copy has one change in one def of the line `Defs:`: an operation does nothing, a condition is inverted, one condition of a pair is dropped, the edge of a compare moves, `and` and `or` are swapped, or `True` and `False` are swapped. The program makes at most 40 copies, and it stops at the first one that the script catches. The random numbers of a test come from the hash of the model, the law, and the script, so the same files give the same result.

- A **strong** test ends the node.
- A **weak** test goes back to the agent with the reason, up to `pbt.repairs` times. This is not a failed try, and no coordinator call is made. After that the node is done with a mark, and the round stops for the approval, also when the law did not change. The approval of the user accepts the weak test for this law on this model. A weak test of a law with a proof that holds needs no decision.
- A **counterexample** stops the node, and its law becomes an open fix case of the `laws` node, as a counterexample of a proof does. The proposal shows the use case. `forge approve` refuses while a case is open: the user sends a choice with `forge resume --note`. A plain `forge resume` runs the stopped test again with no change of the law. A law with a proof that holds cannot be false, so a script that fails there is weak.

`laws/<slug>/pbt.json` has the result with the hashes of the model, the law, the script, and the defs. While these are the same, a strong test and an accepted weak test stay, and no agent runs. When only the model or the defs changed, the program runs a strong script again itself. An agent runs only when the script is not strong any more. A round whose laws node ended before the PBT nodes existed gets none.

**The approval of the laws.** Nothing is proved before the user approved the laws. After the laws node and the PBT nodes, the program compares the hash of `MODEL.bend` and of each `LAWS.bend` with `laws/approved.json`. When a law is new or changed, the program writes `laws/proposal.md` and stops the round. The proposal gives each new or changed law its state, its intent, its reason, and the path to its `LAWS.bend` (no inline Bend code), and collapses laws whose own file did not change (`model-changed` or already approved) into compact 1-line lists. Then it has the results of the random tests: a table, each law that is false for an input with its use case and the choices, and each weak test. Then it has the rules about logic that have no law, and the parts that the model leaves out or takes from a rule and not from the code. `forge approve` stores the hashes of every law in `approved.json` and continues the round. `forge resume --note "<text>"` runs the model node and the laws node again with the note, and the laws are proposed again. A plain `forge resume` stops at the approval again. The proposal also has the count of the facts for each label, and each risk line that the user did not accept yet. A new or changed risk line stops the round for the approval too, also when the spec has no law. `forge approve` writes the risks into `## Accepted risks` of the spec. A spec with no law and no open risk never waits. A round whose laws node ended before the approval existed does not stop. When the chat of the run is live, the driver tells it that the laws wait. Mode `auto` and mode `me` have the same stop. No agent can edit `approved.json` or `proposal.md`.

**proof-<slug>**: one node for each law whose hashes differ from `proved.json`, or that is not in it. It starts after the approval, when no PBT node waits or runs. The agent writes `PROOF.bend`, the mutant model `mutant/MODEL.bend` (the model with one rule of one def changed, and every type kept), and `result.md` with the lines `VERDICT: PASS | COUNTEREXAMPLE | UNVERIFIED | UNTESTABLE` and `MUTATION: caught | not caught | n/a`. With a counterexample, the agent writes `cex/LAWS.bend` and `cex/PROOF.bend` instead, and the story under `## Use case` of `result.md`. The summary of a proof gap says what the random test of the law found.

A proof try has a time limit: `proof.timeLimitMinutes` of `loops.json`, 8 minutes when the file does not change it. The task and the role file do not name the number: only the program keeps the limit. When a proof has no complete result after that time, the program closes its agent, and its law becomes a proof gap at once. This is not a failed try, and no coordinator call is made. A proof whose result is complete at that moment is judged as usual.

The program names the result. The agent's word is only a claim:

| Claim | The program checks | Result |
|---|---|---|
| PASS | `MUTATION: caught`. `mutant/MODEL.bend` differs from `MODEL.bend`, has the same types, and passes `bend MODEL.bend --check-only`. `bend PROOF.bend --verdict` prints `ALL PROOFS CHECK` in the law folder. The program copies `LAWS.bend` and `PROOF.bend` with no change to `mutant/check/`, where `../MODEL.bend` is the mutant model. There Bend accepts `LAWS.bend`, and `bend PROOF.bend --verdict` prints `SOME PROOFS FAIL`. | proved. The hashes go to `proved.json`. |
| COUNTEREXAMPLE | `result.md` has `## Use case`. `bend PROOF.bend --verdict` passes in `cex/`. | counterexample |
| UNTESTABLE | A passing `cex/` wins and gives counterexample. Else `MUTATION: not caught` and the proof passes. | untestable |
| UNVERIFIED, or a check above fails | | the node failed |

Bend output `SOME PROOFS FAIL` means fail, `ALL PROOFS CHECK` means pass, and anything else is an error. `MODEL.bend` and `LAWS.bend` must not change after the laws node: a changed hash fails the proof node.

When only `MODEL.bend` changed, and `LAWS.bend` and `PROOF.bend` did not, a done proof of the same round is checked by the program again: the same table, against the hashes of the laws node, with the mutant files of the earlier model. When it says proved, the proof stays done, its hashes go to `proved.json`, and no agent runs. Any other result starts an agent for the proof.

A **counterexample** or an **untestable** law means that the rule, the law, or the model is wrong. No agent chooses the fix. The proof node stops, and its law becomes an open fix case of the `laws` node. This is not a failed try, and no coordinator call is made. The other proofs of the round go on. When no proof waits or runs any more, the program writes `laws/cases.md` and stops the round. The file has each case with the title of the law, the result, and the use case, and the choices of the user: change the rule in the spec, change the law, change the model, or make the law a test line. When the chat of the run is live, the driver tells it that the cases wait. Mode `auto` and mode `me` have the same stop.

`forge resume --note "<text>"` sends the choice of the user. The model node and the laws node run again, the model first. Each task has the open cases with their use cases, and the note. The laws agent does what the note says for each case, and it changes nothing for a case that the note does not name. It records a changed rule under `## Decisions` with the mark (proof). It never changes a `(user)` decision: a laws try that does so stops the round, and the spec is restored. One laws run covers all the open cases and counts as one try. An unproved law may leave `## Laws` when each of its rules has a line under `## Tests`. A changed law waits for the approval again, and then its proof runs again. A proof node whose law left `laws.md` is done with no agent.

A plain `forge resume` runs the stopped proofs again with no change of the laws. A proof that starts again has no open case: its next result decides. The count of the cases of a law has no limit, and no case goes to the coordinator: each new case stops the round for the user again.

`UNVERIFIED` is a valid result and is not a failed try. The first `UNVERIFIED` of a proof runs the proof again, with its `## Blocked` text in the task. A second `UNVERIFIED` makes the law a proof gap: the node is done, the law has no proof, nothing goes to `proved.json`, and the node note says `proof gap`. A proof gap stays a gap for the rest of the round while the model and its law stay the same. When the model node or the laws node runs again in the round, and `MODEL.bend` or the `LAWS.bend` of the law changed after the gap, the proof runs again, with a new count of its `UNVERIFIED` results. The plan and the review get the list of gaps, and the report lists them under `## Proof gaps`. A missing `PROOF.bend`, or a changed hash, is a failed try as before.

**A proof gap is kept in the next round.** When a law becomes a proof gap, the program saves it in `laws/gaps.json`: the hashes of `MODEL.bend` and of the `LAWS.bend` of the law, the one-line reason, and the round. In a later round, a law that needs a proof and has such a record with the same two hashes gets no proof agent: the same agent on the same files gives the same result. Its proof node is done at once, it is a gap, and its summary has the reason and `kept from round <n>`. The log has a notice. A law whose model or law file changed gets a new proof try, and so does a law with no record. A round that started at the plan runs no proof: its report takes the reason of a gap from the record.

### 3. PLAN

One node, `plan`. Its working folder is the run's `worktree`. It reads the code and writes `rounds/<NNN>/plan.impl.md`:

```
# Plan
## Tasks
### T1: <title>
Repo: <repo name>
Files: <path>, <path>
After: T1, T2                  (the tasks this task needs; the line is left out when it needs none)
Steps:
1. ...
Tests: <the rules and the laws.md test lines that this task covers>
```

The program checks: at least one task, each task has `Repo:` and `Files:`, and each repo name is a repo of the run or a git repo folder in the workspace root. For a repo that is new to the run, the program creates the worktree and the branch before EXECUTE. The `After:` ids name tasks of the plan. A task that names itself, an unknown id, or a circle is a plan problem, and the plan fails its try.

The plan agent never installs packages and never changes code.

**The conformance tables.** Before the plan node starts, the program builds one table for each operation of the model. An operation is a def whose line in `model.md` names the code or a rule. It gets a table when each parameter has a finite list of values: an enum type of the model (each constructor has no field), `Bool`, or `Nat` or `U32` with the values under `## Values` of the map. The program compiles the model to JavaScript (`bend MODEL.bend -o model.mjs`), runs the def with node for each list of input values, and writes `laws/tables/<def>.json`: the parameters, the result type, and one row for each list of input values, with `in` and `out`, or with `error` when the model stops. A constructor with no field is its name in the table. `laws/tables/index.json` lists the tables, and the operations with no table with the reason. A table has at most 10000 rows. The program checks the text of the model again before each build, and it runs no model that the model check refuses: a model with an import of host code gets no table. When Bend or node cannot build the tables, the run has no table and the log has a notice: this never fails a node.

**A repo gets no forge file.** A table file lives only in the run folder. No copy of it goes into a repo. A conformance test reads it at `$FORGE_RUN/laws/tables/<def>.json`: each agent has `FORGE_RUN`, and the program sets it for each test run. A conformance test is a file of its own, with no normal test in it, and its file name has the word `forgeconf`, for example `cancel_forgeconf_test.go` or `cancel.forgeconf.test.ts`. The line `*forgeconf*` in the user ignore file of git (`~/.config/git/ignore`) hides it from git, in the same way as the line `.forge/` hides the run folder. A helper that only the conformance tests use is also a file with `forgeconf` in its name, which a task names in `Files:`. The program treats it as a conformance test in every step below: the check of the plan, the check of the code node, the copy in the run folder, the put into the worktree, the list of the review, and the delete. So no commit of a repo has a table, a conformance test, or such a helper, and the CI of the repo runs only the normal tests.

**The repo does not change for a conformance test.** The conformance tests are files of forge, so a repo must be the same with them and without them. No agent changes the code of a repo only so that a conformance file can reach it: no new export, no new parameter, and no test hook, with no exception. A test uses the code that the repo already has, and it reaches a private function through its nearest public caller. This rule is text in the role files of the plan and of the code agent. The review reports a break of it as a must fix. The program does not check it.

**A conformance gap.** When no test can reach an operation with no change of the repo, the plan writes its line as `- <def> | <repo> | none: <reason>`, and no task writes a test for that table. The program accepts the line as the one line of the table. The review task lists each gap with its table file. The review reads the code of the operation, compares it with the rows by hand, and writes what it checked. A gap with a wrong reason is a must fix. The report lists each gap under `## Conformance gaps`.

The plan task lists the tables, and the operations with no table. For each table the plan has one line under `## Conformance`: `- <def> | <repo> | <path of the test file>`. One task of that repo names the path in `Files:`, and it writes a test that reads the table file, calls the real code for each row, and compares. The program fails the plan try when a table has no line or more than one, when a line names a def with no table, when a line has another number of fields (the old shape with a table path is such a line), when a gap has no reason, when the path leaves the repo, when its file name has no `forgeconf`, when no task names the path, or when `git check-ignore` does not match the path of a test or of a helper in the worktree of the repo.

The deps of a code node (see "4. EXECUTE") are the code nodes of its `After:` tasks, and every earlier task of the same repo that shares at least one path in `Files:`. Paths are compared after `path.Clean`. So 2 tasks run at the same time only when neither needs the other and they share no file.

### 4. EXECUTE

1. **setup** (program), one node before the code nodes. For each repo that a task names, the program asks the coordinator for the setup command: install the packages with the lock file as it is, make the code that git ignores and the build needs, or none. The command passes the command check (see "The command check"), takes a heavy slot of the queue, and runs in the worktree. Its output goes to `setup/<repo>.txt`, and the result to `setup.json`. In a forge worktree, a setup that changes a file in git is undone: a file in git gets its git version, and a new file is removed. In a worktree that forge did not make, such as the main checkout (`--here`) or the user's own linked worktree, the program puts nothing back. Each repo of the run records whether forge made its worktree (`ownWorktree` in `run.json`); a run from before this field puts nothing back. Either way, the coordinator is asked once more with the reason. A setup command that ran and failed stays failed, even when the second answer is none. A refused or failed command also gets one more ask. A setup that still fails never stops the round: the tests of that repo are "not run" with the reason. A round that already has code nodes, such as a round from before this step, gets no setup node.
   - The checks before the code: at its end, the setup node runs the lint and the type check of each of these repos, and saves the result in `checks-before.json`. The output goes to `checks/<repo>-<check>-before.txt`. An error of this run is old: no node has to repair it.
   - The command comes from `<main>/.forge/config.json`: the keys `lint` and `typecheck`, each with a `command`, or the maps `lints` and `typechecks` with one command for each repo folder of a workspace. Else the program takes the command of the last round where it ran, else it asks the coordinator. The command checks the whole repo and changes no file: an option such as `--fix` or `--write` is refused.
   - A command that is refused, that cannot start, that takes longer than the time limit, or that changes a file in git goes back to the coordinator once, with the reason. A check with no usable command does not run in this round. It never stops the round, and the report gives the reason.
   - A repo with uncommitted changes, for example of a round that did not end, takes the result of the newest earlier round that has one. So an error of that work stays new.
2. **code-<task>**, one node per task. A task that an earlier round already did gets no agent: when the newest earlier plan has a task with the same id and the same text, and the code node of that task is done in that round, the new node is done at once with the note `kept from round <n>`. A node starts when its deps are done. The deps are set by the plan rule in "3. PLAN": tasks that share no file and need nothing from each other run at the same time, and at most 4 agent nodes run at a time. Working folder: the worktree of the task's repo. The agent writes the code and the tests of the task. It runs only the tests of its own files. When other tasks run at the same time, the task text says so. The agent then touches only the files of its task, and it writes a test of another file that fails under `## Notes`. The program checks one thing when a code node says done: each conformance test that the task names in `Files:` is in the worktree, at the path of the plan. A missing test is a failed try. A task is kept from an earlier round only when the run folder has a copy of each of its conformance tests.
3. **tests** (program). For each repo with changed files, the program runs the test command one time and saves the output in `tests/<repo>.txt`.
   - The conformance tests: the run folder has one copy of each test, in `conform/tests/<repo>/<path>`. The program saves the copy when a code node is done, and when a fix node of the review is done. Before each test run, the program builds the tables again from the model, and it puts a conformance test back when it is missing or differs from the copy, with a notice in the log for a changed test. So a fix node for failing tests can change neither a table nor a conformance test: it must change the code. A failed conformance test is a failed test as any other, with one exception: the repair below.
   - The repair of a conformance test: the code of a conformance test can be wrong while the code of the repo and the rows are correct, for example when the test reads the result of a test helper in the wrong way. The fix node for failing tests then changes nothing, and writes one line for each such test under `## Notes`: `Cannot fix: the conformance test is wrong: <path>: <cause>`. When every `Cannot fix:` line of the output has this form, and names a conformance file of the plan in a repo whose tests failed, the round does not stop. The program adds the node **fix-conformance** (a fix node with the code role), and the tests wait for it. Its task lists each test with its cause. Before the node starts, the program puts each conformance test back that the fix node for failing tests changed, so the repair starts from the copy of the program. The node changes only files with `forgeconf` in the name: the program takes the fingerprint of the repo files when it adds the node, and a done node with another fingerprint is a failed try. The program then saves the copy of the repaired test, the tests run again with it, and the review reads the test in full, as it reads every conformance test. The program saves each ask in `conform-repairs.json` of the round, and the report lists them under `## Conformance repairs`. A round has at most `conformance.repairs` repairs (`loops.json`, 2 when the file does not change it). A result that asks for one more stops the round with `decisions.md`, as every other `Cannot fix:` line does. A line of another form, a file that is no conformance file of the plan, or a line with no cause also stops the round as before.
   - A conformance test is in a worktree only while forge works there. Before a code node, a fix node, or the review starts, the program puts each test that is not in its worktree there, from the run folder. When the review is done, and when the round stops, the program deletes each test from its worktree, and each folder that is empty then. It deletes a test only when the run folder has the same text: a test with no such copy stays, with a notice in the log. So the commit node sees no conformance test, and a worktree of a finished or stopped round has no forge file.
   - The command comes from `<main>/.forge/config.json` (`test`). Else the coordinator names it, with the changed files, and with the `## Test commands` line of an old plan as a hint. Git ignores a conformance test, so the program adds the conformance tests of the repo to the changed files. The test run gets the run folder as `FORGE_RUN`. The coordinator names a command that runs only the tests of the changed files: the related tests (for example `jest --findRelatedTests`), or the packages of the changed files (for example `go test ./pkg/...`). It names the whole repo only when the tool cannot run fewer. The command passes the command check. A refused answer goes back to the coordinator once. When the coordinator gives no usable answer, the plan line or the package manager rule below applies.
   - The test run takes a ci slot of the queue first. Its time limit starts after the slot is granted.
   - A repo whose setup failed is "not run" with the setup reason.
   - `none`, or no command found: the report starts with `## Tests not run` and the reason. The round continues.
   - A failed run starts a **fix** node with the failing output (`fix-tests`), then the tests run again. The fix node runs at most `fix.tries` times (`loops.json`, 2 when the file does not change it). When the tests still fail after that, or when the last fix changed no file and the tests fail in the same way, the coordinator is asked (see "A stop from a result"). A retry gives the fix node one more run with the hint. A stop ends the round for the user.
   - A `Cannot fix:` line of the fix node stops the round with `decisions.md`. A plain `forge resume` after such a stop, or after a stop of the coordinator, runs the tests again, and the next failure gets a fix in every case (`fixAgain` in `round.json`). After a stop of the coordinator the counts of the fixes and of the coordinator start again too.
4. **checks** (program). After the tests passed, the program runs the lint and the type check of each repo with changed files, with the commands of the run before the code. The output goes to `checks/<repo>-<check>.txt`, and the result to `checks.json`.
   - Only a new error fails a check. The program compares each line of the output with the output before the code. Numbers, times, and color codes do not count, so an old error on another line number stays old. A line that the output has more often than before is new. A line that only counts errors is left out. A check that passed before the code and fails now has a new error in every case.
   - A failed check starts a **fix** node (`fix-checks`) with the new lines, then the tests and the checks run again. Its limit, the question to the coordinator, the `Cannot fix:` line, and the resume are the same as for failing tests.
   - The conformance tests are not in the worktree while the checks run, because they are no files of the repo.
   - A repo with no change since its last good checks is not checked again. A repo that the plan did not name has no run before the code, so its checks do not run. A check that changes a file, or that takes too long, counts as not run.
   - A round that was past its setup when this step was added has no checks node, and it goes on with its own steps.
5. **review** runs `/code-review` on the uncommitted changes of the round (`git diff HEAD` and the untracked files), in each repo. It runs no test, no lint, and no type check: its task has the results of the program. It does not compare the diff with the spec rule by rule, because the laws and the tests of each rule do that. It names the code that keeps each law, it checks the conformance tests and the gaps, it looks for behaviour that the spec does not have, and it asks 3 questions about the diff: which failure becomes invisible, what stays wrong when one step fails in the middle, and which part depends on a guess about an outside system. Its task lists the conformance tests of each repo, because no diff shows them. The review reads each one: a test that does not read its table through `FORGE_RUN`, that does not compare each row, that skips rows, or that holds a normal test is a must fix. A change of the code of the repo that only a conformance file uses is a must fix too. Its task also lists the conformance gaps of the plan, and the review checks the code of each one by hand. Its output has:
   - `VERDICT: pass | fix`, and a section `## Must fix` when the verdict is `fix`.
   - `COMPARE: match | mismatch`, and a section `## Mismatch` when the code breaks a rule or adds a rule that no law or test line covers.
   - `SKILLS: <names, comma separated>`, the skills that the agent called. The program fails the try when the line is missing or does not name `code-review`.
   - `## Risks`, the answers to the 3 questions: `- <path>:<line>: <what goes wrong> | Question: <1, 2, or 3> | Steps: <the steps that make it happen>`, or `- none`. The program fails the try when the section is missing, or when a line has no place, no question, or no steps.
   - `## Accepted risks`, optional: the risks that the user accepted already, `- <D<n>, F<n>, or A<n>>: <path>:<line>: <what goes wrong>`. The program fails the try when the spec has no line with that id, or when a `D<n>` has no `(user)` mark of its own at the start or the end of its text. A decision of an agent accepts no risk, so that risk goes under `## Risks`. These lines go to the commit node.
   - `## Laws in the code`, with one line for each law of `laws/laws.md`: `- <slug>: <file>:<line> (<what the code does>)`, or `- <slug>: none` when no code keeps the law. The file is from the worktree of the repo. With more than one repo in the run, the file starts with the repo name and a slash. The program fails the try when the section is missing while the run has a law, when a law has no line, when a line names a law that is not in the list, when a line has neither form, or when the line number is not above 0. For each file the program checks the repos of the run, not only the repos with changes. A path must not leave the worktree, and symbolic links are resolved before that check. A run with one repo also accepts the file without a leading repo name. A run with more than one repo accepts a file without a repo name when exactly one repo has that file. An absolute path is accepted only inside a worktree of the run. The file must have at least that many lines. A law with the plain line `none` needs `VERDICT: fix`: the review writes it as a must fix, `no code keeps the law <slug>`. A law with `none` and `VERDICT: pass` is a failed try. The line `none, kept by D<n>` names decisions of `SPEC.md` that keep the law without code. Each id must be a decision line of `SPEC.md`, or the try fails with `SPEC.md has no such decision`. Such a law is not a must fix, and it needs no `fix` verdict. A plain `none` with no decision that keeps the law is a must fix, even when the spec forbids new code in this round. Its must fix names the rule or decision that forbids the code, and ends with `The user must decide.` The fix node then changes nothing, and the coordinator stops the round for the user. A run with no law needs no section.
   - `fix`: a **fix** node gets the findings. Then tests and review run again. When the review says `fix` after a fix node, and either the fix node changed no file, or a must fix is the same as a must fix of the review before, the coordinator is asked first (see "A stop from a result"). The fix node changed no file when the fingerprint of the worktrees is the same at its start and at its end. The fingerprint is the diff against HEAD plus the untracked files. A must fix is the same when its file and line are equal, and its first 8 words after them are equal, case and spaces ignored.
   - `mismatch`, up to `review.proveReturns` times in a round (`loops.json`, 1 when the file does not change it): the program adds the mismatch to `SPEC.md` under `## Follow-ups`, and runs `laws` and the changed proofs again. When the laws agent then says `CODE: wrong`, a fix node starts. A counterexample there is a proof case, as in PROVE: the round stops for the user. Then tests and review run again.
   - `mismatch` one more time in the same round, after that number: the coordinator is asked first (see "A stop from a result"). A retry runs the review again with its hint. A stop, or an answer that cannot be read, stops the round for the user.
   - risks: with no must fix and no mismatch left, each line under `## Risks` needs a decision of the user. The program writes `rounds/<NNN>/findings.md`, gives each risk an id (`N1`, `N2`), and stops the round. The answer is `forge resume --accept <ids> --fix <ids>`, and each risk needs one of the two. A plain resume is refused.
     - Accept: the program adds the risk to `## Accepted risks` of `SPEC.md` as `A<n>`, so no later review reports it again. When every risk is accepted, the round goes on to the commit. When the code changed since the review, the tests, the checks, and the review run first.
     - Fix: the program adds the risk to `## Follow-ups` of `SPEC.md`. The model and the laws run again with a note that asks for a new rule, and with the text of `--note` when there is one. The laws get their random tests, the approval, and the proofs. Then a fix node changes the code (`fix-code`), and the tests, the checks, and the review run again.
     - The task of each next review in the round lists the risks of the last one, so that a fix of a must fix does not lose them.
6. **commit**, one node per repo with changes. The agent writes the message in the style of the repo's recent commits and commits every changed file of the round. It writes `PR.md` (a title, `## What`, `## Changes`, `## Tested`, and `## Accepted risks` when the user accepted a risk that this repo has). The program then checks: `git status --porcelain` is empty in the worktree. A clean worktree whose `HEAD` is the HEAD at the start of the commit node has nothing left to commit, for example after a commit hook formatted the files back to HEAD. That is not a failure: the node is done, and the log says `nothing to commit` with the files that were changed when the node started. A commit node whose worktree is already clean when a try starts is done with no agent. `PR.md` is the text of the pull request of the branch: it describes every commit since the start of the run, and in a follow-up round the task names the `PR.md` of the earlier round as input. An agent never pushes.
7. **publish** (program), one node per repo that may be published and that has a commit node in this round, or commits that are on no branch of `origin`. A repo may be published when it has an `origin` remote and its branch is not its base branch. So a run that commits to `main` is never pushed. The node does nothing when the round made no commit and every commit is on `origin`. Else it reads the pull request of the branch first: the one with the number of the entry (`gh pr view <number>`, see "Pull requests of a run"), or else an open pull request of the branch, or else the newest one in any state (`gh pr list --head <branch> --state all`). With an open pull request, it runs `git push -u origin HEAD` and nothing more: the title and the body of an open pull request never change. With no pull request, or with a closed one, it pushes and runs `gh pr create --draft` with the title and the body of the `PR.md` of the round (`--fill` when the round wrote none). A closed pull request with a number of `forge pr add` gets no push: the summary starts with `no push`, and the commits stay in the worktree.

   **A merged pull request.** A push to a merged branch does not reach the base branch, and a new pull request from that branch holds the merged commits again. So the node moves the repo to a follow-up branch, for an entry with a number and for an entry with none:
   - It fetches the base branch of `origin`, and the head of the merged pull request (`refs/pull/<n>/head`).
   - It makes the branch `<branch>-2` at the base branch of `origin`. When the local repo or `origin` has that name, it takes `-3`, and so on. A later move of the same entry goes on from its number: `<branch>-3` after `<branch>-2`.
   - It moves the commits after the head of the merged pull request with `git cherry-pick --empty=drop`. With no such commit, or when the base has each change already, nothing moves: the node is done with a `no push` summary, and the worktree stays on its branch.
   - A cherry-pick that fails is taken back: the node aborts it, puts the worktree on the old branch again, deletes the follow-up branch, and stops the round as a failed command. The error names the files with a conflict.
   - The entry in `run.json` gets the new branch, the new base commit, the number of the follow-up branch (`followUp`), and the round of the move (`movedInRound`). An entry with a number loses it, and gets the number of the new pull request when that one opens. The references of the run get one note.
   - The `PR.md` of the round describes the range of the merged pull request. So the commit node of the repo runs again, for the text only (`textOnly` on the node): it starts an agent although nothing is left to commit, its range starts at the follow-up branch, and it reads no pull request text of a round before the move. A round with no commit node for the repo gets one.
   - Then the publish node runs again: the follow-up branch has no pull request, so it pushes and opens a draft one with the new `PR.md`.

   The node checks for a merged pull request only here, where the worktree is clean. The code of the round was tested on the old branch.

   A failed command writes `rounds/<NNN>/publish-<repo>.md` (the command and the error), and stops the round with the reason `the publish waits for you`. The error holds stderr, and stdout when it has text: a pre-push hook of the repo prints its cause to stdout. `forge resume` runs the node again. A publish node whose repo entry is no longer in the run, for example after `forge pr clean`, pushes nothing: it ends as done with the summary `no push: the repo left the run`, so the round reaches its report.
8. **report** (program) writes `report.md`, in this order: `## Conformance gaps` (each operation with a table and with no conformance test, when the plan has one), `## Conformance repairs` (each conformance test whose code the round repaired, with its repo, its cause, and what the repair node says, when the round has one), `## Tests not run`, `## Lint and type check` (each check that did not run, with the reason, and each check that failed before the round too), `## Stopped` (when the round stopped), `## Accepted risks` (from `SPEC.md`, when it has one), `## What changed` (commits and files per repo), `## Published` (the result of each publish node, when the round has one), `## Proofs` (each law and its result: a proof gap of the round is listed as a proof gap, also when `proved.json` has the proof of an older version), `## What the proofs cover` (the limits of a proof, and for each law the code that the last review of the round names for it, or `not named`; with a SEC law the slug has the mark `(SEC)`), `## Coordinator decisions`, `## Steps for you` (collected from the `## Steps for you` section of every node output).

### The package manager rule

The command is `pm` when `pm` is on the agent PATH. Else it is chosen by the lockfile that **git tracks** in the worktree, in the order `bun.lock`, `bun.lockb`, `pnpm-lock.yaml`, `yarn.lock`, `package-lock.json`. A lockfile that git does not track does not count. With no `package.json`, the repo has no test command. The setup node installs the packages. The code role may install a package when its task needs it. No other role installs. When `node_modules` is still missing, the tests are "not run" with that reason.

### The command check

A setup, test, lint, or type check command from the plan or the coordinator is split at `&&`. Each part must have no shell operator (`;`, a single `&` or `|`, a backtick, `>`, `<`, `$(`, or a line break), no blocked first word (`forge`, `hc`, `herdr`, `git`, `gh`, `curl`, `wget`, `sudo`, `rm`, `env`), and no deny rule of the code role. A refusal names the exact characters or the word. The config command is the user's own and runs as written.

## A node, from start to end

1. The program writes the task to `tasks/<node>-t<try>.md` and starts the agent in a herdr-app terminal with `hc run --bg`.
2. The agent works and writes its output to `out/<node>.md`. The last line is `STATUS: done` or `STATUS: failed: <reason>`. A `SUMMARY:` line gives one sentence for the graph.
3. The program reads the output. Labels are read with tolerance: `- STATUS: done`, `**STATUS:** done`, and a heading `# X` in place of `## X` all count.
4. `STATUS: done`: the program runs the checks of the node kind. All pass: the node is done.
5. `STATUS: failed`, a failed check, a closed terminal with no output, or an agent that ends its turn with no output and does not answer one reminder in 2 minutes: the try failed.

A failed try:

1. `tries` goes up. At 4, 8, and 12 failed tries of one node, the program writes a notice to the log and notifies the user. There is no limit.
2. The program asks the coordinator. It gives the task, the tail of the output, the error, and the earlier tries with their hints.
3. The coordinator answers one of:
   - `DECISION: retry` with `HINT:`. The new try gets the same task, the error of the last try, what was tried before, and the hint.
   - `DECISION: change` with a new task text between `TASK-BEGIN` and `TASK-END`. The new try gets that text. The text stays inside `SPEC.md`.
   - `DECISION: stop` with `REASON:`. The round stops for the user. `forge resume` continues it. A follow-up closes the stopped round instead (see "Follow-ups").
4. An answer that cannot be read, or no answer in 5 minutes: the program uses `retry` with the error as the hint.

A new try is never bare. The coordinator changes only the task text of the failed node. It never changes `SPEC.md`, a law, a check result, or the step order. Every decision is saved on the node and in the log, with its reason.

## A stop from a result

A result can stop the round: a review mismatch after the limit `review.proveReturns`, a review loop, tests or checks that still fail after their fixes, or a laws output that says `STATUS: failed: needs the user`. The program asks the coordinator first, as for a failed try.

- `retry` with `HINT:`: the node runs again with the hint, and `reproved` stays set. The answer is saved on the node.
- `stop` with `REASON:`, or an answer that cannot be read: the round stops with the program's reason, and the coordinator's reason after it when it gave one.
- Cause `mismatch`: a review mismatch in a round after the limit `review.proveReturns`.
- Cause `needs-user`: a laws output that says `STATUS: failed: needs the user`.
- Cause `fix-loop`: a review that says `fix` after a fix node that changed nothing, or after the same must fix came back.
- Cause `tests`: tests that still fail after `fix.tries` fixes, or in the same way after a fix that changed no file. A retry runs the fix node with the hint, and then the tests and the checks run again.
- Cause `checks`: the same for the lint and the type check.
- Each cause (`mismatch`, `needs-user`, `fix-loop`, `tests`, `checks`) gets `coordinator.sendBacks` retries in a round: the number comes from `loops.json`, and it is 2 when the file does not change it. At the next time the round stops with `the coordinator already sent it back 2 times` (the text names the limit), and nothing goes to the coordinator.
- Not asked: a change of a `(user)` decision (the spec is restored and the round stops), a proof case (the round stops for the user with `laws/cases.md`), the risks of a review (the round stops for the user with `findings.md`), the same tick error 20 times in a row, and `forge stop`.

## Agents

Each agent is `claude` in its own terminal:

```
hc run --bg --json --name <name> --cwd <folder> --label forge=<run-id>/<round>/<node> \
  claude --setting-sources user --mcp-config <file> [--strict-mcp-config] \
  --disallowedTools <deny rules...> --add-dir <dirs...> --permission-mode bypassPermissions \
  --settings <file> --append-system-prompt-file <file> --model <model> <task text>
```

- The system prompt file is `roles/_common.md`, then `roles/<role>.md`. `_common.md` has the line `FORGE MODE: on`.
- The settings file sets `FORGE_RUN`, `FORGE_NODE`, and `PATH`. The PATH is `~/.bun/bin`, then the PATH of the login shell, then the PATH of the program.
- MCP servers load only for `questions`, `fact`, `explore`, `plan`, `code`, and `fix`.
- The deny rules are: `deny-floor.json`, the hard rules (`git push --force` and its forms), every `- deny:` line of the two `SOURCES.md` files, the repo scripts whose name has a word for an outside effect (deploy, release, publish, push, migrate, and so on) for each package manager and for `pm`, the tools `Agent`, `Task`, `AskUserQuestion`, and edits of `run.json`, `round.json`, `proved.json`, `facts.json`, `pbt.json`, `followups.jsonl`, `<main>/.forge/config.json`, the references in `refs/`, and the copies of the conformance tests in `conform/`. Each `Bash(x:*)` rule also exists as `Bash(rtk x:*)` and `Bash(rtk proxy x:*)`.
- At start, the program answers the trust dialogs of Claude Code for the folders it passed, and for no other folder.
- When a node ends, the program saves the screen and closes the terminal.

The model and the effort of each role come from one file, `models.json` in the forge home. It holds for every run on the machine, and no project file changes it. Its shape:

```json
{
  "default": { "model": "sonnet", "effort": "medium" },
  "roles": {
    "explore": { "model": "opus" },
    "proof": { "effort": "low" }
  }
}
```

- The rows are the agent roles (`questions`, `fact`, `explore`, `model`, `laws`, `pbt`, `proof`, `proof-retry`, `plan`, `code`, `fix`, `review`, `commit`, `coordinator`) and `chat`. A role takes its own `model` and its own `effort`, and the value of `default` for a field that it does not have. `default` always has a model.
- `fix` is the row of every fix node (`fix-tests`, `fix-checks`, `fix-review`, `fix-code`, `fix-conformance`). A fix node reads the prompt of the code role, so a field that the `fix` row does not have comes from the `code` row first, and then from `default`.
- `proof-retry` is the row of a proof node from its second try in a round on, whatever the reason of the new try. A proof node reads the prompt of the proof role in each try, so a field that the `proof-retry` row does not have comes from the `proof` row first, and then from `default`. So each proof can start with one model, and only a law that needs more than one try gets another model.
- `effort` is one of `low`, `medium`, `high`, `xhigh`, `max`. The program passes it to claude with `--effort`. With no effort for a role and none in `default`, the program sends no `--effort`, and claude takes its own level.
- `chat` is the row of `forge chat`. It is no agent: `default` never applies to it. See "The chat".
- The program reads the file at each agent start, so a change applies from the next agent, in every run. A running agent keeps its model. The coordinator of a driver takes the values when the driver starts.
- A file that is missing, that is no JSON, that has an unknown field or an unknown role, or that has a bad model name or a bad effort stops the agent start with the fault. The coordinator then runs with the model that claude picks, so it can still answer.
- `forge models` prints each row. `forge models set <role | default> [--model <name | default>] [--effort <level | default>]` changes one row and writes the file. The word `default` as a value takes the value of the row away. It is refused for an agent, because the file holds for every run. `forge settings --json` gives the file to the dialogs of herdr-app.

The limits of the loops come from one file, `loops.json` in the forge home. It holds for every run on the machine. Its shape, with the numbers that hold when the file is missing or does not name a number:

```json
{
  "explore": { "factRounds": 2 },
  "audit": { "rounds": 2 },
  "pbt": { "runs": 20000, "minHits": 100, "repairs": 2 },
  "proof": { "unverifiedTries": 2, "timeLimitMinutes": 8 },
  "plan": { "proveReturns": 1 },
  "conformance": { "repairs": 2 },
  "fix": { "tries": 2 },
  "review": { "proveReturns": 1 },
  "coordinator": { "sendBacks": 2 },
  "parallel": 4
}
```

- `explore.factRounds`: how many fact rounds one round can have.
- `audit.rounds`: how many times the audit can send the model back in one round.
- `pbt.runs`: how many random inputs the test of a law must pass.
- `pbt.minHits`: how many of these inputs must reach the condition of the law.
- `pbt.repairs`: how many times a weak test goes back to its agent before the user decides.
- `proof.unverifiedTries`: how many `UNVERIFIED` results a proof can have. The result that reaches the number makes the law a proof gap.
- `proof.timeLimitMinutes`: how long one try of a proof agent can run.
- `plan.proveReturns`: how many times the plan node of a round that started at the plan can send the round back to the model and the laws. See "Follow-ups".
- `conformance.repairs`: how many times one round can repair the code of a conformance test that the fix node for failing tests names as wrong. See "4. EXECUTE".
- `fix.tries`: how many times the fix node works on failing tests, and on failing checks, before the coordinator decides. See "4. EXECUTE".
- `review.proveReturns`: how many times a mismatch of the review can run the model and the laws again in one round. See "4. EXECUTE".
- `coordinator.sendBacks`: how many times the coordinator can send one cause of a stop back in a round.
- `parallel`: how many parallel agent nodes (random tests, proofs, fact searches, code tasks) run at once.
- Each number is from 1 to 1000 (`pbt.runs` and `pbt.minHits`: 1 to 100000). A file with an unknown key, a number out of range, or text that is no JSON has a fault.
- The driver reads the file at each use of a number, so a change holds for a running round. The driver does not start on a file with a fault. When a fault comes while the driver runs, it keeps the numbers of the last good read.
- `forge loops` prints each number. `forge loops set <key> <number>` changes one number and writes the file. It is refused for an agent, because the file holds for every run. `forge settings --json` gives the numbers to the dialog of herdr-app.
- A loop with no number in this file has no limit of its own: a failed try, and the fix after the review. The coordinator decides there.

The skills of the explore roles: `questions` and `explore` call the user's `brainstorming` skill, and read its 3 files when the call is refused. A fact about what the system does comes from the code, and a doc or an ADR of the repo is never proof. Forge differs from a normal session: no recap file, no "say yes" step, the result is the questions file or `SPEC.md`, and no agent starts a subagent.

## References

A reference is a GitHub pull request, issue, or file, a Confluence page, a Jira issue, another web page, a local file, an image or PDF, or a plain text note. A line that is not a Jira key, not a URL, and not a path is saved as a note: forge stores the line as text and fetches nothing. A line that starts with `/`, `~/`, `./`, or `../` is always a path, and the fetch fails with "not a file" when it names no file. A bare name keeps kind file when it names a file under the current folder, and is a note otherwise. Forge fetches each one a single time into `refs/` in the run folder, and `refs/INDEX.md` lists them. Agents read these files and never change them. The request file can list references under `refs:` in its front matter, one per line. A relative path starts from the request file's folder. Forge fetches the references before the driver starts. A fetch that fails never stops the start, a follow-up, or `forge refs add`: forge stores that reference as a note, with its line and then the line `not fetched: <cause>`. This covers every cause: an HTTP error, a login page, a missing credential, a path that names no file, and an image or PDF over the size limit. An agent that needs such a reference tries to read the source with its own tools. Only `forge refs refresh` fails on a failed fetch, and then it changes nothing.

## Follow-ups

```
forge followup <run> "<text>" [--target <repo>]... [--explore me] [--ref <reference>]...
```

0. The targets. A run that has two entries of one repo needs at least one `--target <repo>`: the repo entries that the follow-up may change. Two entries of one repo are two branches of the same code, for example the branch of the run and the branch of a pull request that the user added. The user says which entries change, and the chat asks for it before it sends the follow-up. A target is the name of a repo entry of the run, or in a workspace run a repo folder that the run does not have yet. In such a run, a follow-up with no target is refused, and nothing is saved. A target that is neither of the two is refused in each run. Any other run needs no target, also a run with several repos: each repo has one branch, so there is no choice. `--target` is still allowed there, to hold the plan to some repos. The targets are saved with the follow-up, in `targets`. Each task text of the round shows them. The plan check refuses a task in a repo that is no target, unless the newest earlier plan has that task with the same text and its code node is done there: such a task is not new work. A follow-up with no target has no such limit. A follow-up on an old run that starts a new run takes no target: it is the request of the new run.
1. The follow-up is added to `followups.jsonl`, with its start step: `explore`, or `plan` with `--start plan`. Any other value is refused, and `--source` is refused. When a round is running, the follow-up waits until that round ends or stops.
2. The program adds a dated note with the text to `SPEC.md` under `## Follow-ups`, when the run has a spec.
3. A follow-up starts a new round at `explore`: the explore step reads the real state. No coordinator call is made for a follow-up. The round log gives the reason. The later steps do again only what changed: a law that did not change keeps its approval and its proof, and a task of the plan that did not change gets no code agent (see "4. EXECUTE"). A run with no round, and a follow-up that waits, starts round 1 with the oldest waiting follow-up at `explore`. The request stays the context of that round.
   - **A start at the plan.** A follow-up with `--start plan` is for a change of the plan only: no rule, no behaviour of the model, and no law changes. Its round starts at PLAN, with the plan node as its first node, and it has no explore, model, audit, laws, PBT, or proof node. The program starts a round at the plan only when all of these hold: the run has a spec and a laws list with no problem, each law has the approval of the user, and the newest round is done, or it is stopped in the execute step. A round that stopped before execute can leave the spec, the model, or the laws in a half state. In every other case the round starts at `explore`, and the round log says which condition failed.
   - The plan task of such a round has the follow-up and the last plan. The tables are built from the model as it is. The plan, the review, and the report need the proof gaps, and the round has no proof node: there, a proof gap is each law with no proof that holds for the model and the law as they are now. The report gives the reason of a gap that `laws/gaps.json` has.
   - **Back to prove.** When the plan agent of such a round finds that the follow-up needs a change of the model or the laws, it writes no plan. It writes `## Model change` and ends with `MODEL: change`. The program adds that text to `SPEC.md` as a dated note, then the model, the audit, and the laws run again, with the follow-up in their tasks. A law that changed waits for the approval of the user, and only a law that needs a proof gets a proof node. The plan node runs again after them. This happens at most `plan.proveReturns` times in a round (`loops.json`, 1 when the file does not change it; the count is `planReturns` in `round.json`). The next `MODEL: change` stops the round, and the reason tells the user to send the follow-up again with no `--start plan`: then the follow-up needs a new rule, and only explore writes a rule. `MODEL: change` in a round that started at `explore`, or with no `## Model change` section, is a failed try.
4. A new round starts at that step, on the same branch. EXPLORE runs in `auto`, or in `me` with `--explore me`. A decision that the follow-up text states is a `(user)` decision.
5. A round from before this rule can have the start step `prove` in its record. Such a round runs to its end as it started. No new round starts at PROVE.
6. A follow-up on a run whose newest round is stopped closes that round. The driver sets `closed` on the round, and its status stays `stopped`. Its stop reason becomes `closed by a follow-up: <the old stop reason>`, or `closed by a follow-up` when the old reason is empty. Each node keeps its state, and a terminal that a node still records is closed. The log of the closed round says `round <n> is closed: a follow-up starts round <n+1>`. The follow-up starts round n+1 at explore, or at the plan when it names plan and the closed round stopped in the execute step (see point 3). The round log gives the reason, and the questions and explore tasks of round n+1 say that round n is closed and that its uncommitted changes are still in the worktree. A closed round cannot resume.
7. A stopped round with no pending follow-up is not closed. The driver ends, and `forge resume` continues the round.

## Pull requests of a run

A round opens a draft pull request for each repo that it publishes. A run can also take a pull request that exists already, for example one that a teammate opened:

```
forge pr add <pull request url>... [--run <dir>]
forge pr remove <pull request url> [--run <dir>] [--force]
forge pr clean [--run <dir>] [--plan] [--yes] [--force]
```

1. `forge pr add` reads the pull request with `gh pr view`: its head branch, its base branch, and its state. The repo is the folder of the workspace whose `origin` is the owner and the name of the URL.
2. When a repo entry of the run has that repo and that branch already, the entry only gets the number, in `pr`. The run works on that branch already.
3. Else the run gets a new repo entry, named `<folder>-pr-<number>`, with `fromPr`. Its branch is the head branch of the pull request, and its base is the base branch. A branch that has a worktree keeps it, and the run uses that worktree. Else the program fetches the branch from `origin` and makes a worktree at `<main>/worktrees/<run-id>/<folder>-pr-<number>`. A local branch that is behind `origin` moves forward. A local branch that has its own commits stays as it is, and the command says so.
4. The entry is a repo of the run in every step: a plan task names it in `Repo:`, a round can commit there, and the publish node pushes its branch to the pull request. Each task text names the branch of each repo entry, and its pull request when it has a number, so an agent can tell two entries of one repo apart. Which entry a follow-up changes is the choice of the user: see the targets in "Follow-ups". The config file of the workspace names a repo by its folder, so the entry runs the test command of its repo.
5. A merged or closed pull request can be added, so that it shows in the list of the run. The publish node pushes nothing to a closed one, and it opens no new pull request for that branch. A merged one moves to a follow-up branch when a round has commits for it: see "A merged pull request" in "4. EXECUTE".
6. `forge pr remove` takes the entry out of `run.json` and deletes its worktree. An entry of the run that only got a number loses the number, and its worktree stays. The command is refused while the newest round is not finished and has a node of that repo that is not done: a commit node or a publish node of a repo that is not in the run cannot do its work.
7. `forge remove` and `forge pr remove` delete the worktree of an added pull request also when the worktree was there before `forge pr add`: the pull request is part of the run. The other rules of `forge remove` hold: the main checkout stays, a worktree that another run or another terminal uses stays, and a worktree with uncommitted changes needs `--force`.
8. The pull request on GitHub and the branch, local and on `origin`, always stay. Forge never closes a pull request and never deletes a branch.
9. `forge pr clean` deletes the worktrees of the merged pull requests of the run, and takes their entries out of `run.json`. The run stays. The pull request of an entry is the one with its number, or else the newest pull request of its branch, in any state. Only a `MERGED` pull request counts. The rules of `forge pr remove` hold for each worktree, and a worktree with uncommitted changes stays, unless `--force`. An entry stays while the newest round is not finished and has a node of that repo that is not done, and `--yes` prints the reason for each merged pull request that stays. Each cleaned pull request gets a note in the references of the run: `<date>: PR <url> (repo <name>, branch <branch>) is merged. Forge deleted its worktree <path>. The branch stays.` `--plan` prints the plan as JSON and changes nothing. Without `--yes` the command prints the plan and deletes nothing. It is refused for an agent, for a run in repo mode, while a driver of the run is live, and while a round runs.

Both commands are refused for an agent, for a run in repo mode, for a pull request from a fork, for a branch that is checked out in the main checkout of its repo, while a driver of the run is live, and while a round runs. The driver saves `run.json` from its own copy, so a change of the repo entries during a round would be lost.

`forge runs --json` gives `pr` for each repo entry that has a number. The "Pull request" tab of the run window asks GitHub for that pull request by its number. An entry with no number shows the newest pull request of its branch. In a workspace run the tab has an Add button: it takes the URLs of pull requests, one per line, and runs `forge pr add` with them. A refusal of the command shows under the text box.

## The chat

`forge chat` starts the user's own Claude in a herdr-app terminal, in the worktree of the run. The chat is not a forge agent: it has no forge mode, no node, no bypass mode, and no deny list. It starts with `--setting-sources user`, and with `--mcp-config <the MCP registry>` when that file exists, the same as the user's `claude` alias. The user's login shell starts it (`$SHELL -ilc 'exec "$@"'`, or `/bin/zsh` with no `SHELL`), so it has the values of the user's shell files, for example a secret that an MCP server reads from the environment. Its first prompt is `chat-prompt.md` in the run folder: the role text, then the paths of the run and its status at that time. A live chat is reused, and `--message` sends its text to that chat or starts a new chat with it. `--open` shows the chat terminal in herdr-app. The chat record is `chat.json` in the run folder. It holds the terminal and the session ID of the chat. The chat settings have a `SessionStart` hook that runs `forge chat-session --dir <chat folder>`. The hook saves a changed session ID in `chat.json`, so after `/clear` or `/resume` in the chat, the next `forge chat` resumes the session that the chat showed last. An old run has its own chat, whose prompt and `chat.json` go to `<state>/chats/<ticket>/` (`<state>` is the folder of the registry), because the old folder is read-only. The chat starts in the old worktree when it exists, else in the old main checkout, and its prompt names the old spec and the newest cycle and says how to continue with a follow-up.

**The claude parameters of the chat.** `forge chat` takes parameters for claude: `--model <name>`, `--effort <level>`, and after `--` any other claude flags, for example `forge chat --run <dir> -- --model fable --verbose`. They go to claude after the flags that forge sets, and before the message. The order of what a chat uses:

1. The parameters of the command. `chat.json` keeps them in `params`.
2. With no parameter in the command: the ones that `chat.json` keeps from the last start.
3. With none there: the row `chat` of `models.json`, its model, its effort, or both, as the file is at that start. `chat.json` does not keep this value.
4. With no row `chat`: nothing, so claude uses the defaults of the user.

`--` with no word after it makes the chat forget the kept parameters. A model name or an effort that is none is refused. The first word after `--` must be a flag: claude would read another word as the first message. Forge refuses the flags that it sets for the chat itself, and the flags that would not start the chat of the run: `--resume`, `-r`, `--continue`, `-c`, `--session-id`, `--settings`, `--append-system-prompt-file`, `--setting-sources`, `--mcp-config`, `--add-dir`, `--print`, and `-p`. Any other flag goes to claude as it is, and forge does not check it. A chat that is live takes no other parameters, because claude reads them only at its start: the command is refused, and the user closes the chat or uses `/model` in it. The chat that the driver starts for a round that waits uses the same order, from step 2.

When the driver ends and the user is needed, it gives the chat one message. A live chat gets the message when it does not work, or after 2 minutes. With no live chat, the driver starts the chat in the background with that message as its first prompt. It does not show the chat: the "Forge needs you" notification opens the run window.

- **A round that waits for the user.** The message names the file to read. The waits are: the questions of mode `me`, the approval of the laws, the proof cases, the decisions on a fix, the risks of the review, and a failed publish.
- **Any other stop, and a driver that failed.** Examples: an agent that failed again and again, a test command that cannot start, a homelab that is down. The message gives the reason and the place to look for the cause. The chat says what it would do next, and asks before it does it.
- **No message.** A round that is done, a round that the user stopped, and a driver that finds another driver of the run. That last one tells the grid nothing either.

## The grid

The grid is one chat for a herdr-app space. Its context is every run of the space, also the runs of other workspaces. `forge grid` starts it with the same parts as `forge chat`: the agent, its parameters, the saved session, and `forge handoff --space <id>`. Its files are in `<state>/grid/<space id>/`, where `<state>` is the folder of the run list.

- **The space of a run.** `forge start` saves the space of its terminal in `run.json`: `--space`, else the label `herdr.space` that `hc get $HC_TERMINAL_ID` gives. For the lists, forge takes the space where the sidebar shows the run: `forge.runs` in `~/.config/herdr-app/shared.json`, which the forge-runs mod writes. It takes the saved space when the sidebar has none. An old run has no saved space, so the sidebar decides, and its data does not change.
- **The start.** The agent starts in the main checkout of the newest run of the space, else in the folder of `--cwd`. A saved session starts in its own folder again. The prompt names the skill `~/.agents/skills/grid/SKILL.md`, the newest handoff, and the runs.
- **`forge grid --here`.** The agent in a normal terminal becomes the grid of its space. The newest grid takes over: the earlier one is a normal chat then, and it gets no more news. `chat.json` keeps the name of the program in front (`program`). When another program is in front, for example the shell after the agent ended, the grid is not live. Forge sends nothing there, because a shell runs a message as a command. Forge never ends such a terminal.
- **The news.** When the driver of a run ends, the live grid of the space gets one message that starts with `forge news:`: the run is done, it stopped and needs the user, or its driver failed. The message waits at most 2 minutes for a grid that works. With no live grid there is no message. A message that cannot be sent never changes the run.
- The grid is not a forge agent. An agent of a run cannot run `forge grid`.

## The conformance check outside a round

A rebase, or a change of code by hand in the chat, changes the code with no round. `forge conform` checks that code against the model again. A rebase does not change the model, so no proof runs.

1. The command takes the driver lock. It is refused while a driver of the run is live, and while the newest round is running.
2. It builds the tables again from the model, and it puts each conformance test from the run folder into its worktree. It is refused when the newest plan has a problem, for example a conformance line of the old shape with a table path, and when the tables cannot be built: "no test" would be a wrong answer then.
3. For each repo with a conformance test, it runs the test command with `FORGE_RUN` set. The command comes from `<main>/.forge/config.json`. Else the coordinator names it, and the changed files of that question are only the conformance tests. The output goes to `conform/out/<repo>.txt`.
4. It deletes the conformance tests from the worktrees again, also when a step fails.
5. It prints one line per repo: passed, failed with the tail of the output, or not run with the reason. A repo whose test has no copy in the run folder is not run. The exit code is 1 when a repo did not pass. The log of the newest round gets one notice per repo.

The command only reports. It changes no code, no test, no table, and no law. A failed test has one of two causes, and the user picks the cause. The code is wrong: the chat fixes the code with the user, and runs the command again. The rule is out of date: the chat sends a follow-up with the decision of the user, the law changes, the user approves it, and its proof runs again. An agent cannot run this command.

## Old runs

A folder `<main>/.forge/tickets/<ticket>/` is a run of the earlier program. forge reads it and never changes it.

- `forge runs` lists old runs with `"old": true`.
- `forge status --run <old folder>` shows its history: each cycle as a round, and each old node placed in a step: grill → EXPLORE, verify → PROVE, plan and brief → PLAN, the other exec nodes → EXECUTE.
- An old run cannot continue. `forge followup` on an old run creates a new run with `from` set. Its request is the follow-up text, and the newest old spec is copied to `old-SPEC.md` as input. The new run starts at EXPLORE in `auto`.

## The vault note

The decision vault is an Obsidian vault on another hc machine. It keeps the decisions of a run that the code cannot show.

- The setting is `vault.json` in the forge home: `{"machine": "homelab", "dir": "vault"}`. `machine` is the hc machine, and `dir` is the vault folder there. A relative `dir` starts in the home folder of that machine. With no file, the vault is off. A file that is no JSON, that has an unknown key, or that has a bad machine or folder has a fault.
- When the vault is on, the task of the `explore` node and of the `spec` node asks for the section `## Vault note` in `SPEC.md`. The task lists the folders of the vault under `__WORK__` and `__PERSONAL__`. The program reads them with `hc exec --on <machine> -- find <dir> -type d`, without the hidden folders.
- The first line of the section is `Folder: <top>/<module>`. `<top>` is `__WORK__` or `__PERSONAL__`. A folder with a hidden part, a step up, or another top is a fault. The next line can be `Tags: <tag>, <tag>`. The lines below it are the note: the parts `### Context`, `### Decisions`, and `### Open risks`.
- A tag starts with a letter, and it has letters, digits, `-`, `_`, and `/`. The program leaves out a tag with another form, a tag that YAML reads as a value that is not text (for example `true`), and a tag that is there already. A `#` in front of a tag is dropped.
- The program builds the note file. It has the frontmatter, the title of the run, the line `Related:`, and the text of the section. The frontmatter has `date` (the day the run started), `source: forge`, `ticket` (from the branch name: `fix/TEST-571` gives `TEST-571`; when the branch has no ticket code, from the start of the run title: `[TEST-84] add the login` gives `TEST-84`; with neither, the line is left out), `repos` (the folder names of the repos of the run; the line is left out when there is none), and `tags` (the tags of the section, or `[]`).
- The line `Related:` links to the other notes of the vault whose file name has the ticket code of the run, in any folder under `__WORK__` and `__PERSONAL__`: `Related: [[<file name>]], [[<file name>]]`. The program reads the names with `hc exec --on <machine> -- find <dir> -type f -name '*.md'`, without the hidden folders. The line is left out for a run with no ticket code, when no note matches, when the vault is off, and when the names cannot be read.
- The program writes the file `<dir>/<Folder>/<date>-<run id>.md` with `hc file write --on <machine>`. A run has one note file, and each send writes it again.
- The first send saves the path of the file in `vault-note.json` in the run folder. A later spec with another folder writes the same file.
- When: after the report of a round that is done, and with `forge recap`.
- A send never fails a round. A spec with no note, a vault that is off, and a machine that does not answer each give one line of kind `vault` in the log of the round.
- `forge recap [--run <dir>]` prints the note file, then sends it. With the vault off, it prints the note and says that it was not sent. It is refused when the section has no note below its `Folder:` line, and for an agent.
- A spec that was written before the section existed has no `## Vault note`. `forge recap` then starts one agent with the role `spec` and the task `Vault note only:`. The agent reads a copy of the spec and the list of the folders of the vault, and it writes only the lines of the note. The program checks the note, adds the section to `SPEC.md` after `## Decisions`, and sends the note. It waits 10 minutes at most.
- That agent does not start when the vault is off, or when the folders of the vault cannot be read: nothing is written then. A note with no `Folder:` line, with a folder that is not allowed, or with a heading of level 1 or 2 is refused, and `SPEC.md` stays as it was. A note with the `Folder:` line only goes into `SPEC.md`, and nothing is sent: the next `forge recap` does not start the agent again. When `SPEC.md` changed while the agent ran, nothing is written.
- An agent never writes to the vault. Only the program does.
- When the vault is on, the task of the `questions` node and of the `explore` node has the block `Old decisions:`. It names the machine and the folder, and it lists the notes of the vault under `__WORK__` and `__PERSONAL__`. The program reads the list with `hc exec --on <machine> -- find <dir> -type f -name '*.md'`, without the hidden folders. The agent reads a note with `hc file read --on <machine> <dir>/<note>`. A note is a decision of earlier work: it is not a fact about the code, and it is not a rule. When the machine does not answer, the block says so, and the agent goes on without the notes.
- `forge doctor` shows the backup of the vault: the count of the commits of the vault repo that are on no remote yet. The program asks the count with `hc exec --on <machine> -- git -C <dir> rev-list --count HEAD --not --remotes`, only when the vault answers.

## The files for the agents in the vault

The folder `<dir>/agents/` of the vault holds no notes. It has `skills/` (the skills of other repos), `lessons/<workspace>.md` (one file for each workspace, with the name of its folder), and `proposals/` (what the grid proposes).

- The agents read their skills there. So the driver checks the vault before the first agent of each round, and again after each start of the driver: `hc exec --on <machine> -- find <dir>/agents -maxdepth 2 -type f` must list `skills/upstream.json`. It tries 2 times. When the check fails, the round stops with the reason `the homelab is down`, and `forge resume` continues it. With the vault off there is no check.
- The same call lists the lessons. When the workspace of the run has a lessons file, each agent task has its text under `## Lessons of this workspace`.
- `forge handoff` reads the skill `handoff` there. When it cannot, it uses a built-in text.

## Commands

```
forge start <file | text> [--config <file.json>] [--here | --branch <name>] [--base <ref>] [--repo <name[@base]>]... [--explore auto|me|skip] [--until explore|prove|plan|execute] [--space <id>] [--title <text>] [--ref <reference>]... [--no-drive] [--json]   start a run. --config sets the agent, the model, and the effort for the run (the front matter key config: does the same; the flag wins)
forge spec <file | text> [--out <path>] [--ref <reference>]... [--force]   generate SPEC.md directly from a request without creating a run or worktree
forge drive --run <dir>            the driver loop (started by forge, in its own terminal)
forge status [--run <dir>] [--round <n>] [--json]
forge runs [--space <id>] [--json]   every run on this machine. --space lists only the runs that the sidebar shows in that herdr-app space, with their folders
forge followup <run> "<text>" [--start plan] [--target <repo>]... [--explore me|skip] [--until explore|prove|plan|execute] [--ref <reference>]...   --start plan is for a change of the plan only. A run with two entries of one repo needs --target: the repo entries that the follow-up changes
forge refs add <reference>... [--run <dir>]   fetch references into the run (GitHub, Confluence, Jira, https, files, images, or a plain text note)
forge refs list [--run <dir>] [--json]        the references of the run
forge refs refresh <n> [--run <dir>]   fetch one reference again; the new copy gets a new number
forge ask [--run <dir>] "<question>"      the coordinator answers from the state and the log
forge chat [--run <dir>] [--open] [--focus] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]   your own agent in a terminal, with the run as context. The parameters go to the agent, and the chat keeps them for its next start
forge chat-session [--dir <dir>] [--from-env]   the SessionStart hook of the chat: saves the session of the agent in chat.json. --from-env reads FORGE_CHAT_DIR and FORGE_CHAT_PROMPT, and does nothing outside a forge chat
forge grid [--space <id>] [--here | --json] [--open] [--focus] [--cwd <dir>] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]   the one chat of a herdr-app space that has all its runs as context. A live grid is shown again. --here makes the agent in this terminal the grid. --json prints the state and starts nothing. --cwd is the start folder when the space has no run
forge handoff [--run <dir> | --space <id>] [--reset] [--json] [focus text]   with --space, the same for the grid of a space. ask the chat agent for a handoff recap, save it in the references of the run, then clear the chat session so the next forge chat can use another agent. --reset clears the chat state with no recap
forge recap [--run <dir>]          print the vault note of the run (the section "Vault note" of SPEC.md, with its frontmatter), and send it to the decision vault when vault.json is in the forge home. When the spec has no such section and the vault is on, one agent writes the section first
forge rename [--run <dir>] "<title>"   change the title of a run
forge stop [--run <dir>]           stop the driver and the agents of the run. The state stays.
forge resume [--run <dir>] [--note "<text>"] [--raise <F1,F2>] [--accept <N1,N2>] [--fix <N3>] [--until explore|prove|plan|execute]   start the driver again. A stopped round continues, or a round finished early at --until continues to the next step. With --note, the model node and the laws node run again with the note. With --raise, the label of these facts goes from own to outside, and the same nodes run again. With --accept and --fix, you decide each risk of the review: accept it as it is, or make it a new rule that the code must keep.
forge pr add <pull request url>... [--run <dir>]   add a pull request that exists already to a workspace run. The run gets the worktree of its branch, so a later round can commit there and push to that pull request
forge pr remove <pull request url> [--run <dir>] [--force]   take the pull request out of the run and delete its worktree. The pull request and the branch stay
forge pr clean [--run <dir>] [--plan] [--yes] [--force]   delete the worktrees of the merged pull requests of the run and take their entries out of it. The run stays, and each one gets a note in the references. --plan prints the plan as JSON; without --yes nothing is deleted; --force also deletes worktrees with uncommitted changes
forge approve [--run <dir>]        approve the proposed laws of a round that waits for the approval. The round continues.
forge answer [--run <dir>]         continue a round that waits for your answers to the questions of mode me. Write the answers file first.
forge conform [--run <dir>]        run the conformance tests of the run on the code as it is now, for example after a rebase. It starts no round and changes no code. Exit code 1 when a repo does not pass.
forge remove [--run <dir>] [--yes] [--force] [--plan]   stop the run, delete the worktrees forge made for it and the worktrees of its added pull requests, then delete the run folder. A worktree that stays loses its conformance tests. Branches stay. Asks y/N on a terminal; --yes skips the question; --force also deletes worktrees with uncommitted changes; --plan prints the plan as JSON and changes nothing.
forge bend <dir> | forge bend --laws <dir>
forge pbt <law-dir>                run laws/<slug>/pbt.mjs on MODEL.bend and on broken copies of it, and say whether the test is strong
forge doctor                       check hc, configured agents, bend, fast-check, git, whether the decision vault answers, and its backup
forge models                       the model and the effort of each role, from models.json in the forge home
forge models set <role | default> [--model <name | default>] [--effort <level | default>]   change one row of models.json. It holds for every run, from the next agent
forge loops                        the limit of each loop, from loops.json in the forge home
forge loops set <key> <number>     change one number of loops.json. It holds for every run, from its next use
forge settings [--main <dir>] [--json]   the explore default, the models, the loop limits, the test command, and the vault setting
forge slot run [--class light|medium|heavy|ci | --tool <name>] [--label <text>] [--max-wait <duration>] -- <command>...   run a heavy command in the machine-wide queue
forge slot report                  the peak memory of each class, and why jobs waited
```

`<run>` is a run folder or a run id. With no `--run`, forge takes the run of the current folder.

The driver terminal shows a live log. It has a header with the run and the log file of the newest round, then one line per event of that round's `log.jsonl`: the time, the node, the kind, and the text. When the driver starts on a round that already has events, it first prints the last 20 of them. The live log is only a view, and the log file stays the record.

### `forge status --json`

```json
{
  "run": { "id": "", "title": "", "branch": "", "dir": "", "old": false },
  "rounds": [ { "n": 1, "start": "explore", "status": "done", "followup": null } ],
  "round": 1,
  "status": "running | done | stopped",
  "stopReason": "",
  "notice": "",
  "steps": [ { "name": "explore", "status": "waiting | running | done | failed | stopped" } ],
  "nodes": [ { "id": "", "step": "", "kind": "", "title": "", "status": "", "tries": 1, "note": "", "summary": "", "terminal": "", "output": "" } ],
  "edges": [ ["explore", "model"] ],
  "loops": [ { "name": "audit.rounds", "from": "audit", "to": "model", "count": 1, "limit": 2 } ]
}
```

`loops` lists the arrows that go back in the graph, always in this order. `from` and `to` are node kinds. `limit` is the number of `loops.json` for the key with the same name, and 0 for a loop with no limit. An old run has `null`.
- `explore.factRounds`: from `explore` to `fact`. The count is the number of the newest fact round.
- `audit.rounds`: from `audit` to `model`. The count is the number of audit passes that wrote their findings.
- `pbt.repairs`: from `pbt` to `pbt`. The count is the highest number of repairs of one weak test.
- `pbt.returns`: from `pbt` to `model`. The count is how many times a law came back with a counterexample of its random test, over all laws. It has no limit.
- `proof.unverifiedTries`: from `proof` to `proof`. The count is the highest number of UNVERIFIED results of one proof.
- `proof.returns`: from `proof` to `model`. The count is how many times a law came back with a counterexample or an untestable result, over all proofs. It has no limit.
- `plan.proveReturns`: from `plan` to `model`. The count is how many times the plan node sent the round back to the model and the laws.
- `conformance.repairs`: from `tests` to `tests`. The count is how many times the program asked for the repair of a conformance test in the round.
- `fix.tries`: from `checks` to `code`. The count is the highest number of fixes of one failure, of the tests or of the checks.
- `review.proveReturns`: from `review` to `model`. The count is how many times a mismatch of the review ran the model and the laws again. A round from before the count has only the mark `reproved`, which counts as 1.

`note` is the text below the title, for example `2 tries` or `Coordinator: try again, hint: ...`. A fix node does not get its own entry in `nodes`: it counts as a try of the node that it repairs.

`output` is the absolute path of the file that a person reads to see what the node did, or `""` when that file is not there. A node gets its path only when the file exists:
- an agent node: `rounds/<NNN>/out/<node>.md`;
- `questions`: `explore/questions-r1.md`; a `fact` node: its facts file; `explore`: `SPEC.md` when the node is done, else its out file;
- `laws`: `laws/laws.md`; a proof: `laws/<slug>/result.md`; `plan`: `plan.impl.md`;
- `tests`: `rounds/<NNN>/out/tests.md`, which the tests node writes: for each repo the command, the result (passed, failed, or not run with the reason), and the last 60 lines of its output in a code block;
- `checks`: `rounds/<NNN>/out/checks.md`, which the checks node writes: for each repo and each check the command, the result, and the new lines;
- `report`: `rounds/<NNN>/report.md`, also for a stopped round when the file exists.

A click on a finished node in the graph shows its `output` file. Old runs have `""` for every node.

The graph order of the nodes is: `questions`, the fact nodes (by round, then by number), `explore`, `model`, `audit`, `laws`, the PBT nodes, the proofs, `plan`, `setup`, the code nodes (in the order of the plan), `tests`, `checks`, `review`, the commits, `report`. The arrows: `questions` to each fact node; each fact node to `explore`; `explore` to `model`; `model` to `audit`; `audit` to `laws`; `laws` to each PBT node; each PBT node to the proof of its law, or to `plan` when the law has no proof node in the round; each proof to `plan`. `plan` to `setup`; `setup` to each code node with no code dep; each code dep to its node; each code node that no other code node depends on to `tests`; `tests` to `checks`; `checks` to `review`. A round with no checks node goes from `tests` to `review`. Without any fact node, `questions` goes to `explore`.

The Graph tab of the forge window does not draw the arrows of `edges`. It draws a state machine: one box for each node kind in the graph order, also for a kind with no node in the round, an arrow from each kind to the next one, and one arrow that goes back for each entry of `loops`, with its count and its limit. A click on a box with more than one node lists its nodes.

## The machine-wide queue

Parallel agents must not run the machine out of memory together. Every heavy command waits in one queue for the whole machine, not one queue per run.

- **Shims.** `~/.config/forge/shims` comes first in PATH (set in `zshrc/.zshrc`). It holds `pnpm`, `npm`, `npx`, `bun`, `yarn`, `go`, and `docker`. Each one calls `forge slot run --tool <name> -- <real tool> <args>`. `pm` needs no shim, because it calls the real tool by name. When the forge binary is missing, or older than the shim (it may not know `forge slot`; `forge build` fixes that), the shim runs the real tool. A `go` call other than build, install, test, vet, generate, and mod skips forge, so editor tools stay fast. The forge launcher builds with `FORGE_SLOT=off`.
- **Classes.** `forge slot` names the class of a command from the tool and its words: light 1500 MB (go build, test, vet), medium 2500 MB (tests, lint, typecheck), heavy 4000 MB (installs, builds), ci 4000 MB (the driver test run). A command that may never exit, such as a dev server or `go run`, gets no slot. Arguments such as `--watch`, `watch`, and `show-report` give no slot either. A short `-w` counts as watch only for a tool binary, because npm and pnpm use `-w` for a workspace. A test or check command in an interactive terminal gets no slot, because a test runner there may watch the files.
- **Admission.** A job starts at once when no job runs. Else it needs: fewer than 3 jobs, the reserved memory plus its own cost at most 7000 MB, normal memory pressure, at least 2 GB free memory after its cost, and at least 10 GB free disk after the reserved disk and its own. A waiter older than 120 seconds goes first. A job older than 45 minutes no longer reserves anything. A waiter that did not touch its file for 30 seconds, for example a process stopped with Ctrl-Z, is left out. The admit lock waits at most 10 seconds; after that the job runs with no slot.
- **Slots.** Each waiting or running job holds an flock on its own file in `~/.local/state/forge/slots`. A file with no flock belongs to a dead process and is removed. The admit check runs under one shared lock file.
- **Wait limit.** Inside a Claude Bash call (`CLAUDECODE=1`), a job waits at most 90 seconds. Then it exits with code 75 and a `heavy-lock: queued behind '<label>' <n>s (<reason>)` message. Outside Claude, and for the driver, there is no limit.
- **Skips.** `FORGE_SLOT=off` skips the queue for one command. A command inside a slot gets `FORGE_SLOT_HELD=1`, so a nested call does not wait again.
- **Log.** Every wait, admit, done, and give-up is one JSON line in `~/.local/state/forge/slots.jsonl`. `done` has the peak memory of the process tree. `forge slot report` prints, per class, the jobs done, the cost, the p50 and max peak, the jobs that gave up, and why jobs waited.
- **Bash guard.** The Claude hook `bash-guard.sh` denies a dev-server start, and a tool run from `node_modules/.bin` by path. It only denies, so it runs next to the RTK rewrite hook.

## Windows

These herdr-app mods read the JSON output of forge.

- **forge-start**: the start dialog. The request text, the repo or workspace, the explore mode, and the start. Its settings show the model and the effort of each role, read-only.
- **forge-runs**: the list of runs, new and old. Its header has a plus, which opens the start dialog, and a gear, which opens the models dialog.
- **forge-models**: the models dialog. It reads `forge settings --json` and shows one row for `default` and one for each role, with a model cell and an effort cell. A click on a cell steps to its next value: the model names `fable`, `opus`, `sonnet`, `haiku`, a full model name that the file has, and for a role the empty value, which takes the default. Save runs `forge models set` for each changed row, so it writes `models.json` in the forge home. Cancel and Escape write nothing.
- **forge-window**: the run window with 2 tabs, Graph and Pull request, and the list of rounds at the side. With no live chat, the chat area has the button "Start a chat" and, for a run of the new format, a box for claude parameters. The box first shows the parameters that `chat.json` keeps. The button, or Enter in the box, passes the words of the box to `forge chat` after `--`, cut at spaces, so an empty box makes the chat forget its kept parameters.
- **grid**: the tab of the grid of a space. It shows only the chat, as a normal terminal pane. With no live grid, it shows the button "Start a chat". A grid that has its own tab already is shown there. The row "Open Grid" of the + menu (omarchy-new-menu) opens it for the active space, and the row of a live grid in the agents list opens it too. A close of the tab keeps the grid alive.

The graph has 4 areas from left to right, one per step. A node shows its title and its status. A node never moves to another area. The graph shows the newest round. A click on an earlier round shows that round.

## Known limits

- The command check reads only the start of each part between `&&`. A form such as `(git push)`, `/usr/bin/git push`, or `sh -c '...'` is not caught. Agents have the same limit, because their deny rules also match the start of a command.
- A deny rule matches the start of a command. A form such as `git -C <dir> push` or `gh -R <repo> pr create` is not caught.
- The program checks that the mutant proof passes. It cannot check that the mutant law states the break of the law.
- After a model change, the program check of an old proof reuses the mutant model of the earlier model. That mutant can differ from the new model in more than one rule.
- A strong random test says that random inputs did not break the law, and that the script notices at least one broken def. It does not say that the law is true.
- The program cannot check that a script calls `hit()` only for an input that reaches the condition of the law.
- The deny list covers the Edit tool for `run.json`, `round.json`, `proved.json`, `pbt.json`, `refs/`, and `conform/` (the copies of the conformance tests). A shell command can still write them.
- The program checks that a decision named by `none, kept by D<n>` exists in `SPEC.md`. It does not check that the decision really keeps the law.
- A fix node that only creates an untracked file counts as a change, so the review loop does not stop on it.
- A command for the user is refused for an agent by the variable `FORGE_NODE`. An agent that clears the variable inside a shell wrapper is not refused.
- The line `*forgeconf*` is in the ignore file of one user on one machine. The plan check stops a run on a machine without the line. It does not stop a person who adds a conformance test to git by hand, for example with `git add -f`.
- `forge conform` covers only an operation with a conformance test. A law with no table, and an operation that is a conformance gap, have no check after a rebase: only the review of the next round reads their code again.
- The rule that the repo does not change for a conformance test is text for the agents. The program does not check it: the review, and the checks of the repo itself, for example an unused export check on push, are the guards.
- After a merge, nothing checks the laws: the CI of a repo has no conformance test.
- The program checks that a conformance test is at the path of the plan. Only the review checks that the test reads its table and compares each row.
- A kept proof gap gets a new try only when the model or its law changes. No command asks for a new try of one gap.
- The fix node for failing tests decides alone that the code of a conformance test is wrong. The program checks only that the repair changed no file of the repo that git can see: a change of another file that git ignores passes. Only the review checks that the repaired test still runs each row and compares it with the table.
- With the config test command, the program adds no conformance test to the command: the command of the user runs as written.
- A driver that is killed hard, for example with `kill -9` or by a crash of the machine, runs no cleanup. A conformance test can then stay in a worktree. Git still ignores it, so it goes into no commit. The end of the next round, the next `forge conform`, or `forge remove` deletes it.
