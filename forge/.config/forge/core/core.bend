import Base

# ---------------------------------------------------------------------------
# Types. Constructor names are global, so each one has a unique prefix.
# ---------------------------------------------------------------------------

type Role is Data:
  RProve{}
  RFix{}
  RApprove{}
  RTriage{}

type Status is Data:
  SPend{}
  SRun{}
  SFail{}
  SFin{}

type Outcome is Data:
  OWait{}
  OPass{}
  OCex{}
  OFixOk{}
  ONeedsGrill{}
  OApproved{}
  OSendFix{}
  ORegrill{}
  ORetry{}
  OGiveUp{}
  OBroken{sig: Nat}

type Node is Data:
  MkNode{id: Nat, role: Role, inv: Nat, target: Nat, status: Status, outcome: Outcome, fails: Nat, same: Nat, blocked: Bool, used: Bool}

type Proof is Data:
  PNone{}
  PValid{node: Nat}
  PStale{node: Nat}

type Inv is Data:
  MkInv{idx: Nat, proof: Proof}

type Owner is Data:
  WhoMe{}
  WhoAgent{}

type Verdict is Data:
  VNone{}
  VHas{outcome: Outcome}

type Snap is Data:
  MkSnap{nodes: List<&2, Node>, invs: List<&2, Inv>, cap: Nat, paused: Bool, owner: Owner, verdict: Verdict, fix_rounds: Nat, written: Bool}

type FixKind is Data:
  FKFree{}
  FKNoNewRule{}
  FKWeakenOnly{}

type Act is Data:
  AJudgeDone{node: Nat}
  AJudgeFail{node: Nat, sig: Nat}
  AEvolve{node: Nat}
  ABlock{node: Nat}
  AStart{node: Nat}
  AAddProve{inv: Nat}
  AAddFix{kind: FixKind, from_approver: Bool}
  AAddApprove{}
  AAddTriage{target: Nat}
  AWrite{}
  AEndPhase{}
  AAgentApprove{}
  AOpenGate{}
  ARegrill{}
  AWait{}
  AStop{}

type Found is Data:
  Hit{node: Node}
  Miss{}

# ---------------------------------------------------------------------------
# Small predicates
# ---------------------------------------------------------------------------

def nat_if(b: Bool, r: Nat) -> Nat:
  match b:
    case True{}:
      1n+r
    case False{}:
      r

def nat_ge2(n: Nat) -> Bool:
  match n:
    case 0n:
      False{}
    case 1n+p:
      match p:
        case 0n:
          False{}
        case 1n+q:
          True{}

def fix_kind(fr: Nat) -> FixKind:
  match fr:
    case 0n:
      FKFree{}
    case 1n+p:
      match p:
        case 0n:
          FKNoNewRule{}
        case 1n+q:
          FKWeakenOnly{}

def st_active(s: Status) -> Bool:
  match s:
    case SPend{}:
      True{}
    case SRun{}:
      True{}
    case SFail{}:
      False{}
    case SFin{}:
      False{}

def st_run(s: Status) -> Bool:
  match s:
    case SRun{}:
      True{}
    case SPend{}:
      False{}
    case SFail{}:
      False{}
    case SFin{}:
      False{}

def st_pend(s: Status) -> Bool:
  match s:
    case SPend{}:
      True{}
    case SRun{}:
      False{}
    case SFail{}:
      False{}
    case SFin{}:
      False{}

def st_fail(s: Status) -> Bool:
  match s:
    case SFail{}:
      True{}
    case SPend{}:
      False{}
    case SRun{}:
      False{}
    case SFin{}:
      False{}

def st_fin(s: Status) -> Bool:
  match s:
    case SFin{}:
      True{}
    case SPend{}:
      False{}
    case SRun{}:
      False{}
    case SFail{}:
      False{}

def is_triage(r: Role) -> Bool:
  match r:
    case RTriage{}:
      True{}
    case RProve{}:
      False{}
    case RFix{}:
      False{}
    case RApprove{}:
      False{}

def is_fix(r: Role) -> Bool:
  match r:
    case RFix{}:
      True{}
    case RProve{}:
      False{}
    case RApprove{}:
      False{}
    case RTriage{}:
      False{}

def is_prove(r: Role) -> Bool:
  match r:
    case RProve{}:
      True{}
    case RFix{}:
      False{}
    case RApprove{}:
      False{}
    case RTriage{}:
      False{}

def outcome_waiting(o: Outcome) -> Bool:
  match o:
    case OWait{}:
      True{}
    case _:
      False{}

def outcome_needs_grill(o: Outcome) -> Bool:
  match o:
    case ONeedsGrill{}:
      True{}
    case _:
      False{}

def is_cex(r: Role, o: Outcome) -> Bool:
  match r o:
    case RProve{} OCex{}:
      True{}
    case _ _:
      False{}

# Pairs that give JudgeDone.
def is_done_pair(r: Role, o: Outcome) -> Bool:
  match r o:
    case RProve{} OPass{}:
      True{}
    case RFix{} OFixOk{}:
      True{}
    case RFix{} ONeedsGrill{}:
      True{}
    case RApprove{} OApproved{}:
      True{}
    case RApprove{} OSendFix{}:
      True{}
    case RApprove{} ORegrill{}:
      True{}
    case RTriage{} ORetry{}:
      True{}
    case RTriage{} OGiveUp{}:
      True{}
    case _ _:
      False{}

def is_start_act(a: Act) -> Bool:
  match a:
    case AStart{n}:
      True{}
    case AAddProve{i}:
      True{}
    case AAddFix{k, f}:
      True{}
    case AAddApprove{}:
      True{}
    case AAddTriage{t}:
      True{}
    case AJudgeDone{n}:
      False{}
    case AJudgeFail{n, s}:
      False{}
    case AEvolve{n}:
      False{}
    case ABlock{n}:
      False{}
    case AWrite{}:
      False{}
    case AEndPhase{}:
      False{}
    case AAgentApprove{}:
      False{}
    case AOpenGate{}:
      False{}
    case ARegrill{}:
      False{}
    case AWait{}:
      False{}
    case AStop{}:
      False{}

# ---------------------------------------------------------------------------
# Node and list helpers
# ---------------------------------------------------------------------------

# Active: Running, or Pending and not blocked.
def node_active(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, +status, outcome, fails, same, +blocked, used}:
      Bool.or(st_run(status), Bool.and(st_pend(status), Bool.not(blocked)))

def node_fail(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      st_fail(status)

def node_fin(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      st_fin(status)

def node_run(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      st_run(status)

def any_active(nodes: List<&2, Node>) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{n, t}:
      Bool.or(node_active(n), any_active(t))

def any_failed(nodes: List<&2, Node>) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{n, t}:
      Bool.or(node_fail(n), any_failed(t))

def all_finished(nodes: List<&2, Node>) -> Bool:
  match nodes:
    case Nil{}:
      True{}
    case Con{n, t}:
      Bool.and(node_fin(n), all_finished(t))

def count_running(nodes: List<&2, Node>) -> Nat:
  match nodes:
    case Nil{}:
      0n
    case Con{n, t}:
      nat_if(node_run(n), count_running(t))

def node_is_fix_needs_grill(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      Bool.and(is_fix(role), Bool.and(st_fin(status), outcome_needs_grill(outcome)))

def any_fix_needs_grill(nodes: List<&2, Node>) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{n, t}:
      Bool.or(node_is_fix_needs_grill(n), any_fix_needs_grill(t))

# Does a node with this id exist and sit at the first match?
def node_id_is(n: Node, id: Nat) -> Bool:
  match n:
    case MkNode{nid, role, inv, target, status, outcome, fails, same, blocked, used}:
      Nat.is_eq(nid, id)

def find_pick(hit: Bool, n: Node, rest: Found) -> Found:
  match hit:
    case True{}:
      Hit{n}
    case False{}:
      rest

def find_node(nodes: List<&2, Node>, +id: Nat) -> Found:
  match nodes:
    case Nil{}:
      Miss{}
    case Con{+n, t}:
      find_pick(node_id_is(n, id), n, find_node(t, id))

# Found node: fail, not blocked.
def node_fail_unblocked(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      Bool.and(st_fail(status), Bool.not(blocked))

def node_same2(n: Node) -> Bool:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      nat_ge2(same)

def found_usable(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      node_fail_unblocked(n)
    case Miss{}:
      False{}

def found_same2(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      node_same2(n)
    case Miss{}:
      False{}

def found_fin(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      node_fin(n)
    case Miss{}:
      False{}

def node_finished_by_id(nodes: List<&2, Node>, +id: Nat) -> Bool:
  found_fin(find_node(nodes, id))

# Is there an active Triage node, or a Finished unused one, that judges this id?
def triage_skips_one(n: Node, +id: Nat) -> Bool:
  match n:
    case MkNode{nid, role, inv, target, +status, outcome, fails, same, +blocked, +used}:
      Bool.and(is_triage(role), Bool.and(Nat.is_eq(target, id), Bool.or(Bool.or(st_run(status), Bool.and(st_pend(status), Bool.not(blocked))), Bool.and(st_fin(status), Bool.not(used)))))

def has_triage_skip(nodes: List<&2, Node>, +id: Nat) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{n, t}:
      Bool.or(triage_skips_one(n, id), has_triage_skip(t, id))

# ---------------------------------------------------------------------------
# Invariant and proof helpers
# ---------------------------------------------------------------------------

def inv_proof(+iv: Inv) -> Proof:
  match iv:
    case MkInv{idx, proof}:
      proof

def inv_idx_is(iv: Inv, idx: Nat) -> Bool:
  match iv:
    case MkInv{ii, proof}:
      Nat.is_eq(ii, idx)

def proof_pick(hit: Bool, +iv: Inv, rest: Proof) -> Proof:
  match hit:
    case True{}:
      inv_proof(iv)
    case False{}:
      rest

def proof_of(invs: List<&2, Inv>, +idx: Nat) -> Proof:
  match invs:
    case Nil{}:
      PNone{}
    case Con{+iv, t}:
      proof_pick(inv_idx_is(iv, idx), iv, proof_of(t, idx))

def proof_valid_for(+p: Proof, +id: Nat) -> Bool:
  match p:
    case PValid{x}:
      Nat.is_eq(x, id)
    case PStale{x}:
      False{}
    case PNone{}:
      False{}

def proof_stale_for(+p: Proof, +id: Nat) -> Bool:
  match p:
    case PStale{x}:
      Nat.is_eq(x, id)
    case PValid{x}:
      False{}
    case PNone{}:
      False{}

def proof_is_valid(p: Proof) -> Bool:
  match p:
    case PValid{x}:
      True{}
    case PStale{x}:
      False{}
    case PNone{}:
      False{}

def proof_needs_prove(+p: Proof, +nodes: List<&2, Node>) -> Bool:
  match p:
    case PNone{}:
      True{}
    case PValid{x}:
      False{}
    case PStale{x}:
      node_finished_by_id(nodes, x)

def all_inv_valid(invs: List<&2, Inv>) -> Bool:
  match invs:
    case Nil{}:
      True{}
    case Con{iv, t}:
      Bool.and(proof_is_valid(inv_proof(iv)), all_inv_valid(t))

# Rule 7 test for one node: a failed, unblocked Prove node with a Cex outcome and a Valid proof of its own id.
def rule7_node(n: Node, +invs: List<&2, Inv>) -> Bool:
  match n:
    case MkNode{+id, +role, +inv, target, status, outcome, fails, same, blocked, used}:
      Bool.and(is_prove(role),Bool.and(st_fail(status), Bool.and(Bool.not(blocked), Bool.and(is_cex(role, outcome), proof_valid_for(proof_of(invs, inv), id)))))

def any_rule7(nodes: List<&2, Node>, +invs: List<&2, Inv>) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{n, t}:
      Bool.or(rule7_node(n, invs), any_rule7(t, invs))

# ---------------------------------------------------------------------------
# Action list helpers
# ---------------------------------------------------------------------------

def act_app(xs: List<&2, Act>, ys: List<&2, Act>) -> List<&2, Act>:
  match xs:
    case Nil{}:
      ys
    case Con{h, t}:
      h <> act_app(t, ys)

# First list if it has an action, else the second.
def pick(+a: List<&2, Act>, b: List<&2, Act>) -> List<&2, Act>:
  match a:
    case Nil{}:
      b
    case Con{h, t}:
      a

def nat_pos(n: Nat) -> Bool:
  match n:
    case 0n:
      False{}
    case 1n+p:
      True{}

# Gate on a Bool: keep the list if the Bool is True.
def gate_list(b: Bool, xs: List<&2, Act>) -> List<&2, Act>:
  match b:
    case True{}:
      xs
    case False{}:
      Nil{}

# Choose one of two lists by a Bool.
def choose_list(b: Bool, +yes: List<&2, Act>, no: List<&2, Act>) -> List<&2, Act>:
  match b:
    case True{}:
      yes
    case False{}:
      no

# Keep the actions that fit the budget. Starts use one unit each. Other actions are always kept.
# r_same: the rest with the same budget. r_dec: the rest with one unit spent.
def cap_choose(st: Bool, pos: Bool, +a: Act, r_same: List<&2, Act>, r_dec: List<&2, Act>) -> List<&2, Act>:
  match st:
    case False{}:
      a <> r_same
    case True{}:
      match pos:
        case False{}:
          r_same
        case True{}:
          a <> r_dec

def cap_go(acts: List<&2, Act>, +budget: Nat) -> List<&2, Act>:
  match acts:
    case Nil{}:
      Nil{}
    case Con{+a, +t}:
      cap_choose(is_start_act(a), nat_pos(budget), a, cap_go(t, budget), cap_go(t, Nat.sub(budget, 1n)))

# ---------------------------------------------------------------------------
# Rule 2: judge the Running nodes that have an outcome
# ---------------------------------------------------------------------------

def judge_plain(id: Nat, done: Bool, cex: Bool) -> Act:
  match done:
    case True{}:
      AJudgeDone{id}
    case False{}:
      match cex:
        case True{}:
          AJudgeFail{id, 1n}
        case False{}:
          AJudgeFail{id, 3n}

def judge_act(id: Nat, +role: Role, +outcome: Outcome) -> Act:
  match outcome:
    case OBroken{sig}:
      AJudgeFail{id, sig}
    case _:
      judge_plain(id, is_done_pair(role, outcome), is_cex(role, outcome))

def judge_if(run: Bool, wait: Bool, id: Nat, +role: Role, +outcome: Outcome, rest: List<&2, Act>) -> List<&2, Act>:
  match run:
    case False{}:
      rest
    case True{}:
      match wait:
        case True{}:
          rest
        case False{}:
          judge_act(id, role, outcome) <> rest

def judge_node(n: Node, rest: List<&2, Act>) -> List<&2, Act>:
  match n:
    case MkNode{id, role, inv, target, status, +outcome, fails, same, blocked, used}:
      judge_if(st_run(status), outcome_waiting(outcome), id, role, outcome, rest)

def judge_list(nodes: List<&2, Node>) -> List<&2, Act>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{n, t}:
      judge_node(n, judge_list(t))

# ---------------------------------------------------------------------------
# Rule 3: a fix node needs the grill phase, and nothing is active
# ---------------------------------------------------------------------------

def rule3(+nodes: List<&2, Node>) -> List<&2, Act>:
  gate_list(Bool.and(Bool.not(any_active(nodes)), any_fix_needs_grill(nodes)), ARegrill{} <> Nil{})

# ---------------------------------------------------------------------------
# Rule 4: use a triage answer
# ---------------------------------------------------------------------------

def retry_acts(ok: Bool, same2: Bool, +target: Nat) -> List<&2, Act>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      match same2:
        case True{}:
          AEvolve{target} <> (AStart{target} <> Nil{})
        case False{}:
          AStart{target} <> Nil{}

def giveup_acts(ok: Bool, target: Nat) -> List<&2, Act>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      ABlock{target} <> Nil{}

def triage_by(+outcome: Outcome, +target: Nat, +found: Found) -> List<&2, Act>:
  match outcome:
    case ORetry{}:
      retry_acts(found_usable(found), found_same2(found), target)
    case OGiveUp{}:
      giveup_acts(found_usable(found), target)
    case _:
      Nil{}

def triage_ready(ready: Bool, +outcome: Outcome, +target: Nat, +all: List<&2, Node>) -> List<&2, Act>:
  match ready:
    case False{}:
      Nil{}
    case True{}:
      triage_by(outcome, target, find_node(all, target))

def triage_one(n: Node, +all: List<&2, Node>) -> List<&2, Act>:
  match n:
    case MkNode{id, role, inv, +target, status, +outcome, fails, same, blocked, used}:
      triage_ready(Bool.and(is_triage(role), Bool.and(st_fin(status), Bool.not(used))), outcome, target, all)

def triage_all(+all: List<&2, Node>, nodes: List<&2, Node>) -> List<&2, Act>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{n, t}:
      act_app(triage_one(n, all), triage_all(all, t))

# ---------------------------------------------------------------------------
# Rule 5: failed nodes that are not blocked
# ---------------------------------------------------------------------------

def sig_of(+outcome: Outcome) -> Nat:
  match outcome:
    case OBroken{sig}:
      sig
    case OCex{}:
      1n
    case _:
      3n

def start_evolve(ge2: Bool, +id: Nat) -> List<&2, Act>:
  match ge2:
    case True{}:
      AEvolve{id} <> (AStart{id} <> Nil{})
    case False{}:
      AStart{id} <> Nil{}

# Signature 2 (needs a tool) or two same failures in a row: ask for triage. Else start again.
def fallback_pick(b: Bool, +id: Nat) -> List<&2, Act>:
  match b:
    case True{}:
      AAddTriage{id} <> Nil{}
    case False{}:
      AStart{id} <> Nil{}

def fallback_acts(id: Nat, sig: Nat, same: Nat) -> List<&2, Act>:
  fallback_pick(Bool.or(Nat.is_eq(sig, 2n), nat_ge2(same)), id)

def cex_pick(stale: Bool, valid: Bool, +id: Nat, +same: Nat) -> List<&2, Act>:
  match stale:
    case True{}:
      start_evolve(nat_ge2(same), id)
    case False{}:
      match valid:
        case True{}:
          Nil{}
        case False{}:
          fallback_acts(id, 1n, same)

def fail_cex(+id: Nat, +p: Proof, +same: Nat) -> List<&2, Act>:
  cex_pick(proof_stale_for(p, id), proof_valid_for(p, id), id, same)

def fail_kind(+id: Nat, +role: Role, +inv: Nat, +outcome: Outcome, +same: Nat, +invs: List<&2, Inv>) -> List<&2, Act>:
  choose_list(is_cex(role, outcome), fail_cex(id, proof_of(invs, inv), same), fallback_acts(id, sig_of(outcome), same))

def fail_gate(ok: Bool, +id: Nat, +role: Role, +inv: Nat, +outcome: Outcome, +same: Nat, +invs: List<&2, Inv>) -> List<&2, Act>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      fail_kind(id, role, inv, outcome, same, invs)

def fail_one(n: Node, +all: List<&2, Node>, +invs: List<&2, Inv>) -> List<&2, Act>:
  match n:
    case MkNode{+id, +role, +inv, target, status, +outcome, fails, +same, blocked, used}:
      fail_gate(Bool.and(st_fail(status), Bool.and(Bool.not(blocked), Bool.not(has_triage_skip(all, id)))), id, role, inv, outcome, same, invs)

def fail_all(+all: List<&2, Node>, +invs: List<&2, Inv>, nodes: List<&2, Node>) -> List<&2, Act>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{n, t}:
      act_app(fail_one(n, all, invs), fail_all(all, invs, t))

# ---------------------------------------------------------------------------
# Rule 6: start pending nodes, and add proofs
# ---------------------------------------------------------------------------

def start_if(b: Bool, id: Nat, rest: List<&2, Act>) -> List<&2, Act>:
  match b:
    case True{}:
      AStart{id} <> rest
    case False{}:
      rest

# Start only a Pending node that is not blocked.
def pend_one(n: Node, rest: List<&2, Act>) -> List<&2, Act>:
  match n:
    case MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      start_if(Bool.and(st_pend(status), Bool.not(blocked)), id, rest)

def start_pending(nodes: List<&2, Node>) -> List<&2, Act>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{n, t}:
      pend_one(n, start_pending(t))

def add_prove_if(b: Bool, idx: Nat, rest: List<&2, Act>) -> List<&2, Act>:
  match b:
    case True{}:
      AAddProve{idx} <> rest
    case False{}:
      rest

def inv_one(iv: Inv, +nodes: List<&2, Node>, rest: List<&2, Act>) -> List<&2, Act>:
  match iv:
    case MkInv{idx, proof}:
      add_prove_if(proof_needs_prove(proof, nodes), idx, rest)

def prove_needed(+nodes: List<&2, Node>, invs: List<&2, Inv>) -> List<&2, Act>:
  match invs:
    case Nil{}:
      Nil{}
    case Con{iv, t}:
      inv_one(iv, nodes, prove_needed(nodes, t))

# ---------------------------------------------------------------------------
# Rule 7: a fix for a counterexample
# ---------------------------------------------------------------------------

# An add action is one start. With no active node, the free places are cap. With cap 0 the answer is Stop.
def add_or_stop(room: Bool, a: Act) -> List<&2, Act>:
  match room:
    case True{}:
      a <> Nil{}
    case False{}:
      AStop{} <> Nil{}

def rule7(+nodes: List<&2, Node>, +invs: List<&2, Inv>, +fix_rounds: Nat, +cap: Nat) -> List<&2, Act>:
  gate_list(Bool.and(Bool.not(any_active(nodes)), any_rule7(nodes, invs)), add_or_stop(nat_pos(cap), AAddFix{fix_kind(fix_rounds), False{}}))

# ---------------------------------------------------------------------------
# Rules 8 and 9
# ---------------------------------------------------------------------------

def rule8(nodes: List<&2, Node>) -> List<&2, Act>:
  gate_list(any_active(nodes), AWait{} <> Nil{})

# Reached only when no node is active: any node not Finished (Failed, or a blocked Pending node) ends in Stop.
def rule9(nodes: List<&2, Node>) -> List<&2, Act>:
  gate_list(Bool.not(all_finished(nodes)), AStop{} <> Nil{})

# ---------------------------------------------------------------------------
# Rule 10: the phase is done, so write, end the phase, and approve
# If the gate is not met, the answer is Stop.
# ---------------------------------------------------------------------------

# room: True when cap is above 0, so one add action has a free place.
def verdict_acts(o: Outcome, room: Bool) -> List<&2, Act>:
  match o:
    case OApproved{}:
      AEndPhase{} <> (AAgentApprove{} <> (AStop{} <> Nil{}))
    case OSendFix{}:
      add_or_stop(room, AAddFix{FKFree{}, True{}})
    case ORegrill{}:
      ARegrill{} <> Nil{}
    case _:
      AStop{} <> Nil{}

def agent_acts(v: Verdict, room: Bool) -> List<&2, Act>:
  match v:
    case VNone{}:
      add_or_stop(room, AAddApprove{})
    case VHas{o}:
      verdict_acts(o, room)

def owner_acts(+owner: Owner, +verdict: Verdict, room: Bool) -> List<&2, Act>:
  match owner:
    case WhoMe{}:
      AEndPhase{} <> (AOpenGate{} <> (AStop{} <> Nil{}))
    case WhoAgent{}:
      agent_acts(verdict, room)

def written_pick(written: Bool, +owner: Owner, +verdict: Verdict, room: Bool) -> List<&2, Act>:
  match written:
    case False{}:
      AWrite{} <> Nil{}
    case True{}:
      owner_acts(owner, verdict, room)

def gate10(g: Bool, written: Bool, +owner: Owner, +verdict: Verdict, room: Bool) -> List<&2, Act>:
  match g:
    case False{}:
      AStop{} <> Nil{}
    case True{}:
      written_pick(written, owner, verdict, room)

def rule10(+nodes: List<&2, Node>, +invs: List<&2, Inv>, written: Bool, owner: Owner, verdict: Verdict, +cap: Nat) -> List<&2, Act>:
  gate10(Bool.and(all_finished(nodes), all_inv_valid(invs)), written, owner, verdict, nat_pos(cap))

# ---------------------------------------------------------------------------
# The rules in priority order
# ---------------------------------------------------------------------------

def rest_rules(+nodes: List<&2, Node>, +invs: List<&2, Inv>, +cap: Nat, owner: Owner, verdict: Verdict, fix_rounds: Nat, written: Bool) -> List<&2, Act>:
  pick(judge_list(nodes), pick(rule3(nodes), pick(cap_go(triage_all(nodes, nodes), Nat.sub(cap, count_running(nodes))), pick(cap_go(fail_all(nodes, invs, nodes), Nat.sub(cap, count_running(nodes))), pick(cap_go(act_app(start_pending(nodes), prove_needed(nodes, invs)), Nat.sub(cap, count_running(nodes))), pick(rule7(nodes, invs, fix_rounds, cap), pick(rule8(nodes), pick(rule9(nodes), rule10(nodes, invs, written, owner, verdict, cap)))))))))

def verify_next(s: Snap) -> List<&2, Act>:
  match s:
    case MkSnap{+nodes, +invs, +cap, paused, owner, verdict, fix_rounds, written}:
      match paused:
        case True{}:
          AWait{} <> Nil{}
        case False{}:
          rest_rules(nodes, invs, cap, owner, verdict, fix_rounds, written)
