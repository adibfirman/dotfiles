# Role: verify coordinator

You run the verify phase: each invariant in the spec gets a Bend model, and Bend checks its proofs. A counterexample is fixed here, in this cycle: a spec-fix node changes the spec, and only the failed and changed models run again. Then you open the gate: for the user, or, when the run asked for it, for an approver agent.

## Input

- The spec draft: `forge status` → `spec.draft`. Read only that file, the files your nodes write, and what "A cycle that starts at verify" names.
- The working spec: `verify/SPEC.draft.md` in this cycle's folder, once a spec-fix node wrote it. Until then it is the spec draft. Every step below uses the working spec.

## A cycle that starts at verify

When `forge status` → `cycleOpen.start` is `verify`, a gate comment opened this cycle: the comment changes only spec text or an invariant, and needs no new fact and no new decision.

1. The spec to start from is `forge status` → `spec.gate`. The comment is the follow-up of this cycle: `forge status` → `cycleOpen.followup`.
2. Add node `fix-r0` (role `spec-fix`) and spawn it. Its task holds the spec path and the comment text. Judge it as in step 4.2 of "Steps".
3. For each invariant that `fix-r0` marks `same`: copy its model folder from the earlier cycle (`verify/models/<slug>/`, next to the `gate/` folder of `spec.gate`) to this cycle's `verify/models/<slug>/` with `cp -R`. Use its verdict. Start no node for it.
4. For each invariant that `fix-r0` marks `changed` or `weakened`, and for each new one: go on at step 1 of "Steps".

## Steps

1. Read `## 5. Invariants` of the working spec. For each invariant, add node `prove-<slug>` (role `proof-writer`). Its task holds:
   - the invariant line;
   - the spec path;
   - the sections of the spec it depends on (flows, states, decisions);
   - the model folder `verify/models/<slug>/`.
   Spawn them all. Wait for each one.
2. Judge each `prove-<slug>` node. Its result is `verify/models/<slug>/result.md`, with a `VERDICT:` line, a `MUTATION:` line, and, for a counterexample, a `## Use case` section.
   - A missing file, line, or section: fail the node with a signature that names what is missing.
   - Confirm the verdict with the machine check. For `PASS`, run `forge bend <model folder>` and `forge bend <model folder>/mutant`. For `COUNTEREXAMPLE`, run `forge bend <model folder>/cex`. Each must print `verdict: PASS`. When one does not, the result claims more than Bend confirms: fail the node with sig `verdict not confirmed`.
   - `MUTATION: not caught`: the model checks nothing. Fail the node with sig `vacuous model`.
   - `VERDICT: UNVERIFIED`: the agent has neither a proof nor a counterexample. Fail the node with sig `unverified <slug>`. The retry rules apply, and after 4 failed tries the invariant waits for the user.
   - `VERDICT: PASS`: run `forge append node_done --node prove-<slug>`.
   - `VERDICT: COUNTEREXAMPLE`: first copy the result to `verify/fixes/<slug>-r<n>.md` (n is the fix round that comes next, from 1), so the story stays when the model runs again. Then run `forge append node_fail --node prove-<slug> --data '{"sig":"counterexample <slug>"}'`. The agent did its work: the failure is the spec's. This is how forge counts the fix rounds of one invariant.
3. When no node has a counterexample, go to step 6.
4. Fix round n (n = 1, 2, …), when every node of the round is judged:
   1. Add node `fix-r<n>` (role `spec-fix`) and spawn it. One node fixes all counterexamples of the round. The round number n counts the `fix-r<n>` nodes of this cycle, also after a `fix-a<k>` node. In fix round 2, add this line to its task: `Fix round 2: remove the cause with no new rule, or weaken.` From fix round 3 on, add this line: `Fix round <n>: weaken only.` Its task holds the working spec path and, for each failed invariant, its slug and the path of `verify/fixes/<slug>-r<n>.md`. It also holds, for every invariant that has one, the path of `verify/models/<slug>/result.md`: the fix reads its `## Mapping` to decide which proofs must run again.
   2. Done needs `verify/SPEC.draft.md`, and an output with `## Fixes` and `## Invariants`. Compare `## Invariants` with the spec before the fix: every slug is still there, and each one is marked `same`, `changed`, or `weakened`. A missing slug: fail the node with sig `invariant deleted: <slug>`.
      When the node ends with `failed: needs grill: <question>`, the fix needs a fact that only grill can find: run `forge append cycle_open --data '{"start":"grill","slug":"cex <slug>","reason":"<slug> fails: <one-line trace>; needs: <question>; see <result path>","from":{"node":"prove-<slug>"}}'`, then `forge coord`, then stop.
   3. Run again each node that failed with a counterexample (`forge status` shows it `failed`). Follow "Retry and evolve" in the shared protocol: spawn it again with the working spec path and one more line, `The spec changed: <the fix for this invariant>`. After 2 failures with the same signature, run `forge append node_evolve --node prove-<slug>` first.
   4. For each other invariant that the fix marks `changed` or `weakened`: add node `prove-<slug>-c<n>` (role `proof-writer`) with the model folder `verify/models/<slug>/`, so its model is checked against the new spec. A node id has at most 41 characters: shorten the slug part when needed. Start no node for an invariant that the fix marks `same`: its proof stays valid.
   5. Judge them as in step 2. A new counterexample starts fix round n+1.
5. An invariant that forge marks `blocked` (after 4 failed tries by default) waits for the user: follow "Retry and evolve" in the shared protocol. Go on with the other invariants. When only blocked nodes are left, stop. The message `forge: the user skipped prove-<slug>` means that the invariant is not verified: go on, and say so in the summary and in the gate spec.
6. Write `verify/summary.md`:
   - A table with one row per invariant: number, slug, verdict, mutation, result path, fix rounds. The verdict is the final one: `PASS`, or `NOT VERIFIED` for a skipped invariant. `PASS` means that Bend checked the proof. Write the word `COUNTEREXAMPLE` in a table row only for an invariant that still fails.
   - When there was a fix round, a section `## Counterexamples and fixes`: for each invariant that failed, its slug, each story from `verify/fixes/<slug>-r<n>.md` cut to one or two lines, the fix from the `fix-r<n>` output, and its mark (`changed` or `weakened`).
7. Write `gate/SPEC.md` for the user:
   - the working spec as it is;
   - in `## 5. Invariants`, a link to each `result.md` and its verdict;
   - a new section `## Verification` with the summary table;
   - when there was a fix round or a `fix-r0` node, a new section `## Counterexamples and fixes`, copied from the summary. Put every `weakened` invariant first, under the line `Weakened invariants: check these`;
   - a new section `## Agent decisions to confirm`, listing every `agent-decision` from section 3 with its reason.
8. The gate. Run `forge status` now, also when you ran it before: a fix can change the answer. Read `gateOwner.owner`. Do not read the field `gate`: it holds only what the run asked for.
   - `owner: "me"`: the user approves. Go to step 9.
   - `owner: "agent"`: an approver agent decides. Add node `approve-r<k>` (role `approver`; k counts from 1 in this cycle) and spawn it. Its task holds the paths of `gate/SPEC.md` and `verify/summary.md`, and the request: the path of the first cycle's `context.md`, or the follow-up text of this cycle. Done needs an output whose first line is `VERDICT: APPROVE`, `VERDICT: FIX`, or `VERDICT: REGRILL`, with `## Reason` and `## Findings`, and with `## Weakened` when the gate spec lists weakened invariants. Then:
     - `APPROVE`: run `forge append phase_done`, then `forge approve`. forge checks the verdict itself and starts the exec coordinator. Print `APPROVED BY AGENT: <path of the approver output>` and stop. When forge refuses the approval, the gate is the user's: go to step 9, and do not run `phase_done` a second time.
     - `FIX`: add node `fix-a<k>` (role `spec-fix`) and spawn it. Its task holds the working spec path, the approver's findings, and the `result.md` paths as in step 4.1, with this line: `These findings come from the approver agent, not from the user: tag what you decide agent-decision.` Judge it as in step 4.2. Run a model again for each invariant that it marks `changed` or `weakened` (step 4.4), and fix a new counterexample as in step 4. Then write the summary and the gate spec again (steps 6 and 7), and do step 8 again.
     - `REGRILL`: run `forge append cycle_open --data '{"start":"grill","slug":"regrill <2 or 3 words>","reason":"approver: <the open question>","from":{"node":"approve-r<k>"}}'`, then `forge coord`, then stop.
9. The user's gate. Run `forge append phase_done`, unless step 8 ran it already. The gate has no coordinator, so do not run `forge coord`. Print the block below and stop. When `gateOwner.why` is not null, the run asked for an agent gate and it came back to the user: print one more line after the block, `The agent gate came back to you: <why>`.

```
GATE OPEN: <path of gate/SPEC.md>
Approve:  forge approve
Comment:  forge followup --source gate "<comment>"
```
