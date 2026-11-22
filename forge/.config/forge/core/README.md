# Core

`core.bend` holds the decisions of the run as three pure functions. Each one takes a snapshot of one phase and returns the actions to take next:

- `grill_next`: the grill phase.
- `verify_next`: the verify phase.
- `exec_next`: the exec phase.

The TypeScript side is `cli/src/core.ts`. It converts the snapshot to Bend values, calls the emitted module, and converts the actions back. A value that the border does not know throws an Error that names the field or the tag.

## Rules

Each function runs the rules in this order. The first rule that gives at least one action wins.

1. A paused snapshot gives `[Wait]`.
2. Judge: a Running node with an outcome gives `JudgeDone` or `JudgeFail`.
3. Triage answers: a Finished triage node that was not used acts on its target.
4. Failed nodes: a triage node or a start, unless a held proof waits.
5. Pending nodes start, up to the cap minus the running nodes. An Impl node waits for every Impl node of a lower wave.
6. The phase rules of the function.
7. `[Wait]` when a node is Pending or Running.
8. `[Stop]`.

A rule that adds a node uses one unit of the budget. When the budget is spent, the rule gives nothing and the next rule applies.

## Check

Run from this folder:

```
BEND_NO_TELEMETRY=1 ~/.bend/bin/bend PROOF.bend --verdict
```

The check prints `ALL PROOFS CHECK` and exits with code 0 when every claim holds. It takes about 90 seconds.

The random check in `cli/test/core-random.test.ts` runs 100,000 snapshots in TypeScript and checks the same laws on each answer.

## Emit

Run from this folder:

```
BEND_NO_TELEMETRY=1 ~/.bend/bin/bend core.bend -o ../cli/src/core.mjs
```

## Laws

| Law | Claim | Check |
|-----|-------|-------|
| L1 | The starts fit in cap minus the running nodes | Bounded claims in Bend, random check in TypeScript |
| L2 | A paused snapshot gives exactly `[Wait]` | Proven for every snapshot in Bend |
| L3 | No action names a blocked node | Bounded claims, random check |
| L4 | Evolve only for a node with same 2 or more | Bounded claims, random check |
| L5 | AddProof only when the laws are OK, every LawGen node is Finished, and the law is not Valid | Bounded claims, random check |
| L6 | verify EndPhase only when every node is Finished and every law is Valid | Bounded claims, random check |
| L7 | The fix kind of AddLawGen follows gen_rounds | Bounded claims, random check |
| L8 | exec AddCommit only when passed and every node is Finished | Bounded claims, random check |
| L9 | exec EndPhase only when a Commit node is Finished and the report is written | Bounded claims, random check |
| L10 | grill EndPhase only when the spec is written and every node is Finished | Bounded claims, random check |
| L11 | exec AddFix only when fix_rounds is below max_fix | Bounded claims, random check |

The bounded claims are in `LAWS.bend`, and each one is proven in `PROOF.bend`. A bounded claim checks its law on every answer of a finite family: node lists of up to two nodes, built from 16 shapes, crossed with the phase inputs.

## Assumptions

The laws hold for every snapshot the driver builds. The checks use these assumptions as preconditions. They are also written in `LAWS.bend`.

- A1. A law with `Valid{n}` or `Stale{n}`, with n above 0, has a Proof node with id n and with that law index.
- A2. A blocked node is Failed.
- A3. When gen_rounds is above 0, a LawGen node exists.
