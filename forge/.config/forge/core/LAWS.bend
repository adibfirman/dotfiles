import Base
import ./core.bend as C

# Predicates that read a computed answer. They are helpers for the law statements, not laws.

# One code per action kind.
def act_kind(a: C.Act) -> Nat:
  match a:
    case C.AJudgeDone{n}:
      1n
    case C.AJudgeFail{n, s}:
      2n
    case C.AEvolve{n}:
      3n
    case C.ABlock{n}:
      4n
    case C.AStart{n}:
      5n
    case C.AAddProve{i}:
      6n
    case C.AAddFix{k, f}:
      7n
    case C.AAddApprove{}:
      8n
    case C.AAddTriage{t}:
      9n
    case C.AWrite{}:
      10n
    case C.AEndPhase{}:
      11n
    case C.AAgentApprove{}:
      12n
    case C.AOpenGate{}:
      13n
    case C.ARegrill{}:
      14n
    case C.AWait{}:
      15n
    case C.AStop{}:
      16n

def has_kind(xs: List<&2, C.Act>, +k: Nat) -> Bool:
  match xs:
    case Nil{}:
      False{}
    case Con{h, t}:
      Bool.or(Nat.is_eq(act_kind(h), k), has_kind(t, k))

# Counts the start actions (Start, AddProve, AddFix, AddApprove, AddTriage).
def count_starts(xs: List<&2, C.Act>) -> Nat:
  match xs:
    case Nil{}:
      0n
    case Con{h, t}:
      C.nat_if(C.is_start_act(h), count_starts(t))

def cmp_le(c: Cmp) -> Bool:
  match c:
    case LT{}:
      True{}
    case EQ{}:
      True{}
    case GT{}:
      False{}

def owner_agent(o: C.Owner) -> Bool:
  match o:
    case C.WhoAgent{}:
      True{}
    case C.WhoMe{}:
      False{}

def outcome_approved(o: C.Outcome) -> Bool:
  match o:
    case C.OApproved{}:
      True{}
    case _:
      False{}

def verdict_approved(v: C.Verdict) -> Bool:
  match v:
    case C.VHas{o}:
      outcome_approved(o)
    case C.VNone{}:
      False{}

def iff(+a: Bool, +b: Bool) -> Bool:
  Bool.or(Bool.and(a, b), Bool.and(Bool.not(a), Bool.not(b)))

def is_nonew(k: C.FixKind) -> Bool:
  match k:
    case C.FKNoNewRule{}:
      True{}
    case _:
      False{}

def is_weak(k: C.FixKind) -> Bool:
  match k:
    case C.FKWeakenOnly{}:
      True{}
    case _:
      False{}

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

# NoNewRule exactly when fix_rounds = 1, and WeakenOnly exactly when fix_rounds >= 2.
def kind_ok(+k: C.FixKind, +fr: Nat) -> Bool:
  Bool.and(iff(is_nonew(k), Nat.is_eq(fr, 1n)), iff(is_weak(k), nat_ge2(fr)))

def choose_fix(f: Bool, +k: C.FixKind, +fr: Nat) -> Bool:
  match f:
    case True{}:
      True{}
    case False{}:
      kind_ok(k, fr)

def fix_item_ok(a: C.Act, +fr: Nat) -> Bool:
  match a:
    case C.AAddFix{k, f}:
      choose_fix(f, k, fr)
    case _:
      True{}

def fix_ok(xs: List<&2, C.Act>, +fr: Nat) -> Bool:
  match xs:
    case Nil{}:
      True{}
    case Con{h, t}:
      Bool.and(fix_item_ok(h, fr), fix_ok(t, fr))

def prove_item_ok(a: C.Act, +invs: List<&2, C.Inv>) -> Bool:
  match a:
    case C.AAddProve{idx}:
      Bool.not(C.proof_is_valid(C.proof_of(invs, idx)))
    case _:
      True{}

def prove_ok(xs: List<&2, C.Act>, +invs: List<&2, C.Inv>) -> Bool:
  match xs:
    case Nil{}:
      True{}
    case Con{h, t}:
      Bool.and(prove_item_ok(h, invs), prove_ok(t, invs))

def node_blocked_flag(n: C.Node) -> Bool:
  match n:
    case C.MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}:
      blocked

def found_blocked(+f: C.Found) -> Bool:
  match f:
    case C.Hit{n}:
      node_blocked_flag(n)
    case C.Miss{}:
      False{}

def blocked_item_ok(a: C.Act, +nodes: List<&2, C.Node>) -> Bool:
  match a:
    case C.AStart{id}:
      Bool.not(found_blocked(C.find_node(nodes, id)))
    case C.AEvolve{id}:
      Bool.not(found_blocked(C.find_node(nodes, id)))
    case C.AAddTriage{t}:
      Bool.not(found_blocked(C.find_node(nodes, t)))
    case _:
      True{}

def blocked_ok(xs: List<&2, C.Act>, +nodes: List<&2, C.Node>) -> Bool:
  match xs:
    case Nil{}:
      True{}
    case Con{h, t}:
      Bool.and(blocked_item_ok(h, nodes), blocked_ok(t, nodes))

def evolve_item_ok(a: C.Act, +nodes: List<&2, C.Node>) -> Bool:
  match a:
    case C.AEvolve{id}:
      C.found_same2(C.find_node(nodes, id))
    case _:
      True{}

def evolve_ok(xs: List<&2, C.Act>, +nodes: List<&2, C.Node>) -> Bool:
  match xs:
    case Nil{}:
      True{}
    case Con{h, t}:
      Bool.and(evolve_item_ok(h, nodes), evolve_ok(t, nodes))

# ---------------------------------------------------------------------------
# The nine laws. Law 9 is proven in general form (PROOF.bend). Laws 1 to 8 are checked
# only on the bounded family below (11 claims, proven in PROOF.bend). Their general forms are open: see OPEN.bend.
# ---------------------------------------------------------------------------

# ---------------------------------------------------------------------------
# Bounded family. The family is every node list of length 0 to 2 built from the ten shapes below
# (ids 1 and 2), crossed with three invariant sets, caps, owners, verdicts, fix rounds and written.
# Predicates 1 to 8 are checked on each computed answer.
# ---------------------------------------------------------------------------

def sh_1() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SPend{}, C.OWait{}, 0n, 0n, False{}, False{}}

def sh_2() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SPend{}, C.OWait{}, 0n, 0n, True{}, False{}}

def sh_3() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SRun{}, C.OWait{}, 0n, 0n, False{}, False{}}

def sh_4() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SFail{}, C.OCex{}, 0n, 1n, False{}, False{}}

def sh_5() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SFail{}, C.OBroken{2n}, 0n, 0n, False{}, False{}}

def sh_6() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SFin{}, C.OPass{}, 0n, 0n, False{}, False{}}

def sh_7() -> C.Node:
  C.MkNode{0n, C.RFix{}, 0n, 0n, C.SFin{}, C.ONeedsGrill{}, 0n, 0n, False{}, False{}}

def sh_8() -> C.Node:
  C.MkNode{0n, C.RApprove{}, 0n, 0n, C.SFin{}, C.OApproved{}, 0n, 0n, False{}, False{}}

def sh_9() -> C.Node:
  C.MkNode{0n, C.RTriage{}, 0n, 1n, C.SFin{}, C.ORetry{}, 0n, 0n, False{}, False{}}

def sh_10() -> C.Node:
  C.MkNode{0n, C.RProve{}, 0n, 0n, C.SFail{}, C.OBroken{5n}, 0n, 2n, True{}, False{}}

def shapes() -> List<&2, C.Node>:
  [sh_1(), sh_2(), sh_3(), sh_4(), sh_5(), sh_6(), sh_7(), sh_8(), sh_9(), sh_10()]

def set_id(n: C.Node, id: Nat) -> C.Node:
  match n:
    case C.MkNode{x1, role, inv, target, status, outcome, fails, same, blocked, used}:
      C.MkNode{id, role, inv, target, status, outcome, fails, same, blocked, used}

def singles(shs: List<&2, C.Node>) -> List<&2, List<&2, C.Node>>:
  match shs:
    case Nil{}:
      Nil{}
    case Con{+s, t}:
      (set_id(s, 1n) <> Nil{}) <> singles(t)

def pairs_with(+a: C.Node, bs: List<&2, C.Node>) -> List<&2, List<&2, C.Node>>:
  match bs:
    case Nil{}:
      Nil{}
    case Con{+b, t}:
      (set_id(a, 1n) <> (set_id(b, 2n) <> Nil{})) <> pairs_with(a, t)

def ll_app(xs: List<&2, List<&2, C.Node>>, ys: List<&2, List<&2, C.Node>>) -> List<&2, List<&2, C.Node>>:
  match xs:
    case Nil{}:
      ys
    case Con{h, t}:
      h <> ll_app(t, ys)

def all_pairs(shs: List<&2, C.Node>, +bs: List<&2, C.Node>) -> List<&2, List<&2, C.Node>>:
  match shs:
    case Nil{}:
      Nil{}
    case Con{+a, t}:
      ll_app(pairs_with(a, bs), all_pairs(t, bs))

def fam_nodes() -> List<&2, List<&2, C.Node>>:
  ll_app(singles(shapes()), all_pairs(shapes(), shapes()))

# Predicates 1 to 8 on one computed answer.
def ok8(+out: List<&2, C.Act>, +nodes: List<&2, C.Node>, +invs: List<&2, C.Inv>, +cap: Nat, +owner: C.Owner, +verdict: C.Verdict, +fix_rounds: Nat) -> Bool:
  Bool.and(cmp_le(Nat.cmp(count_starts(out), Nat.sub(cap, C.count_running(nodes)))),
  Bool.and(Bool.or(Bool.not(has_kind(out, 11n)), C.all_finished(nodes)),
  Bool.and(Bool.or(Bool.not(has_kind(out, 8n)), Bool.and(owner_agent(owner), C.all_finished(nodes))),
  Bool.and(Bool.or(Bool.not(has_kind(out, 12n)), Bool.and(owner_agent(owner), verdict_approved(verdict))),
  Bool.and(fix_ok(out, fix_rounds),
  Bool.and(prove_ok(out, invs),
  Bool.and(blocked_ok(out, nodes), evolve_ok(out, nodes))))))))

def fam_one(+nodes: List<&2, C.Node>, +invs: List<&2, C.Inv>, +cap: Nat, +owner: C.Owner, +verdict: C.Verdict, +fix_rounds: Nat, +written: Bool) -> Bool:
  ok8(C.verify_next(C.MkSnap{nodes, invs, cap, False{}, owner, verdict, fix_rounds, written}), nodes, invs, cap, owner, verdict, fix_rounds)

def fam_nodes_all(+nodes: List<&2, C.Node>) -> Bool:
  Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PValid{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PNone{}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 0n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 1n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoMe{}, C.VHas{C.OSendFix{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VNone{}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OApproved{}}, 2n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 0n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, False{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 1n, True{}), Bool.and(fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, False{}), fam_one(nodes, [C.MkInv{0n, C.PStale{1n}}], 2n, C.WhoAgent{}, C.VHas{C.OSendFix{}}, 2n, True{}))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))))

def fam_loop(xs: List<&2, List<&2, C.Node>>) -> Bool:
  match xs:
    case Nil{}:
      True{}
    case Con{h, t}:
      Bool.and(fam_nodes_all(h), fam_loop(t))

# Bounded claims: predicates 1 to 8 hold on every answer in the family.
# Split into 11 claims. Together they cover: the empty list, the 10 single-node lists,
# and the 100 two-node lists (first node shape k, second node any shape).
law bounded_empty_and_single:
  {Bool.and(fam_nodes_all(Nil{}), fam_loop(singles(shapes()))) == True{} : Bool}

# Two-node lists whose first node is shape 1.
law bounded_pairs_shape_1:
  {fam_loop(pairs_with(sh_1(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 2.
law bounded_pairs_shape_2:
  {fam_loop(pairs_with(sh_2(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 3.
law bounded_pairs_shape_3:
  {fam_loop(pairs_with(sh_3(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 4.
law bounded_pairs_shape_4:
  {fam_loop(pairs_with(sh_4(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 5.
law bounded_pairs_shape_5:
  {fam_loop(pairs_with(sh_5(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 6.
law bounded_pairs_shape_6:
  {fam_loop(pairs_with(sh_6(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 7.
law bounded_pairs_shape_7:
  {fam_loop(pairs_with(sh_7(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 8.
law bounded_pairs_shape_8:
  {fam_loop(pairs_with(sh_8(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 9.
law bounded_pairs_shape_9:
  {fam_loop(pairs_with(sh_9(), shapes())) == True{} : Bool}

# Two-node lists whose first node is shape 10.
law bounded_pairs_shape_10:
  {fam_loop(pairs_with(sh_10(), shapes())) == True{} : Bool}

# 9. When paused, the answer is exactly [Wait].
law paused_wait:
  for nodes: List<&2, C.Node>
  for invs: List<&2, C.Inv>
  for cap: Nat
  for owner: C.Owner
  for verdict: C.Verdict
  for fix_rounds: Nat
  for written: Bool
  {C.verify_next(C.MkSnap{nodes, invs, cap, True{}, owner, verdict, fix_rounds, written}) == [C.AWait{}] : List<&2, C.Act>}
