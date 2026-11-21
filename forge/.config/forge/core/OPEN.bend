import Base
import ./core.bend as C
import ./LAWS.bend as L

# Open general claims: the general forms of laws 1 to 8. None of them is proven yet.
# Helpers come from LAWS.bend, as L.<name>. Law 9 and the bounded check stay in LAWS.bend and PROOF.bend.

# Law 1, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 1. Cap: the start actions fit in cap minus the running nodes.
law cap_starts:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {L.cmp_le(Nat.cmp(L.count_starts(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written})), Nat.sub(cap, C.count_running(nodes)))) == True{} : Bool}

# Law 2, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 2. EndPhase only when every node is Finished.
law end_only_when_finished:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {Bool.or(Bool.not(L.has_kind(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), 11n)), C.all_finished(nodes)) == True{} : Bool}

# Law 3, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 3. AddApprove only when the owner is Agent and every node is Finished.
law add_approve_gate:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {Bool.or(Bool.not(L.has_kind(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), 8n)), Bool.and(L.owner_agent(owner), C.all_finished(nodes))) == True{} : Bool}

# Law 4, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 4. AgentApprove only when the owner is Agent and the verdict is Has{Approved}.
law agent_approve_gate:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {Bool.or(Bool.not(L.has_kind(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), 12n)), Bool.and(L.owner_agent(owner), L.verdict_approved(verdict))) == True{} : Bool}

# Law 5, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 5. AddFix with from_approver false: NoNewRule exactly when fix_rounds = 1, WeakenOnly exactly when fix_rounds >= 2.
law fix_kind_by_rounds:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {L.fix_ok(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), fix_rounds) == True{} : Bool}

# Law 6, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 6. No AddProve for an invariant whose proof is Valid.
law no_prove_when_valid:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {L.prove_ok(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), invs) == True{} : Bool}

# Law 7, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 7. No Start, Evolve, or AddTriage for a blocked node.
law no_start_when_blocked:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {L.blocked_ok(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), nodes) == True{} : Bool}

# Law 8, general form: open. Proven only by the 11 bounded claims in LAWS.bend.
# 8. Evolve only for a node with same >= 2.
law evolve_only_when_same2:
  for +nodes: List<&2, C.Node>
  for +invs: List<&2, C.Inv>
  for +cap: Nat
  for +paused: Bool
  for +owner: C.Owner
  for +verdict: C.Verdict
  for +fix_rounds: Nat
  for +written: Bool
  {L.evolve_ok(C.verify_next(C.MkSnap{nodes, invs, cap, paused, owner, verdict, fix_rounds, written}), nodes) == True{} : Bool}
