# Core

`core.bend` holds the decisions of the verify phase as one pure function, `verify_next`.
Given a snapshot of the run, it returns the list of actions to take next.

## Check

Run from this folder:

```
BEND_NO_TELEMETRY=1 ~/.bend/bin/bend PROOF.bend --verdict
```

The check prints `ALL PROOFS CHECK` and exits with code 0 when every claim holds.
It takes about 10 seconds.

## Emit

Run from this folder:

```
BEND_NO_TELEMETRY=1 ~/.bend/bin/bend core.bend -o ../cli/src/core.mjs
```

## Laws

| Law | Claim | Status |
|-----|-------|--------|
| 1 | Starts fit in cap minus the running nodes | Bounded only |
| 2 | EndPhase only when every node is Finished | Bounded only |
| 3 | AddApprove only for an Agent owner with every node Finished | Bounded only |
| 4 | AgentApprove only for an Agent owner with an Approved verdict | Bounded only |
| 5 | Fix kind follows fix rounds (NoNewRule at 1, WeakenOnly at 2 or more) | Bounded only |
| 6 | No AddProve for an invariant whose proof is Valid | Bounded only |
| 7 | No Start, Evolve, or AddTriage for a blocked node | Bounded only |
| 8 | Evolve only for a node with same 2 or more | Bounded only |
| 9 | When paused, the answer is exactly [Wait] | General (proven) |

## Bounded family

The bounded claims check laws 1 to 8 on a finite family. The family is:

- Node lists of length 0 to 2. There is 1 empty list, 10 single-node lists, and 100 two-node lists.
- The nodes come from 10 fixed shapes. Ids are 1 and 2.
- Three invariant sets: one Valid proof, no proof, and one Stale proof.
- Caps 0, 1, and 2.
- Owners: Me and Agent.
- Verdicts: none, Approved, and SendFix.
- Fix rounds 0, 1, and 2.
- Written true and false.

That is 324 snapshots per node list, and 35,964 snapshots in total.
The 11 claims split this family: one for the empty list and the single-node lists, and one per first shape for the two-node lists.

## Open claims

`OPEN.bend` holds the general forms of laws 1 to 8. They are not proven yet.
