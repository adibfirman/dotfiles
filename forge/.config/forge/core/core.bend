import Base

# ---------------------------------------------------------------------------
# Types. Constructor names are global, so each one has a unique prefix.
# ---------------------------------------------------------------------------

type Role is Data:
  RGrill{}
  RFind{}
  RLawGen{}
  RProof{}
  RBrief{}
  RImpl{}
  RCheck{}
  RCommit{}
  RTriage{}

type Status is Data:
  SPend{}
  SRun{}
  SFail{}
  SFin{}

type Outcome is Data:
  OWait{}
  OPass{}
  OMore{}
  OCex{}
  OFault{}
  ORetry{}
  OGiveUp{}
  OBroken{sig: Nat}

type Proof is Data:
  PNone{}
  PValid{node: Nat}
  PStale{node: Nat}

type Node is Data:
  MkNode{id: Nat, role: Role, lidx: Nat, target: Nat, wave: Nat, status: Status, outcome: Outcome, fails: Nat, same: Nat, blocked: Bool, used: Bool}

type Law is Data:
  MkLaw{idx: Nat, proof: Proof}

type Mode is Data:
  MMe{}
  MAuto{}

type GSnap is Data:
  GSnap{nodes: List<&2, Node>, cap: Nat, paused: Bool, mode: Mode, asked: Nat, answered: Nat, max_rounds: Nat, spec: Bool}

type VSnap is Data:
  VSnap{nodes: List<&2, Node>, laws: List<&2, Law>, laws_ok: Bool, cap: Nat, paused: Bool, gen_rounds: Nat}

type ESnap is Data:
  ESnap{nodes: List<&2, Node>, cap: Nat, paused: Bool, planned: Bool, tests: Bool, faults: Nat, fix_rounds: Nat, max_fix: Nat, passed: Bool, report: Bool}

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
  AAddTriage{target: Nat}
  AAddGrill{last: Bool}
  AAddFind{}
  AAddLawGen{fix: FixKind}
  AAddProof{lidx: Nat}
  AAddBrief{}
  AAddImpls{}
  AAddFix{}
  ARunTests{}
  AAddCheck{}
  AAddCommit{}
  AWriteReport{}
  AEndPhase{}
  AWait{}
  AStop{}

type Found is Data:
  Hit{node: Node}
  Miss{}

# One rule step. A paid step uses one unit of the cap budget. An unpaid step never does.
type Cell is Data:
  MkCell{paid: Bool, acts: List<&2, Act>}

# ---------------------------------------------------------------------------
# Numbers and lists
# ---------------------------------------------------------------------------

def nat_pos(+n: Nat) -> Bool:
  match n:
    case 0n:
      False{}
    case 1n+p:
      True{}

def nat_lt(+a: Nat, +b: Nat) -> Bool:
  match a:
    case 0n:
      nat_pos(b)
    case 1n+p:
      match b:
        case 0n:
          False{}
        case 1n+q:
          nat_lt(p, q)

def nat_ge(+a: Nat, +b: Nat) -> Bool:
  Bool.not(nat_lt(a, b))

def nat_ge2(+n: Nat) -> Bool:
  nat_lt(1n, n)

def nat_if(+b: Bool, +r: Nat) -> Nat:
  match b:
    case True{}:
      1n+r
    case False{}:
      r

def fix_kind(+fr: Nat) -> FixKind:
  match fr:
    case 0n:
      FKFree{}
    case 1n+p:
      match p:
        case 0n:
          FKNoNewRule{}
        case 1n+q:
          FKWeakenOnly{}

# First list if it has an action, else the second.
def pick(+a: List<&2, Act>, +b: List<&2, Act>) -> List<&2, Act>:
  match a:
    case Nil{}:
      b
    case Con{h, t}:
      a

def app(+xs: List<&2, Act>, +ys: List<&2, Act>) -> List<&2, Act>:
  match xs:
    case Nil{}:
      ys
    case Con{h, t}:
      h <> app(t, ys)

def cell_app(+xs: List<&2, Cell>, +ys: List<&2, Cell>) -> List<&2, Cell>:
  match xs:
    case Nil{}:
      ys
    case Con{h, t}:
      h <> cell_app(t, ys)

# Keep the list if the Bool is True.
def gate_list(+b: Bool, +xs: List<&2, Act>) -> List<&2, Act>:
  match b:
    case True{}:
      xs
    case False{}:
      Nil{}

# One cell when the Bool is True, else no cell.
def cell_if(+b: Bool, +paid: Bool, +acts: List<&2, Act>) -> List<&2, Cell>:
  match b:
    case True{}:
      MkCell{paid, acts} <> Nil{}
    case False{}:
      Nil{}

def unpaid_if(+b: Bool, +acts: List<&2, Act>) -> List<&2, Cell>:
  cell_if(b, False{}, acts)

def paid_if(+b: Bool, +acts: List<&2, Act>) -> List<&2, Cell>:
  cell_if(b, True{}, acts)

# Choice for one cell. r_same: the rest with the same budget. r_dec: the rest with one unit spent.
def cell_choose(+st: Bool, +pos: Bool, +a: List<&2, Act>, +r_same: List<&2, Act>, +r_dec: List<&2, Act>) -> List<&2, Act>:
  match st:
    case False{}:
      app(a, r_same)
    case True{}:
      match pos:
        case False{}:
          r_same
        case True{}:
          app(a, r_dec)

# Keep the cells that fit the budget. Paid cells take one unit each. Unpaid cells are always kept.
def gate_cells(+cells: List<&2, Cell>, +budget: Nat) -> List<&2, Act>:
  match cells:
    case Nil{}:
      Nil{}
    case Con{+c, +t}:
      match c:
        case MkCell{paid, acts}:
          cell_choose(paid, nat_pos(budget), acts, gate_cells(t, budget), gate_cells(t, Nat.sub(budget, 1n)))

# A rule that adds one paid action. It gives nothing when the budget is spent.
def rule_paid(+b: Bool, +a: Act, +budget: Nat) -> List<&2, Act>:
  gate_cells(paid_if(b, a <> Nil{}), budget)

# A rule that gives one action that uses no budget.
def rule_free(+b: Bool, +a: Act) -> List<&2, Act>:
  gate_cells(unpaid_if(b, a <> Nil{}), 0n)

# ---------------------------------------------------------------------------
# Node and outcome helpers. Each reads one field.
# ---------------------------------------------------------------------------

def status_code(+s: Status) -> Nat:
  match s:
    case SPend{}:
      0n
    case SRun{}:
      1n
    case SFail{}:
      2n
    case SFin{}:
      3n

def role_code(+r: Role) -> Nat:
  match r:
    case RGrill{}:
      0n
    case RFind{}:
      1n
    case RLawGen{}:
      2n
    case RProof{}:
      3n
    case RBrief{}:
      4n
    case RImpl{}:
      5n
    case RCheck{}:
      6n
    case RCommit{}:
      7n
    case RTriage{}:
      8n

def n_id(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      id

def n_role(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      role_code(role)

def n_law(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      lidx

def n_target(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      target

def n_wave(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      wave

def n_status(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      status_code(status)

def n_outcome(+n: Node) -> Outcome:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      outcome

def n_same(+n: Node) -> Nat:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      same

def n_blocked(+n: Node) -> Bool:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      blocked

def n_used(+n: Node) -> Bool:
  match n:
    case MkNode{id, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      used

def out_is_cex(+o: Outcome) -> Bool:
  match o:
    case OCex{}:
      True{}
    case _:
      False{}

def out_is_sig2(+o: Outcome) -> Bool:
  match o:
    case OBroken{sig}:
      Nat.is_eq(sig, 2n)
    case _:
      False{}

# True when a node has a status below k. Status codes: Pending 0, Running 1, Failed 2, Finished 3.
def any_status_lt(+nodes: List<&2, Node>, +k: Nat) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{+n, t}:
      Bool.or(nat_lt(n_status(n), k), any_status_lt(t, k))

# True when a node with role rk has a status below lim. A lim of 4 means any node with role rk.
def any_role_lt(+nodes: List<&2, Node>, +rk: Nat, +lim: Nat) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{+n, t}:
      Bool.or(Bool.and(Nat.is_eq(n_role(n), rk), nat_lt(n_status(n), lim)), any_role_lt(t, rk, lim))

# True when a node with role rk is Finished.
def any_role_fin(+nodes: List<&2, Node>, +rk: Nat) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{+n, t}:
      Bool.or(Bool.and(Nat.is_eq(n_role(n), rk), Nat.is_eq(n_status(n), 3n)), any_role_fin(t, rk))

def count_running(+nodes: List<&2, Node>) -> Nat:
  match nodes:
    case Nil{}:
      0n
    case Con{+n, t}:
      nat_if(Nat.is_eq(n_status(n), 1n), count_running(t))

def node_is_id(+n: Node, +id: Nat) -> Bool:
  Nat.is_eq(n_id(n), id)

def find_pick(+hit: Bool, +n: Node, +rest: Found) -> Found:
  match hit:
    case True{}:
      Hit{n}
    case False{}:
      rest

def find_node(+nodes: List<&2, Node>, +id: Nat) -> Found:
  match nodes:
    case Nil{}:
      Miss{}
    case Con{+n, t}:
      find_pick(node_is_id(n, id), n, find_node(t, id))

# The found node is Failed and not blocked.
def found_fail_unb(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      Bool.and(Nat.is_eq(n_status(n), 2n), Bool.not(n_blocked(n)))
    case Miss{}:
      False{}

def found_same2(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      nat_ge2(n_same(n))
    case Miss{}:
      False{}

def found_fin(+f: Found) -> Bool:
  match f:
    case Hit{n}:
      Nat.is_eq(n_status(n), 3n)
    case Miss{}:
      False{}

def found_fin_by_id(+nodes: List<&2, Node>, +id: Nat) -> Bool:
  found_fin(find_node(nodes, id))

# A triage node skips a node when it is Pending, Running, or Finished and not used.
def skip_status(+s: Status, +used: Bool) -> Bool:
  match s:
    case SPend{}:
      True{}
    case SRun{}:
      True{}
    case SFail{}:
      False{}
    case SFin{}:
      Bool.not(used)

def skip_one(+n: Node, +id: Nat) -> Bool:
  match n:
    case MkNode{nid, role, lidx, target, wave, status, outcome, fails, same, blocked, used}:
      Bool.and(Nat.is_eq(role_code(role), 8n), Bool.and(Nat.is_eq(target, id), skip_status(status, used)))

def has_triage_skip(+nodes: List<&2, Node>, +id: Nat) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{+n, t}:
      Bool.or(skip_one(n, id), has_triage_skip(t, id))

# ---------------------------------------------------------------------------
# Law helpers
# ---------------------------------------------------------------------------

def law_idx_is(+l: Law, +idx: Nat) -> Bool:
  match l:
    case MkLaw{li, proof}:
      Nat.is_eq(li, idx)

def law_proof_of(+l: Law) -> Proof:
  match l:
    case MkLaw{li, proof}:
      proof

def law_pick(+hit: Bool, +l: Law, +rest: Proof) -> Proof:
  match hit:
    case True{}:
      law_proof_of(l)
    case False{}:
      rest

# The proof of the law with this index. No law gives PNone.
def law_proof(+laws: List<&2, Law>, +idx: Nat) -> Proof:
  match laws:
    case Nil{}:
      PNone{}
    case Con{+l, t}:
      law_pick(law_idx_is(l, idx), l, law_proof(t, idx))

def proof_stale_for(+p: Proof, +id: Nat) -> Bool:
  match p:
    case PStale{x}:
      Nat.is_eq(x, id)
    case PValid{x}:
      False{}
    case PNone{}:
      False{}

def proof_is_valid(+p: Proof) -> Bool:
  match p:
    case PValid{x}:
      True{}
    case PStale{x}:
      False{}
    case PNone{}:
      False{}

def all_law_valid(+laws: List<&2, Law>) -> Bool:
  match laws:
    case Nil{}:
      True{}
    case Con{l, t}:
      Bool.and(proof_is_valid(law_proof_of(l)), all_law_valid(t))

def laws_nonempty(+laws: List<&2, Law>) -> Bool:
  match laws:
    case Nil{}:
      False{}
    case Con{l, t}:
      True{}

# A held proof: a Failed Proof node with outcome Cex, not blocked, whose law is not Stale on that node.
def held_one(+n: Node, +laws: List<&2, Law>) -> Bool:
  Bool.and(Nat.is_eq(n_role(n), 3n), Bool.and(Nat.is_eq(n_status(n), 2n), Bool.and(Bool.not(n_blocked(n)), Bool.and(out_is_cex(n_outcome(n)), Bool.not(proof_stale_for(law_proof(laws, n_law(n)), n_id(n)))))))

def any_held(+nodes: List<&2, Node>, +laws: List<&2, Law>) -> Bool:
  match nodes:
    case Nil{}:
      False{}
    case Con{+n, t}:
      Bool.or(held_one(n, laws), any_held(t, laws))

# A law needs a Prove node when it has no proof, or its proof is Stale on a node that is Finished.
def law_needs_prove(+p: Proof, +nodes: List<&2, Node>) -> Bool:
  match p:
    case PNone{}:
      True{}
    case PValid{x}:
      False{}
    case PStale{x}:
      found_fin_by_id(nodes, x)

def law_cell(+l: Law, +nodes: List<&2, Node>) -> List<&2, Cell>:
  match l:
    case MkLaw{idx, proof}:
      paid_if(law_needs_prove(proof, nodes), AAddProof{idx} <> Nil{})

def law_cells(+laws: List<&2, Law>, +nodes: List<&2, Node>) -> List<&2, Cell>:
  match laws:
    case Nil{}:
      Nil{}
    case Con{l, t}:
      cell_app(law_cell(l, nodes), law_cells(t, nodes))

# ---------------------------------------------------------------------------
# The generic rules G2 to G5, as cells
# ---------------------------------------------------------------------------

# G2: judge a Running node with an outcome that is not Waiting.
def judge_out(+id: Nat, +o: Outcome) -> List<&2, Act>:
  match o:
    case OWait{}:
      Nil{}
    case OCex{}:
      AJudgeFail{id, 1n} <> Nil{}
    case OBroken{sig}:
      AJudgeFail{id, sig} <> Nil{}
    case _:
      AJudgeDone{id} <> Nil{}

def judge_one(+n: Node) -> List<&2, Cell>:
  unpaid_if(Nat.is_eq(n_status(n), 1n), judge_out(n_id(n), n_outcome(n)))

def judge_cells(+nodes: List<&2, Node>) -> List<&2, Cell>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{+n, t}:
      cell_app(judge_one(n), judge_cells(t))

# G3: a Finished triage node that was not used, with a Failed unblocked target.
def retry_cells(+ok: Bool, +same2: Bool, +target: Nat) -> List<&2, Cell>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      match same2:
        case True{}:
          paid_if(True{}, AEvolve{target} <> (AStart{target} <> Nil{}))
        case False{}:
          paid_if(True{}, AStart{target} <> Nil{})

def giveup_cells(+ok: Bool, +target: Nat) -> List<&2, Cell>:
  unpaid_if(ok, ABlock{target} <> Nil{})

def triage_by(+outcome: Outcome, +target: Nat, +found: Found) -> List<&2, Cell>:
  match outcome:
    case ORetry{}:
      retry_cells(found_fail_unb(found), found_same2(found), target)
    case OGiveUp{}:
      giveup_cells(found_fail_unb(found), target)
    case _:
      Nil{}

def triage_gate(+ok: Bool, +n: Node, +all: List<&2, Node>) -> List<&2, Cell>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      triage_by(n_outcome(n), n_target(n), find_node(all, n_target(n)))

def triage_one(+n: Node, +all: List<&2, Node>) -> List<&2, Cell>:
  triage_gate(Bool.and(Nat.is_eq(n_role(n), 8n), Bool.and(Nat.is_eq(n_status(n), 3n), Bool.not(n_used(n)))), n, all)

def triage_cells(+nodes: List<&2, Node>, +all: List<&2, Node>) -> List<&2, Cell>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{+n, t}:
      cell_app(triage_one(n, all), triage_cells(t, all))

# G4: a Failed unblocked node with no triage node on it.
def start_again(+same2: Bool, +id: Nat) -> List<&2, Cell>:
  match same2:
    case True{}:
      paid_if(True{}, AEvolve{id} <> (AStart{id} <> Nil{}))
    case False{}:
      paid_if(True{}, AStart{id} <> Nil{})

# proof_cex: a Proof node with outcome Cex. stale: its law is Stale on this node.
def fail_branch(+proof_cex: Bool, +stale: Bool, +same2: Bool, +to_triage: Bool, +id: Nat) -> List<&2, Cell>:
  match proof_cex:
    case False{}:
      match to_triage:
        case True{}:
          paid_if(True{}, AAddTriage{id} <> Nil{})
        case False{}:
          paid_if(True{}, AStart{id} <> Nil{})
    case True{}:
      match stale:
        case False{}:
          Nil{}
        case True{}:
          start_again(same2, id)

def fail_gate(+ok: Bool, +n: Node, +laws: List<&2, Law>) -> List<&2, Cell>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      fail_branch(Bool.and(Nat.is_eq(n_role(n), 3n), out_is_cex(n_outcome(n))), proof_stale_for(law_proof(laws, n_law(n)), n_id(n)), nat_ge2(n_same(n)), Bool.or(out_is_sig2(n_outcome(n)), nat_ge2(n_same(n))), n_id(n))

def fail_one(+n: Node, +all: List<&2, Node>, +laws: List<&2, Law>) -> List<&2, Cell>:
  fail_gate(Bool.and(Nat.is_eq(n_status(n), 2n), Bool.and(Bool.not(n_blocked(n)), Bool.not(has_triage_skip(all, n_id(n))))), n, laws)

def fail_cells(+nodes: List<&2, Node>, +all: List<&2, Node>, +laws: List<&2, Law>) -> List<&2, Cell>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{+n, t}:
      cell_app(fail_one(n, all, laws), fail_cells(t, all, laws))

# G5: a Pending unblocked node. An Impl node waits until every Impl node of a lower wave is Finished.
def lower_ok(+m: Node, +w: Nat) -> Bool:
  Bool.or(Bool.not(Bool.and(Nat.is_eq(n_role(m), 5n), nat_lt(n_wave(m), w))), Nat.is_eq(n_status(m), 3n))

def lower_done(+nodes: List<&2, Node>, +w: Nat) -> Bool:
  match nodes:
    case Nil{}:
      True{}
    case Con{m, t}:
      Bool.and(lower_ok(m, w), lower_done(t, w))

def wave_gate(+is_impl: Bool, +all: List<&2, Node>, +n: Node) -> Bool:
  match is_impl:
    case True{}:
      lower_done(all, n_wave(n))
    case False{}:
      True{}

def wave_ok(+all: List<&2, Node>, +n: Node) -> Bool:
  wave_gate(Nat.is_eq(n_role(n), 5n), all, n)

def start_gate(+ok: Bool, +n: Node) -> List<&2, Cell>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      paid_if(True{}, AStart{n_id(n)} <> Nil{})

def start_one(+n: Node, +all: List<&2, Node>) -> List<&2, Cell>:
  start_gate(Bool.and(Nat.is_eq(n_status(n), 0n), Bool.and(Bool.not(n_blocked(n)), wave_ok(all, n))), n)

def start_cells(+nodes: List<&2, Node>, +all: List<&2, Node>) -> List<&2, Cell>:
  match nodes:
    case Nil{}:
      Nil{}
    case Con{+n, t}:
      cell_app(start_one(n, all), start_cells(t, all))

# ---------------------------------------------------------------------------
# The shared pipeline: G2 to G5, then the phase rules, then Wait or Stop
# ---------------------------------------------------------------------------

def solve(+nodes: List<&2, Node>, +cap: Nat, +laws: List<&2, Law>, +phase: List<&2, Act>) -> List<&2, Act>:
  pick(gate_cells(judge_cells(nodes), 0n), pick(gate_cells(triage_cells(nodes, nodes), Nat.sub(cap, count_running(nodes))), pick(gate_cells(fail_cells(nodes, nodes, laws), Nat.sub(cap, count_running(nodes))), pick(gate_cells(start_cells(nodes, nodes), Nat.sub(cap, count_running(nodes))), pick(phase, pick(gate_list(any_status_lt(nodes, 2n), AWait{} <> Nil{}), AStop{} <> Nil{}))))))

# ---------------------------------------------------------------------------
# Grill phase: PG1 to PG4
# ---------------------------------------------------------------------------

def is_auto(+m: Mode) -> Bool:
  match m:
    case MAuto{}:
      True{}
    case MMe{}:
      False{}

def is_me(+m: Mode) -> Bool:
  match m:
    case MMe{}:
      True{}
    case MAuto{}:
      False{}

def grill_phase(+nodes: List<&2, Node>, +cap: Nat, +mode: Mode, +asked: Nat, +answered: Nat, +max_rounds: Nat, +spec: Bool) -> List<&2, Act>:
  pick(rule_free(Bool.and(spec, Bool.not(any_status_lt(nodes, 3n))), AEndPhase{}), pick(rule_paid(Bool.and(nat_lt(answered, asked), Bool.not(any_role_lt(nodes, 1n, 3n))), AAddFind{}, Nat.sub(cap, count_running(nodes))), pick(rule_paid(Bool.and(is_auto(mode), Bool.and(Bool.not(spec), Bool.and(Nat.is_eq(asked, answered), Bool.not(any_role_lt(nodes, 0n, 3n))))), AAddGrill{nat_ge(answered, max_rounds)}, Nat.sub(cap, count_running(nodes))), rule_paid(Bool.and(is_me(mode), Bool.not(any_role_lt(nodes, 0n, 4n))), AAddGrill{False{}}, Nat.sub(cap, count_running(nodes))))))

# ---------------------------------------------------------------------------
# Verify phase: PV1 to PV4
# ---------------------------------------------------------------------------

# PV2 needs the laws to be OK and every LawGen node to be Finished.
def pv2_cells(+b: Bool, +laws: List<&2, Law>, +nodes: List<&2, Node>) -> List<&2, Cell>:
  match b:
    case True{}:
      law_cells(laws, nodes)
    case False{}:
      Nil{}

def pv2_rule(+b: Bool, +laws: List<&2, Law>, +nodes: List<&2, Node>, +cap: Nat) -> List<&2, Act>:
  gate_cells(pv2_cells(b, laws, nodes), Nat.sub(cap, count_running(nodes)))

# PV3: a held Proof node exists and nothing is Pending or Running. With cap 0 the answer is Stop.
def pv3_pos(+pos: Bool, +gen_rounds: Nat) -> List<&2, Act>:
  match pos:
    case True{}:
      AAddLawGen{fix_kind(gen_rounds)} <> Nil{}
    case False{}:
      AStop{} <> Nil{}

def pv3_act(+ok: Bool, +pos: Bool, +gen_rounds: Nat) -> List<&2, Act>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      pv3_pos(pos, gen_rounds)

def verify_phase(+nodes: List<&2, Node>, +cap: Nat, +laws: List<&2, Law>, +laws_ok: Bool, +gen_rounds: Nat) -> List<&2, Act>:
  pick(rule_paid(Bool.not(any_role_lt(nodes, 2n, 4n)), AAddLawGen{FKFree{}}, Nat.sub(cap, count_running(nodes))), pick(pv2_rule(Bool.and(laws_ok, Bool.not(any_role_lt(nodes, 2n, 3n))), laws, nodes, cap), pick(pv3_act(Bool.and(any_held(nodes, laws), Bool.not(any_status_lt(nodes, 2n))), nat_pos(cap), gen_rounds), rule_free(Bool.and(Bool.not(any_status_lt(nodes, 3n)), Bool.and(laws_ok, Bool.and(laws_nonempty(laws), all_law_valid(laws)))), AEndPhase{}))))

# ---------------------------------------------------------------------------
# Exec phase: PE1 to PE5
# ---------------------------------------------------------------------------

# PE3 to PE5 need the run to be Idle (no node Pending, Running, or Failed) and planned.
def exec_idle_rules(+nodes: List<&2, Node>, +cap: Nat, +tests: Bool, +faults: Nat, +fix_rounds: Nat, +max_fix: Nat, +passed: Bool, +report: Bool) -> List<&2, Act>:
  pick(rule_free(Bool.and(Bool.not(passed), Bool.and(Nat.is_eq(faults, fix_rounds), Bool.not(tests))), ARunTests{}), pick(rule_paid(Bool.and(Bool.not(passed), Bool.and(Nat.is_eq(faults, fix_rounds), tests)), AAddCheck{}, Nat.sub(cap, count_running(nodes))), pick(rule_paid(Bool.and(nat_lt(fix_rounds, faults), nat_lt(fix_rounds, max_fix)), AAddFix{}, Nat.sub(cap, count_running(nodes))), pick(rule_free(Bool.and(nat_lt(fix_rounds, faults), Bool.not(nat_lt(fix_rounds, max_fix))), AStop{}), pick(rule_paid(Bool.and(passed, Bool.not(any_role_lt(nodes, 7n, 4n))), AAddCommit{}, Nat.sub(cap, count_running(nodes))), pick(rule_free(Bool.and(passed, Bool.and(any_role_fin(nodes, 7n), Bool.not(report))), AWriteReport{}), rule_free(Bool.and(passed, Bool.and(any_role_fin(nodes, 7n), report)), AEndPhase{})))))))

def exec_gate(+ok: Bool, +nodes: List<&2, Node>, +cap: Nat, +tests: Bool, +faults: Nat, +fix_rounds: Nat, +max_fix: Nat, +passed: Bool, +report: Bool) -> List<&2, Act>:
  match ok:
    case False{}:
      Nil{}
    case True{}:
      exec_idle_rules(nodes, cap, tests, faults, fix_rounds, max_fix, passed, report)

def exec_phase(+nodes: List<&2, Node>, +cap: Nat, +planned: Bool, +tests: Bool, +faults: Nat, +fix_rounds: Nat, +max_fix: Nat, +passed: Bool, +report: Bool) -> List<&2, Act>:
  pick(rule_paid(Bool.not(any_role_lt(nodes, 4n, 4n)), AAddBrief{}, Nat.sub(cap, count_running(nodes))), pick(rule_free(Bool.and(any_role_fin(nodes, 4n), Bool.not(planned)), AAddImpls{}), exec_gate(Bool.and(planned, Bool.not(any_status_lt(nodes, 3n))), nodes, cap, tests, faults, fix_rounds, max_fix, passed, report)))

# ---------------------------------------------------------------------------
# Entry points. A paused run waits.
# ---------------------------------------------------------------------------

def grill_next(+s: GSnap) -> List<&2, Act>:
  match s:
    case GSnap{+nodes, +cap, paused, +mode, asked, answered, max_rounds, spec}:
      match paused:
        case True{}:
          AWait{} <> Nil{}
        case False{}:
          solve(nodes, cap, Nil{}, grill_phase(nodes, cap, mode, asked, answered, max_rounds, spec))

def verify_next(+s: VSnap) -> List<&2, Act>:
  match s:
    case VSnap{+nodes, +laws, laws_ok, +cap, paused, gen_rounds}:
      match paused:
        case True{}:
          AWait{} <> Nil{}
        case False{}:
          solve(nodes, cap, laws, verify_phase(nodes, cap, laws, laws_ok, gen_rounds))

def exec_next(+s: ESnap) -> List<&2, Act>:
  match s:
    case ESnap{+nodes, +cap, paused, planned, tests, faults, fix_rounds, max_fix, passed, report}:
      match paused:
        case True{}:
          AWait{} <> Nil{}
        case False{}:
          solve(nodes, cap, Nil{}, exec_phase(nodes, cap, planned, tests, faults, fix_rounds, max_fix, passed, report))
