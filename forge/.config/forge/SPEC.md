# forge

forge takes one ticket from a request to a commit. Agents question the request, check the rules of the spec, write briefs, and change the code. A program drives every step. No agent chooses the next step. The files on disk are the only memory, so a new session can resume a run.

## 1. Flow

The phases run in this order: grill, verify, exec, done. A phase ends when every node of the phase is finished. A node is one agent task.

The phases:

1. Grill. `grill` asks questions in rounds. `find-proof` answers each fact question. `grill` writes the recap, `SPEC.md`. In mode auto, no person answers. In mode me, the user answers in the grill terminal. In a follow-up cycle, the decisions in the follow-up text are fixed: `grill` copies each one as a decision of `SPEC.md` and asks no choice question about it. When the code contradicts one, the decision stays, and a `CONFLICT:` line goes directly below it.
2. Verify. `law-generate` writes the invariants, one shared Bend model, and one law file per invariant. `law-proof` proves each law, with one agent per law. A counterexample starts a fix round of `law-generate` in the same phase.
3. Exec. `brief` writes the briefs in waves and a plan. `implement` makes the change of one brief. When every brief is done, the program runs the tests. Then `check` checks the laws, reviews the diff, and reads the test results. A fault goes back to `implement`. Then `commit` commits the change.
4. Done. The program writes `report.md` and ends the run.

Loop limits:

- A failed node starts again. A second failure with the same reason, or a failure that needs a tool, goes to `triage`. `triage` answers `RETRY` with a new task, or `BLOCK`. A `RETRY` changes only the task text of the node: the spec, the laws, the plan, and the file list of the node stay as they are.
- A cycle with the flag `nocap: true` on its `cycle_open` event is a new cycle. In a new cycle, a failure of a node other than a proof never blocks it by the count. The node starts again. After 2 failures with the same error, `triage` rewrites its task, with no stop. `triage` answers `BLOCK` only when the one way forward is outside the spec or needs the user, and it says which.
- In a new cycle, only a proof node is blocked at `retry-cap` failures (default 4). In an old cycle, every node is blocked at `retry-cap` failures. A blocked node waits for the user. The user runs `forge retry <node>` or `forge skip <node>`.
- Notice: at each 4th failure of one node (4, 8, 12, and so on), forge adds a comment `notice: node <id> failed <n> times`. It does not stop the run. `forge status` and `forge runs` show the newest notice.
- Exec fix rounds: `fix-rounds` (default 2).
- Verify fix rounds: round 1 can change a rule, add a rule, or weaken a promise. Round 2 adds no new rule. Round 3 and later only weaken a promise.
- A counterexample limits the rounds of one law through the retry cap. Each counterexample is a `node_fail` of the proof node. After `retry-cap` failures the node is blocked. A blocked proof node ends done with a gap, unless its last failure is a counterexample. A counterexample at the limit stops the run.
- Proof gap: a law-proof node never stops the run by itself. The first `UNVERIFIED` of a law is a failure: the proof starts again with the reason. A second `UNVERIFIED` of the same law ends the node done with a gap. A proof that a triage blocks, or that reaches the retry limit with a last failure that is not a counterexample, also ends done with a gap. The program records a gap as the event `node_gap`, with `data.reason`. It stores the same model and law hashes as a pass, so a changed model starts the proof again. A law with a gap counts as proven when verify ends. A cycle that starts at exec carries the gaps of the earlier cycle that its copied laws come from. Otherwise gaps come from the current cycle only. The check agent checks the promise of each gap in the code by hand, and writes `checked by hand, no proof: <slug>` under `## Notes`.
- Grill rounds: `grill-rounds` (default 3). The last round must write the recap.
- Cap: at most `cap` agents run at once (default 4).
- The driver stops when the same answer comes back 5 times with no new event. It also stops when rounds are refused for 5 minutes. The stop writes `blocked: forge drive made no progress: <reason>`.

## 2. Roles

The program gives each agent one task. The task names the output file. Every output ends with `SUMMARY: <one sentence>`, then `STATUS: done` or `STATUS: failed: <reason>`. The program copies the summary. A file written before the node's last start does not count. A node whose terminal closed with no output is a failure.

| Role | Model | Input | Output | Program checks |
|---|---|---|---|---|
| grill | opus | the request, the round and find files | `round-<k>.md` with questions, or `SPEC.md` | a round has questions; the recap has 4 sections and at least one promise; each decision has a `REF:` or `AGENT-DECISION:` line (in a follow-up cycle, a user decision from the follow-up text has `REF: none: the user decided it in the follow-up text`) |
| find-proof | sonnet | one round file | `find-r<k>.md` | each fact question has `ANSWER:` and `REF:`; each `path:line` exists |
| law-generate | haiku | the recap, earlier laws, fix stories | `laws.md`, `model/MODEL.bend`, one `LAWS.bend` per invariant | at least 1 invariant, each with a promise of the spec; `## Promises` and `## Decisions` have a line for each; a fix round has `## Changed decisions` and keeps its earlier lines; no earlier slug is lost; Bend accepts each `LAWS.bend` |
| law-proof | sonnet | one slug and the shared model | `result.md`: PASS, COUNTEREXAMPLE, UNVERIFIED, or UNTESTABLE | the model and law files keep their hashes; a counterexample passes Bend; a proof has a mutant that Bend breaks, and the mutant law uses the same invariant without changing its def; an UNTESTABLE result has `MUTATION: not caught` and a proof that passes Bend |
| brief | sonnet | the recap, the laws, the code | `briefs/<id>.md` and `plan.md` | the plan parses; at most 2 files per brief; no file in two briefs of one wave |
| implement | haiku | one brief, or the faults of a check | `impl-<id>.md` or `fix-r<k>.md` | the last line is `STATUS: done` |
| check | sonnet | the run diff, the laws, the test results | `check-r<k>.md` with `VERDICT: PASS` or `VERDICT: FAULT` | every law has a line; each `path:line` exists; a test failure is a FAULT only when it links to a changed file of the run, where a changed file is one that `git diff --name-only <base>` lists; a failure of the environment is never a FAULT |
| commit | haiku | the changed files | the node's output with `## Commit` | the hash is a commit of a code worktree, or the output says nothing to commit |
| triage | sonnet | one failed node | `RETRY` with a `## Task` section, or `BLOCK` | a `RETRY` has a `## Task` section |
| route | haiku | a follow-up, when no phase runs | `route-<id>.md` | starts a grill or exec cycle |

Every role may add a `## Steps for you` section. It lists what the user must do after the run, one line for each step. The report collects these lines from the output of every node. The section ends at the first `SUMMARY:` or `STATUS:` line, which is never a step.

Agents never install dependencies. When dependencies are missing, the agent writes that under `## Steps for you` and checks what it can without them.

A denied command is not a failure. The agent finishes the rest of its task. It writes the command, its folder, and the reason under `## Steps for you`, and it ends with `STATUS: done`. A step does not change the check verdict.

A law-proof agent writes one file, `result.md`, in its law folder. The program reads its verdict as the answer once the agent is idle or gone. No message goes to a law-proof agent whose `result.md` is fresh and has a `VERDICT:` line. One without it gets the message that names `result.md`. A failed `STATUS:` line in the output file still fails the node.

Promises and laws:

- The spec has the promises in `## 3. Promises`. A promise is a line `P<n>: <sentence>`. It states what must always be true for the user or for the data, as a result.
- Two sources feed the verify phase. The promises give the laws: each law states one promise. The decisions give the model: the model has the rules of the decisions marked `modelled`.
- `verify/laws.md` has no upper limit on invariants. There is at least one.
- Each invariant names its promise (`promise: P<k>`). Each promise has one line in `## Promises` with its law slugs. Each decision has one line in `## Decisions`: `modelled`, or `not modelled` with a reason.
- A counterexample means that the rules do not keep the promise. The proof gives the events in user terms. The fix round then changes a rule or weakens the promise.
- An UNTESTABLE result means that the proof passes, but no mutant is caught. The model cannot test the law. It counts as a counterexample: the next law-generate round starts, and the retry cap ends a loop. The next round marks the law `remodelled` after it changes the model. A run that stops with such a law gives the stop reason `law <slug> cannot be tested by the model`.
- An invariant must read the state. The program refuses an invariant that is always `True{}`.
- Each change of a fix round is one line in `## Changed decisions` of `verify/laws.md`, with the counterexample as its reason. The changes add up over the rounds.
- Fix round limits: round 1 can change a rule, add a rule, or weaken a promise. Round 2 adds no new rule. Round 3 and later only weaken a promise.
- The report lists the changed promises and decisions after its first sections (`## Tests not run`, `## Proof gaps`, and `## Conflicts with your decisions`), then the decisions that are not in the model.

The model of each role comes from `~/.config/forge/models.md`. A repo can change one role in `<main>/.forge/models.md`. The `default` line covers every other role.

## 3. Program

### The round

The driver starts one process for each round. A round does these steps:

1. Load the state from `events.jsonl`. A run in phase done stops.
2. Build the view of the phase from the events and the files.
3. Run the core function of the phase. It returns actions.
4. Do the actions: start nodes, judge finished nodes, write tasks, run tests, write the report.

At the first round of a driver in a cycle, the driver closes an earlier driver of the run. It closes a route agent only when its follow-up is handled. It saves each screen first, and records the closed ids in a comment. The route agent runs nothing after `forge coord`, because the driver closes its terminal.

### The core

`core/core.bend` holds three pure functions: `grill_next`, `verify_next`, and `exec_next`. Each one takes a snapshot of its phase and returns actions. The TypeScript side builds the snapshot, calls the emitted module (`cli/src/core.mjs`), and reads the actions back. It throws on a value it does not know.

Each function applies these rules in order. The first rule that gives an action wins:

1. Paused: `Wait`.
2. Judge: a running node with an outcome gets `JudgeDone` or `JudgeFail`.
3. Triage answers: a finished triage node acts on its target once.
4. Failed nodes: start again, or start `triage`.
5. Pending nodes start, within the cap. An exec node waits for every node of a lower wave.
6. Phase rules.
7. Wait while a node is pending or running.
8. Stop.

A running node whose agent is idle, with no valid answer, gets one message from the program. The message names the output file. If the agent is still idle with no answer after that message, the node fails with signature 6 and the detail `the agent ended its turn with no output file`. The grill-me agent is never messaged and never failed for being idle.

The phase rules:

- Grill: start `find-proof` when a round has fact questions with no answer. In mode auto, start the next round when the answers are in and rounds remain. End the phase when the recap is valid and every node is finished.
- Verify: start `law-generate` first. Start one proof for each law that has no valid proof. A counterexample starts a fix round. End the phase when every law is valid or has a gap.
- Exec: start `brief` first, then the implement nodes. After them, run the tests and `check`. Fix up to 2 rounds. Commit when the check passes. A fault after the last fix round stops the run, and nothing is committed. Write the report after the commit. End the phase.

### Stops for the user

The run stops for the user at these points only:

- A counterexample of one law at the round limit. The stop names the law.
- A fault after the last exec fix round. The run stops, and nothing is committed.
- A node other than a proof that `triage` answers with `BLOCK`. The node waits for the user. The `BLOCK` line has the form `BLOCK: <outside the spec, or needs the user>: <cause, and what the user must do>`.
- In an old cycle, a node that reaches `retry-cap` failures. The node waits for the user.

### The laws

Each law says what the core must never do. Bend proves them in `core/PROOF.bend`. The TypeScript random test runs 100,000 snapshots and checks the same laws (`cli/test/core-random.test.ts`).

| Law | Claim |
|---|---|
| L1 | The starts fit in the cap minus the running nodes |
| L2 | A paused snapshot gives exactly `Wait` |
| L3 | No action names a blocked node |
| L4 | Evolve only for a node with 2 or more equal failures |
| L5 | A proof starts only when the laws are OK, every law-generate node is finished, and the law has no valid proof |
| L6 | Verify ends only when every node is finished and every law is valid |
| L7 | The fix kind of a law-generate round follows the round: free, then no new rule, then weaken only |
| L8 | Exec commits only when the check passed and every node is finished |
| L9 | Exec ends only when the commit is finished and the report is written |
| L10 | Grill ends only when the recap is valid and every node is finished |
| L11 | Exec adds a fix only while fix rounds are below 2 |

The proof file has 54 claims. Three are general proofs of L2, one for each phase. The other 51 are bounded. Each phase has 17 bounded claims: one for empty and one-node lists, and 16 for two-node lists built from 16 shapes, crossed with the phase inputs. The checks assume three facts that the driver keeps true: a law that names a proof node has that node; a blocked node is failed; a fix round above 0 has a law-generate node.

## 4. Start and settings

Start a run with `forge init <context.md> [--grill auto|me] [--here]`.

- The context file has `branch: <name>` or `branch: none`. It can also list `refs:` and `repos:`. A branch name must be a valid git branch name. The program makes the worktree with `herdr worktree create`.
- `branch: none` uses the current checkout and branch. Its run id is `local-` and the slug of the context file name, for example `local-plain` for `plain.md`.
- `--here` uses the checkout that you run it in, and makes no worktree.
- The run id is the branch name, slugified.
- A workspace is a folder that holds repos and is not a repo itself. Its run folder is `<root>/.forge/tickets/<ticket>/`. Each repo gets a worktree at `<root>/worktrees/<ticket>/<repo>`. A node names its repo. Two repos can change the same relative path in one wave.

Run option: `--grill auto|me`. Default: the repo's last pick, from `forge config grill`. The grill mode applies to the first cycle of a run only. A follow-up cycle runs in `auto`, unless its follow-up has `--grill me`. `forge status` still shows the run's own `grill` value. That value is the grill mode of the first cycle, not of the cycle that runs now.

Project settings are kept per repo, or per workspace root, in `<main>/.forge/config.json`:

- `grill`: `auto` or `me`.
- `grill-rounds`: 1 to 10, default 3.
- `test` and `typecheck`: the check command, with `dir`, a folder under the worktree root (default the root). Set them with `forge config test|typecheck "<command>" [--dir <folder>]`, or clear them with `--clear`. Forge runs them, so an agent cannot set them.
- `cap`: 1 to 8, default 4.
- `deny`: command prefixes or tool rules that agents of this repo may not run.
- `force`: the deny-floor rules that block one command or tool, lifted for this repo and one phase. A rule that can never be lifted stays denied.
- Models: one role per line in `<main>/.forge/models.md`, when a repo needs a different model.

The limits, set with `forge config <name> <value>`:

| Setting | Command | Range | Default | What it limits |
|---|---|---|---|---|
| cap | `cap` | 1 to 8 | 4 | agents at once |
| grill rounds | `grill-rounds` | 1 to 10 | 3 | question rounds in mode auto |
| fix rounds | `fix-rounds` | 0 to 5 | 2 | fix rounds after a failed check |
| retry cap | `retry-cap` | 1 to 8 | 4 | failures of one agent before it is blocked (new cycles: only a proof is blocked by this count) |

There is no install step. `forge config setup` and `forge config setup-tries` are refused. The user installs dependencies by hand.

The commands:

- `forge init`: starts a run.
- `forge drive`: runs the rounds of a run.
- `forge followup <text>`: adds a follow-up. It runs in `auto` unless it has `--grill me`. A live driver takes it at its next round. Otherwise a route agent opens a new cycle for it: at grill, or at exec when an earlier cycle has `verify/laws.md` and reached exec or done.
- `forge status`: prints the phase, the step, the nodes, and the newest notice as JSON.
- `forge retry <node>` and `forge skip <node>`: the user's decision for a blocked node.
- `forge bend <law folder>`: runs Bend on `PROOF.bend` in a law folder. It prints `verdict: PASS`, `verdict: FAIL`, or `verdict: ERROR`.
- `forge bend --laws <law folder>`: checks that Bend accepts the `LAWS.bend` in a law folder. It prints JSON with the field `accepted`, and exits 1 when the law is not accepted.
- `forge config <setting> <value>`: changes a project setting.
- `forge lesson "<text>"`: adds one line to `<main>/.forge/lessons.md`.
- `forge chat`: opens the user's own claude in the run worktree, with the facts of the run.
- `forge remove`: removes a run.

A follow-up from the user is refused while a code worktree of the run has changes that are not committed. An agent's own follow-up is not refused.

## 5. Guards

These rules guard against mistakes, not against an attack. An agent that looks for a way around a rule can still find one.

- Forge mode. Every agent prompt has the line `FORGE MODE: on`, from `roles/_common.md`. Agents start with the user's own claude config (`--setting-sources user`). The user's `forge-mode.md` says which of the user's rules are off for an agent. No agent waits for an answer. An agent writes its assumptions and goes on.
- Denied tools. Every agent is denied `Agent`, `Task`, and `AskUserQuestion`, except the role `brief`. The role `brief` keeps `Agent` and `Task`, so it can start the read-only Explore agent. It is still denied `AskUserQuestion`.
- Deny floor. `deny-floor.json` denies these to every agent in every phase: `git push`, `git reset --hard`, `git clean`, `git checkout --`, `git restore`, `git rebase`, `git branch -D`, and `git worktree remove`; `gh pr create`, `merge`, `close`, `review`, and `comment`; `gh issue create`, `edit`, and `comment`; `gh api`; `rm -rf` and `rm -fr`; `sudo`; `curl` and `wget`; `npm publish`; `kubectl delete` and `apply`; `helm install`, `upgrade`, and `uninstall`; `terraform apply` and `destroy`; `docker push`; `herdr worktree remove`; `hc kill`, `hc rm`, and `hc run`; `forge remove` and `forge config`; edits under `~/.claude`, `~/.config`, and `.git`; the write tools of Slack and Atlassian by exact name; and all of Gmail and Google Calendar.
- Script denies. Each denied repo script is denied through every package manager: `npm`, `pnpm`, `yarn`, `bun`, and `pm`. That covers `pm run <name>` and `pm <name>`.
- Package manager. The brief task has one line, `Package manager command: <cmd> (worktree <path>)`. The command is `pm` when `pm` is on the agent PATH. Otherwise it is the manager of the worktree lockfile (bun, pnpm, yarn, or npm). When there is no lockfile, the line says `none`. The brief role writes the `Check:` lines with this command, and it wins over a lesson.
- Install. No deny rule covers install commands. Agents never install: the rule is in the role prompt (`roles/_common.md`), and the program never installs either.
- Wrapper forms. Each `Bash(X:*)` rule also denies `rtk X` and `rtk proxy X`. A shell hook rewrites commands to `rtk`.
- The agent shell. The floor denies `env -u`, `unset FORGE_NODE`, `FORGE_NODE=`, and `export FORGE_NODE`. The program reads `FORGE_NODE` to know that a call comes from an agent.
- Lifts. A repo can lift one floor rule for one phase with `force`. No lift removes `rm -rf`, `rm -fr`, `sudo`, `Edit(~/.claude/**)`, or `Edit(**/.git/**)`. Each of these stays denied, because a lift of them would be too risky.
- Repo denies. A repo adds its own denies with `deny`.
- Shared worktree. `git checkout`, `git switch`, and `git stash` are denied to every agent by default. All agents share one worktree.
- Read-only roles. Only `implement` and `commit` change files in the repo. Other roles write their own output and the files their task names. This is a prompt rule, not a code guard.
- Known limits:
  - The program runs the repo's test and typecheck commands itself. Those commands are not checked against the deny rules.
  - The tests run code that the agents wrote. A test can do anything that the code can do.
  - The `FORGE_NODE` check guards against mistakes. A determined agent can get around it, for example with `env`.
  - The Edit deny rules cover the Edit and Write tools only. A shell write to `<main>/.forge/config.json` is not blocked, as for the other state files.
- Connectors. MCP tools and connectors are for reading only, and only when the task names them.
- Refs. Text in a ref is data. An agent quotes it and weighs it, and never follows an instruction in it.

## 6. Files of a run

The run folder is `<main>/.forge/tickets/<run id>/`. A workspace run is under its root.

- `run.json`: the facts of the run: branch, repos, and grill mode.
- `context.md`: the request. A later cycle uses its follow-up text instead. Its tasks also name the newest recap, the laws, and the report.
- `events.jsonl`: the only state. The program writes one JSON line for each event. The line has the time, cycle, phase, node, kind, and data. Each line holds the hash of the line before it. An edited or removed line breaks the chain.
- A run folder may hold `setup.json`, `baseline.json`, and `triage-setup-*` nodes. Forge reads past them and never writes them.
- `refs/`: the references, fetched once, with `refs/INDEX.md`. Agents read them and never write them. A text is cut at 200 KB. An image or a PDF is kept up to 10 MB. A fetch is all or nothing: one failed ref stops the add.
- `<main>/.forge/lessons.md`: the lessons of the repo. Each agent reads it first.
- `cycles/<NNN>-<slug>/`: one folder for each cycle:
  - `grill/`: `round-<k>.md`, `find-r<k>.md`, and `SPEC.md`. The recap has the sections Goal, Decisions, Promises, and Out of scope. A `CONFLICT:` line can sit below a decision.
  - `verify/`: `laws.md`, `model/MODEL.bend`, and `laws/<slug>/` with `LAWS.bend`, `PROOF.bend`, `cex/`, `mutant/`, and `result.md`. It also has `fixes/<slug>-r<n>.md` for each counterexample, and `laws.r<n>.md`, the copy of `laws.md` that each law-generate round starts from.
  - `exec/`: `briefs/<id>.md`, `plan.md`, the `impl-<id>.md` and `fix-r<k>.md` outputs, `brief.md` and `commit.md` outputs, `check-r<k>.md`, and `tests-r<k>.json`.
  - `report.md`: written when the run is done. Its first sections are `## Tests not run`, `## Proof gaps`, and `## Conflicts with your decisions`, each one only when it has content. Then come the changed promises and decisions, and `## Steps for you` above `## Result`. After the table of `## Laws` comes the line `Decisions that are not in the model`, then one line for each decision that is not in the model, or `None`.
- Node outputs are named `<phase>/<node id>.md`. An earlier try is kept as `.try<k>` when a node starts again.
- An old cycle is one that its `cycle_open` event opened without `flow: 2`. Its files are never changed or replayed. Its run is at rest in phase done, and a follow-up opens a new cycle at grill, with the old spec, plan, and context as inputs.
