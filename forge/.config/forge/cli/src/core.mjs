function word_to_u32(w) {
  let x = 0;
  for (let i = 0; w.$ === "WCon"; i++) {
    x |= Number(w.head) << i;
    w = w.tail;
  }
  return x >>> 0;
}

function u32_to_word(x) {
  let w = {$: "WNil"};
  for (let i = 31; i >= 0; i--) {
    w = {$: "WCon", head: ((x >>> i) & 1) === 1, tail: w};
  }
  return w;
}

function cmp_new(a, b) {
  return {$: a < b ? "LT" : a === b ? "EQ" : "GT"};
}

function tup_new(a, b) {
  return {$: "Tuple", fst: a, snd: b};
}

function nat_divmod(a, b) {
  return tup_new(b && Math.trunc(a / b), b ? a % b : a);
}

function nat_chk(n) {
  if (n > 281474976710655) {
    throw "bend: a Nat past the largest immediate 2^48-1";
  }
  return n;
}

function nat_in(n) {
  if (!Number.isInteger(n) || n < 0 || n > 2 ** 53) {
    throw "bend: expected a Nat host number: an integer from 0 to 2^53";
  }
  return n;
}

function f32_show(x) {
  let s = "nan";
  for (let p = 1; x === x && p <= 9 && f32_round(s) !== x; p += 1) {
    s = String(Number(x.toExponential(p - 1)));
  }
  return (Object.is(x, -0) ? "-0" : s).replace("Infinity", "inf");
}

function f32_bits(x) {
  return new Uint32Array(new Float32Array([x]).buffer)[0];
}

function f32_from_bits(u) {
  return new Float32Array(new Uint32Array([u]).buffer)[0];
}

function f32_read(s) {
  const re = /^[\t\n\v\f\r ]*[+-]?((\d+(?:\.\d*)?|\.\d+)(e[+-]?\d+)?|inf(inity)?|nan)$/i;
  return re.test(s) ? {$: "Some", value: f32_round(
    s.replace(/inf\w*/i, "Infinity"))} : {$: "None"};
}

const f32_round = function f32_round(s) {
  const d = Number(s);
  const a = Math.abs(d);
  const f = Math.fround(a);
  const g = 2 * a - Math.min(f, 2 ** 128);
  if (g === f || Math.fround(g) !== g || g === Infinity) {
    return Math.sign(d) * f;
  }
  let k = 0;
  while (a * 2 ** k % 1 !== 0) {
    k += 1;
  }
  const [, i, r, e] = /(\d*)\.?(\d*)(?:e([+-]?\d+))?$/i.exec(s);
  const n = Number(e ?? 0) - r.length;
  const x = BigInt(i + r) * 2n ** BigInt(k) * 10n ** BigInt(Math.max(n, 0));
  const y = BigInt(a * 2 ** k) * 10n ** BigInt(Math.max(-n, 0));
  return Math.sign(d) * (x === y || x > y !== g > f ? f : g);
};

const char_new = function char_new(c) {
  return c < 55296 || c >= 57344 && c <= 1114111 ? String.fromCodePoint(c) : String.fromCharCode(56320, c >>> 22, c >>> 11 & 2047, c & 2047);
};

function char_len(s, at = 0) {
  return s[at] === "\uDC00" ? 4 : s.codePointAt(at) > 0xFFFF ? 2 : 1;
}

function char_code(s) {
  return s.length < 4 ? s.codePointAt(0)
    : (s.charCodeAt(1) << 22 | s.charCodeAt(2) << 11 | s.charCodeAt(3)) >>> 0;
}

function string_contains(s, p) {
  // A match starts at a Char, not inside a packed U32 code.
  for (let at = 0; at <= s.length; at += char_len(s, at)) {
    if (s.startsWith(p, at)) {
      return true;
    }
  }
  return false;
}

function str_out(s) {
  return s.replace(/\uDC00[^]{3}/gu, "\uFFFD");
}

function str_in(s) {
  return s.replace(/\p{Cs}/gu, "\uFFFD");
}

// Array
// =====

function array_new(d, v, lgs) {
  if (d > 31 - lgs) {
    throw "bend: an array past the deepest block class 31 (depth + log2 words per cell)";
  }
  return Array(2 ** d).fill(v);
}

function array_node(a, b) {
  if (a.length !== b.length) {
    throw "bend: runtime fail-stop";
  }
  return a.concat(b);
}

function array_rmw(a, i, f) {
  const old = a[i %= a.length];
  a[i] = f(old);
  return tup_new(a, old);
}

// Run
// ===

function run_tail(f, x) {
  return {$: "$JMP", f: f.j?.f === f ? f.j : f, x};
}

function run_clo(j) {
  const f = (x) => run_loop(j(x));
  f.j = j;
  j.f = f;
  return f;
}

function run_loop(r) {
  while (r !== null && typeof r === "object" && r.$ === "$JMP") {
    r = r.f(r.x);
  }
  return r;
}

function run_lib(f, n) {
  return (...a) => a.length < n ? run_lib((...b) => f(...a, ...b), n - a.length)
    : run_loop(f(...a));
}

// Effect
// ======

const $0eff = Object.create(null);
const io_file_append = new Set();

function io_eff(k, run) {
  if (arguments.length > 2) {
    throw new Error("bend: " + k + " takes no need: an effect that waits parks itself");
  }
  if (k in $0eff) {
    throw new Error("bend: two effects register " + k);
  }
  $0eff[k] = run;
}
// Program
// =======

function $nat_pos(_n_0) {
  if (_n_0 == 0) {
    return false;
  } else {
    return true;
  }
}

function $nat_lt($0, $1) {
  for (;;) {
    {
      const _a_0 = $0;
      const _b_0 = $1;
      if (_a_0 == 0) {
        return $nat_pos(_b_0);
      } else {
        const _p_0 = (_a_0 - 1);
        if (_b_0 == 0) {
          return false;
        } else {
          const _q_0 = (_b_0 - 1);
          $0 = _p_0;
          $1 = _q_0;
          continue;
        }
      }
    }
  }
}

function $nat_ge(_a_0, _b_0) {
  return $Bool_not($$nat_lt(_a_0, _b_0));
}

function $nat_ge2(_n_0) {
  return $nat_lt(1, _n_0);
}

function $nat_if(_b_0, _r_0) {
  if (_b_0) {
    return nat_chk(_r_0 + 1);
  } else {
    return _r_0;
  }
}

function $fix_kind(_fr_0) {
  if (_fr_0 == 0) {
    return {$: "FKFree"};
  } else if (_fr_0 == 1) {
    return {$: "FKNoNewRule"};
  } else {
    return {$: "FKWeakenOnly"};
  }
}

function $pick(_a_0, _b_0) {
  if (_a_0.$ === "Nil") {
    return _b_0;
  } else {
    const _h_0 = _a_0["head"];
    const _t_0 = _a_0["tail"];
    return {$: "Con", "head": _h_0, "tail": _t_0};
  }
}

function $app(_xs_0, _ys_0) {
  if (_xs_0.$ === "Nil") {
    return _ys_0;
  } else {
    const _h_0 = _xs_0["head"];
    const _t_0 = _xs_0["tail"];
    return {$: "Con", "head": _h_0, "tail": $$app(_t_0, _ys_0)};
  }
}

function $cell_app(_xs_0, _ys_0) {
  if (_xs_0.$ === "Nil") {
    return _ys_0;
  } else {
    const _h_0 = _xs_0["head"];
    const _t_0 = _xs_0["tail"];
    return {$: "Con", "head": _h_0, "tail": $$cell_app(_t_0, _ys_0)};
  }
}

function $gate_list(_b_0, _xs_0) {
  if (_b_0) {
    return _xs_0;
  } else {
    return {$: "Nil"};
  }
}

function $cell_if(_b_0, _paid_0, _acts_0) {
  if (_b_0) {
    return {$: "Con", "head": {$: "MkCell", "paid": _paid_0, "acts": _acts_0}, "tail": {$: "Nil"}};
  } else {
    return {$: "Nil"};
  }
}

function $unpaid_if(_b_0, _acts_0) {
  return $cell_if(_b_0, false, _acts_0);
}

function $paid_if(_b_0, _acts_0) {
  return $cell_if(_b_0, true, _acts_0);
}

function $cell_choose(_st_0, _pos_0, _a_0, _r_same_0, _r_dec_0) {
  if (!_st_0) {
    return $app(_a_0, _r_same_0);
  } else {
    if (!_pos_0) {
      return _r_same_0;
    } else {
      return $app(_a_0, _r_dec_0);
    }
  }
}

function $gate_cells(_cells_0, _budget_0) {
  if (_cells_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _t_0 = _cells_0["head"];
    const _paid_0 = _t_0["paid"];
    const _acts_0 = _t_0["acts"];
    const _t_1 = _cells_0["tail"];
    return $cell_choose(_paid_0, $$nat_pos(_budget_0), _acts_0, $$gate_cells(_t_1, _budget_0), $$gate_cells(_t_1, (_budget_0 < 1 ? 0 : _budget_0 - 1)));
  }
}

function $rule_paid(_b_0, _a_0, _budget_0) {
  return $gate_cells($$paid_if(_b_0, {$: "Con", "head": _a_0, "tail": {$: "Nil"}}), _budget_0);
}

function $rule_free(_b_0, _a_0) {
  return $gate_cells($$unpaid_if(_b_0, {$: "Con", "head": _a_0, "tail": {$: "Nil"}}), 0);
}

function $status_code(_s_0) {
  if (_s_0.$ === "SPend") {
    return 0;
  } else if (_s_0.$ === "SRun") {
    return 1;
  } else if (_s_0.$ === "SFail") {
    return 2;
  } else {
    return 3;
  }
}

function $role_code(_r_0) {
  if (_r_0.$ === "RGrill") {
    return 0;
  } else if (_r_0.$ === "RFind") {
    return 1;
  } else if (_r_0.$ === "RLawGen") {
    return 2;
  } else if (_r_0.$ === "RProof") {
    return 3;
  } else if (_r_0.$ === "RBrief") {
    return 4;
  } else if (_r_0.$ === "RImpl") {
    return 5;
  } else if (_r_0.$ === "RCheck") {
    return 6;
  } else if (_r_0.$ === "RCommit") {
    return 7;
  } else {
    return 8;
  }
}

function $n_id(_n_0) {
  const _id_0 = _n_0["id"];
  return _id_0;
}

function $n_role(_n_0) {
  const _role_0 = _n_0["role"];
  return $role_code(_role_0);
}

function $n_law(_n_0) {
  const _lidx_0 = _n_0["lidx"];
  return _lidx_0;
}

function $n_target(_n_0) {
  const _target_0 = _n_0["target"];
  return _target_0;
}

function $n_wave(_n_0) {
  const _wave_0 = _n_0["wave"];
  return _wave_0;
}

function $n_status(_n_0) {
  const _status_0 = _n_0["status"];
  return $status_code(_status_0);
}

function $n_outcome(_n_0) {
  const _outcome_0 = _n_0["outcome"];
  return _outcome_0;
}

function $n_same(_n_0) {
  const _same_0 = _n_0["same"];
  return _same_0;
}

function $n_blocked(_n_0) {
  const _blocked_0 = _n_0["blocked"];
  return _blocked_0;
}

function $n_used(_n_0) {
  const _used_0 = _n_0["used"];
  return _used_0;
}

function $out_is_cex(_o_0) {
  if (_o_0.$ === "OCex") {
    return true;
  } else {
    return false;
  }
}

function $out_is_sig2(_o_0) {
  if (_o_0.$ === "OBroken") {
    const _sig_0 = _o_0["sig"];
    return $Nat_is_eq(_sig_0, 2);
  } else {
    return false;
  }
}

function $any_status_lt(_nodes_0, _k_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$nat_lt($$n_status(_n_0), _k_0);
    const _x_1 = $$any_status_lt(_t_0, _k_0);
    return (_x_0 || _x_1);
  }
}

function $any_role_lt(_nodes_0, _rk_0, _lim_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$Bool_and($$Nat_is_eq($$n_role(_n_0), _rk_0), $$nat_lt($$n_status(_n_0), _lim_0));
    const _x_1 = $$any_role_lt(_t_0, _rk_0, _lim_0);
    return (_x_0 || _x_1);
  }
}

function $any_role_fin(_nodes_0, _rk_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$Bool_and($$Nat_is_eq($$n_role(_n_0), _rk_0), $$Nat_is_eq($$n_status(_n_0), 3));
    const _x_1 = $$any_role_fin(_t_0, _rk_0);
    return (_x_0 || _x_1);
  }
}

function $count_running(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return 0;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $nat_if($$Nat_is_eq($$n_status(_n_0), 1), $$count_running(_t_0));
  }
}

function $node_is_id(_n_0, _id_0) {
  return $Nat_is_eq($$n_id(_n_0), _id_0);
}

function $find_pick(_hit_0, _n_0, _rest_0) {
  if (_hit_0) {
    return {$: "Hit", "node": _n_0};
  } else {
    return _rest_0;
  }
}

function $find_node(_nodes_0, _id_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Miss"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $find_pick($$node_is_id(_n_0, _id_0), _n_0, $$find_node(_t_0, _id_0));
  }
}

function $found_fail_unb(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $Bool_and($$Nat_is_eq($$n_status(_n_0), 2), $$Bool_not($$n_blocked(_n_0)));
  } else {
    return false;
  }
}

function $found_same2(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $nat_ge2($$n_same(_n_0));
  } else {
    return false;
  }
}

function $found_fin(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $Nat_is_eq($$n_status(_n_0), 3);
  } else {
    return false;
  }
}

function $found_fin_by_id(_nodes_0, _id_0) {
  return $found_fin($$find_node(_nodes_0, _id_0));
}

function $skip_status(_s_0, _used_0) {
  if (_s_0.$ === "SPend") {
    return true;
  } else if (_s_0.$ === "SRun") {
    return true;
  } else if (_s_0.$ === "SFail") {
    return false;
  } else {
    return $Bool_not(_used_0);
  }
}

function $skip_one(_n_0, _id_0) {
  const _role_0 = _n_0["role"];
  const _target_0 = _n_0["target"];
  const _status_0 = _n_0["status"];
  const _used_0 = _n_0["used"];
  return $Bool_and($$Nat_is_eq($$role_code(_role_0), 8), $$Bool_and($$Nat_is_eq(_target_0, _id_0), $$skip_status(_status_0, _used_0)));
}

function $has_triage_skip(_nodes_0, _id_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$skip_one(_n_0, _id_0);
    const _x_1 = $$has_triage_skip(_t_0, _id_0);
    return (_x_0 || _x_1);
  }
}

function $law_idx_is(_l_0, _idx_0) {
  const _li_0 = _l_0["idx"];
  return $Nat_is_eq(_li_0, _idx_0);
}

function $law_proof_of(_l_0) {
  const _proof_0 = _l_0["proof"];
  return _proof_0;
}

function $law_pick(_hit_0, _l_0, _rest_0) {
  if (_hit_0) {
    return $law_proof_of(_l_0);
  } else {
    return _rest_0;
  }
}

function $law_proof(_laws_0, _idx_0) {
  if (_laws_0.$ === "Nil") {
    return {$: "PNone"};
  } else {
    const _l_0 = _laws_0["head"];
    const _t_0 = _laws_0["tail"];
    return $law_pick($$law_idx_is(_l_0, _idx_0), _l_0, $$law_proof(_t_0, _idx_0));
  }
}

function $proof_stale_for(_p_0, _id_0) {
  if (_p_0.$ === "PStale") {
    const _x_0 = _p_0["node"];
    return $Nat_is_eq(_x_0, _id_0);
  } else if (_p_0.$ === "PValid") {
    return false;
  } else {
    return false;
  }
}

function $proof_is_valid(_p_0) {
  if (_p_0.$ === "PValid") {
    return true;
  } else if (_p_0.$ === "PStale") {
    return false;
  } else {
    return false;
  }
}

function $all_law_valid(_laws_0) {
  if (_laws_0.$ === "Nil") {
    return true;
  } else {
    const _l_0 = _laws_0["head"];
    const _t_0 = _laws_0["tail"];
    return $Bool_and($$proof_is_valid($$law_proof_of(_l_0)), $$all_law_valid(_t_0));
  }
}

function $laws_nonempty(_laws_0) {
  if (_laws_0.$ === "Nil") {
    return false;
  } else {
    return true;
  }
}

function $held_one(_n_0, _laws_0) {
  return $Bool_and($$Nat_is_eq($$n_role(_n_0), 3), $$Bool_and($$Nat_is_eq($$n_status(_n_0), 2), $$Bool_and($$Bool_not($$n_blocked(_n_0)), $$Bool_and($$out_is_cex($$n_outcome(_n_0)), $$Bool_not($$proof_stale_for($$law_proof(_laws_0, $$n_law(_n_0)), $$n_id(_n_0)))))));
}

function $any_held(_nodes_0, _laws_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$held_one(_n_0, _laws_0);
    const _x_1 = $$any_held(_t_0, _laws_0);
    return (_x_0 || _x_1);
  }
}

function $law_needs_prove(_p_0, _nodes_0) {
  if (_p_0.$ === "PNone") {
    return true;
  } else if (_p_0.$ === "PValid") {
    return false;
  } else {
    const _x_1 = _p_0["node"];
    return $found_fin_by_id(_nodes_0, _x_1);
  }
}

function $law_cell(_l_0, _nodes_0) {
  const _idx_0 = _l_0["idx"];
  const _proof_0 = _l_0["proof"];
  return $paid_if($$law_needs_prove(_proof_0, _nodes_0), {$: "Con", "head": {$: "AAddProof", "lidx": _idx_0}, "tail": {$: "Nil"}});
}

function $law_cells(_laws_0, _nodes_0) {
  if (_laws_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _l_0 = _laws_0["head"];
    const _t_0 = _laws_0["tail"];
    return $cell_app($$law_cell(_l_0, _nodes_0), $$law_cells(_t_0, _nodes_0));
  }
}

function $judge_out(_id_0, _o_0) {
  if (_o_0.$ === "OWait") {
    return {$: "Nil"};
  } else if (_o_0.$ === "OCex") {
    return {$: "Con", "head": {$: "AJudgeFail", "node": _id_0, "sig": 1}, "tail": {$: "Nil"}};
  } else if (_o_0.$ === "OBroken") {
    const _sig_0 = _o_0["sig"];
    return {$: "Con", "head": {$: "AJudgeFail", "node": _id_0, "sig": _sig_0}, "tail": {$: "Nil"}};
  } else {
    return {$: "Con", "head": {$: "AJudgeDone", "node": _id_0}, "tail": {$: "Nil"}};
  }
}

function $judge_one(_n_0) {
  return $unpaid_if($$Nat_is_eq($$n_status(_n_0), 1), $$judge_out($$n_id(_n_0), $$n_outcome(_n_0)));
}

function $judge_cells(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $cell_app($$judge_one(_n_0), $$judge_cells(_t_0));
  }
}

function $retry_cells(_ok_0, _same2_0, _target_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    if (_same2_0) {
      return $paid_if(true, {$: "Con", "head": {$: "AEvolve", "node": _target_0}, "tail": {$: "Con", "head": {$: "AStart", "node": _target_0}, "tail": {$: "Nil"}}});
    } else {
      return $paid_if(true, {$: "Con", "head": {$: "AStart", "node": _target_0}, "tail": {$: "Nil"}});
    }
  }
}

function $giveup_cells(_ok_0, _target_0) {
  return $unpaid_if(_ok_0, {$: "Con", "head": {$: "ABlock", "node": _target_0}, "tail": {$: "Nil"}});
}

function $triage_by(_outcome_0, _target_0, _found_0) {
  if (_outcome_0.$ === "ORetry") {
    return $retry_cells($$found_fail_unb(_found_0), $$found_same2(_found_0), _target_0);
  } else if (_outcome_0.$ === "OGiveUp") {
    return $giveup_cells($$found_fail_unb(_found_0), _target_0);
  } else {
    return {$: "Nil"};
  }
}

function $triage_gate(_ok_0, _n_0, _all_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return $triage_by($$n_outcome(_n_0), $$n_target(_n_0), $$find_node(_all_0, $$n_target(_n_0)));
  }
}

function $triage_one(_n_0, _all_0) {
  return $triage_gate($$Bool_and($$Nat_is_eq($$n_role(_n_0), 8), $$Bool_and($$Nat_is_eq($$n_status(_n_0), 3), $$Bool_not($$n_used(_n_0)))), _n_0, _all_0);
}

function $triage_cells(_nodes_0, _all_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $cell_app($$triage_one(_n_0, _all_0), $$triage_cells(_t_0, _all_0));
  }
}

function $start_again(_same2_0, _id_0) {
  if (_same2_0) {
    return $paid_if(true, {$: "Con", "head": {$: "AEvolve", "node": _id_0}, "tail": {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}}});
  } else {
    return $paid_if(true, {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}});
  }
}

function $fail_branch(_proof_cex_0, _stale_0, _same2_0, _to_triage_0, _id_0) {
  if (!_proof_cex_0) {
    if (_to_triage_0) {
      return $paid_if(true, {$: "Con", "head": {$: "AAddTriage", "target": _id_0}, "tail": {$: "Nil"}});
    } else {
      return $paid_if(true, {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}});
    }
  } else {
    if (!_stale_0) {
      return {$: "Nil"};
    } else {
      return $start_again(_same2_0, _id_0);
    }
  }
}

function $fail_gate(_ok_0, _n_0, _laws_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    const _x_0 = $$out_is_sig2($$n_outcome(_n_0));
    const _x_1 = $$nat_ge2($$n_same(_n_0));
    return $fail_branch($$Bool_and($$Nat_is_eq($$n_role(_n_0), 3), $$out_is_cex($$n_outcome(_n_0))), $$proof_stale_for($$law_proof(_laws_0, $$n_law(_n_0)), $$n_id(_n_0)), $$nat_ge2($$n_same(_n_0)), (_x_0 || _x_1), $$n_id(_n_0));
  }
}

function $fail_one(_n_0, _all_0, _laws_0) {
  return $fail_gate($$Bool_and($$Nat_is_eq($$n_status(_n_0), 2), $$Bool_and($$Bool_not($$n_blocked(_n_0)), $$Bool_not($$has_triage_skip(_all_0, $$n_id(_n_0))))), _n_0, _laws_0);
}

function $fail_cells(_nodes_0, _all_0, _laws_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $cell_app($$fail_one(_n_0, _all_0, _laws_0), $$fail_cells(_t_0, _all_0, _laws_0));
  }
}

function $lower_ok(_m_0, _w_0) {
  const _x_0 = $$Bool_not($$Bool_and($$Nat_is_eq($$n_role(_m_0), 5), $$nat_lt($$n_wave(_m_0), _w_0)));
  const _x_1 = $$Nat_is_eq($$n_status(_m_0), 3);
  return (_x_0 || _x_1);
}

function $lower_done(_nodes_0, _w_0) {
  if (_nodes_0.$ === "Nil") {
    return true;
  } else {
    const _m_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $Bool_and($$lower_ok(_m_0, _w_0), $$lower_done(_t_0, _w_0));
  }
}

function $wave_gate(_is_impl_0, _all_0, _n_0) {
  if (_is_impl_0) {
    return $lower_done(_all_0, $$n_wave(_n_0));
  } else {
    return true;
  }
}

function $wave_ok(_all_0, _n_0) {
  return $wave_gate($$Nat_is_eq($$n_role(_n_0), 5), _all_0, _n_0);
}

function $start_gate(_ok_0, _n_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return $paid_if(true, {$: "Con", "head": {$: "AStart", "node": $$n_id(_n_0)}, "tail": {$: "Nil"}});
  }
}

function $start_one(_n_0, _all_0) {
  return $start_gate($$Bool_and($$Nat_is_eq($$n_status(_n_0), 0), $$Bool_and($$Bool_not($$n_blocked(_n_0)), $$wave_ok(_all_0, _n_0))), _n_0);
}

function $start_cells(_nodes_0, _all_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $cell_app($$start_one(_n_0, _all_0), $$start_cells(_t_0, _all_0));
  }
}

function $solve(_nodes_0, _cap_0, _laws_0, _phase_0) {
  const _x_0 = $$count_running(_nodes_0);
  const _x_1 = $$count_running(_nodes_0);
  const _x_2 = $$count_running(_nodes_0);
  return $pick($$gate_cells($$judge_cells(_nodes_0), 0), $$pick($$gate_cells($$triage_cells(_nodes_0, _nodes_0), (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$gate_cells($$fail_cells(_nodes_0, _nodes_0, _laws_0), (_cap_0 < _x_1 ? 0 : _cap_0 - _x_1)), $$pick($$gate_cells($$start_cells(_nodes_0, _nodes_0), (_cap_0 < _x_2 ? 0 : _cap_0 - _x_2)), $$pick(_phase_0, $$pick($$gate_list($$any_status_lt(_nodes_0, 2), {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}}), {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}}))))));
}

function $is_auto(_m_0) {
  if (_m_0.$ === "MAuto") {
    return true;
  } else {
    return false;
  }
}

function $is_me(_m_0) {
  if (_m_0.$ === "MMe") {
    return true;
  } else {
    return false;
  }
}

function $grill_phase(_nodes_0, _cap_0, _mode_0, _asked_0, _answered_0, _max_rounds_0, _spec_0) {
  const _x_0 = $$count_running(_nodes_0);
  const _x_1 = $$count_running(_nodes_0);
  const _x_2 = $$count_running(_nodes_0);
  return $pick($$rule_free($$Bool_and(_spec_0, $$Bool_not($$any_status_lt(_nodes_0, 3))), {$: "AEndPhase"}), $$pick($$rule_paid($$Bool_and($$nat_lt(_answered_0, _asked_0), $$Bool_not($$any_role_lt(_nodes_0, 1, 3))), {$: "AAddFind"}, (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$rule_paid($$Bool_and($$is_auto(_mode_0), $$Bool_and($$Bool_not(_spec_0), $$Bool_and($$Nat_is_eq(_asked_0, _answered_0), $$Bool_not($$any_role_lt(_nodes_0, 0, 3))))), {$: "AAddGrill", "last": $$nat_ge(_answered_0, _max_rounds_0)}, (_cap_0 < _x_1 ? 0 : _cap_0 - _x_1)), $$rule_paid($$Bool_and($$is_me(_mode_0), $$Bool_not($$any_role_lt(_nodes_0, 0, 4))), {$: "AAddGrill", "last": false}, (_cap_0 < _x_2 ? 0 : _cap_0 - _x_2)))));
}

function $pv2_cells(_b_0, _laws_0, _nodes_0) {
  if (_b_0) {
    return $law_cells(_laws_0, _nodes_0);
  } else {
    return {$: "Nil"};
  }
}

function $pv2_rule(_b_0, _laws_0, _nodes_0, _cap_0) {
  const _x_0 = $$count_running(_nodes_0);
  return $gate_cells($$pv2_cells(_b_0, _laws_0, _nodes_0), (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0));
}

function $pv3_pos(_pos_0, _gen_rounds_0) {
  if (_pos_0) {
    return {$: "Con", "head": {$: "AAddLawGen", "fix": $$fix_kind(_gen_rounds_0)}, "tail": {$: "Nil"}};
  } else {
    return {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}};
  }
}

function $pv3_act(_ok_0, _pos_0, _gen_rounds_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return $pv3_pos(_pos_0, _gen_rounds_0);
  }
}

function $verify_phase(_nodes_0, _cap_0, _laws_0, _laws_ok_0, _gen_rounds_0) {
  const _x_0 = $$count_running(_nodes_0);
  return $pick($$rule_paid($$Bool_not($$any_role_lt(_nodes_0, 2, 4)), {$: "AAddLawGen", "fix": {$: "FKFree"}}, (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$pv2_rule($$Bool_and(_laws_ok_0, $$Bool_not($$any_role_lt(_nodes_0, 2, 3))), _laws_0, _nodes_0, _cap_0), $$pick($$pv3_act($$Bool_and($$any_held(_nodes_0, _laws_0), $$Bool_not($$any_status_lt(_nodes_0, 2))), $$nat_pos(_cap_0), _gen_rounds_0), $$rule_free($$Bool_and($$Bool_not($$any_status_lt(_nodes_0, 3)), $$Bool_and(_laws_ok_0, $$Bool_and($$laws_nonempty(_laws_0), $$all_law_valid(_laws_0)))), {$: "AEndPhase"}))));
}

function $exec_idle_rules(_nodes_0, _cap_0, _tests_0, _faults_0, _fix_rounds_0, _max_fix_0, _passed_0, _report_0) {
  const _x_0 = $$count_running(_nodes_0);
  const _x_1 = $$count_running(_nodes_0);
  const _x_2 = $$count_running(_nodes_0);
  return $pick($$rule_free($$Bool_and($$Bool_not(_passed_0), $$Bool_and($$Nat_is_eq(_faults_0, _fix_rounds_0), $$Bool_not(_tests_0))), {$: "ARunTests"}), $$pick($$rule_paid($$Bool_and($$Bool_not(_passed_0), $$Bool_and($$Nat_is_eq(_faults_0, _fix_rounds_0), _tests_0)), {$: "AAddCheck"}, (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$rule_paid($$Bool_and($$nat_lt(_fix_rounds_0, _faults_0), $$nat_lt(_fix_rounds_0, _max_fix_0)), {$: "AAddFix"}, (_cap_0 < _x_1 ? 0 : _cap_0 - _x_1)), $$pick($$rule_free($$Bool_and($$nat_lt(_fix_rounds_0, _faults_0), $$Bool_not($$nat_lt(_fix_rounds_0, _max_fix_0))), {$: "AStop"}), $$pick($$rule_paid($$Bool_and(_passed_0, $$Bool_not($$any_role_lt(_nodes_0, 7, 4))), {$: "AAddCommit"}, (_cap_0 < _x_2 ? 0 : _cap_0 - _x_2)), $$pick($$rule_free($$Bool_and(_passed_0, $$Bool_and($$any_role_fin(_nodes_0, 7), $$Bool_not(_report_0))), {$: "AWriteReport"}), $$rule_free($$Bool_and(_passed_0, $$Bool_and($$any_role_fin(_nodes_0, 7), _report_0)), {$: "AEndPhase"})))))));
}

function $exec_gate(_ok_0, _nodes_0, _cap_0, _tests_0, _faults_0, _fix_rounds_0, _max_fix_0, _passed_0, _report_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return $exec_idle_rules(_nodes_0, _cap_0, _tests_0, _faults_0, _fix_rounds_0, _max_fix_0, _passed_0, _report_0);
  }
}

function $exec_phase(_nodes_0, _cap_0, _planned_0, _tests_0, _faults_0, _fix_rounds_0, _max_fix_0, _passed_0, _report_0) {
  const _x_0 = $$count_running(_nodes_0);
  return $pick($$rule_paid($$Bool_not($$any_role_lt(_nodes_0, 4, 4)), {$: "AAddBrief"}, (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$rule_free($$Bool_and($$any_role_fin(_nodes_0, 4), $$Bool_not(_planned_0)), {$: "AAddImpls"}), $$exec_gate($$Bool_and(_planned_0, $$Bool_not($$any_status_lt(_nodes_0, 3))), _nodes_0, _cap_0, _tests_0, _faults_0, _fix_rounds_0, _max_fix_0, _passed_0, _report_0)));
}

function $grill_next(_s_0) {
  const _nodes_0 = _s_0["nodes"];
  const _cap_0 = _s_0["cap"];
  const _t_0 = _s_0["paused"];
  if (_t_0) {
    return {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}};
  } else {
    const _mode_1 = _s_0["mode"];
    const _asked_1 = _s_0["asked"];
    const _answered_1 = _s_0["answered"];
    const _max_rounds_1 = _s_0["max_rounds"];
    const _spec_1 = _s_0["spec"];
    return $solve(_nodes_0, _cap_0, {$: "Nil"}, $$grill_phase(_nodes_0, _cap_0, _mode_1, _asked_1, _answered_1, _max_rounds_1, _spec_1));
  }
}

function $verify_next(_s_0) {
  const _nodes_0 = _s_0["nodes"];
  const _laws_0 = _s_0["laws"];
  const _laws_ok_0 = _s_0["laws_ok"];
  const _cap_0 = _s_0["cap"];
  const _t_0 = _s_0["paused"];
  if (_t_0) {
    return {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}};
  } else {
    const _gen_rounds_1 = _s_0["gen_rounds"];
    return $solve(_nodes_0, _cap_0, _laws_0, $$verify_phase(_nodes_0, _cap_0, _laws_0, _laws_ok_0, _gen_rounds_1));
  }
}

function $exec_next(_s_0) {
  const _nodes_0 = _s_0["nodes"];
  const _cap_0 = _s_0["cap"];
  const _t_0 = _s_0["paused"];
  if (_t_0) {
    return {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}};
  } else {
    const _planned_1 = _s_0["planned"];
    const _tests_1 = _s_0["tests"];
    const _faults_1 = _s_0["faults"];
    const _fix_rounds_1 = _s_0["fix_rounds"];
    const _max_fix_1 = _s_0["max_fix"];
    const _passed_1 = _s_0["passed"];
    const _report_1 = _s_0["report"];
    return $solve(_nodes_0, _cap_0, {$: "Nil"}, $$exec_phase(_nodes_0, _cap_0, _planned_1, _tests_1, _faults_1, _fix_rounds_1, _max_fix_1, _passed_1, _report_1));
  }
}

function $Bool_not(_b_0) {
  if (!_b_0) {
    return true;
  } else {
    return false;
  }
}

function $Nat_is_eq(_a_0, _b_0) {
  return $Cmp_is_eq(cmp_new(_a_0, _b_0));
}

function $Bool_and(_a_0, _b_0) {
  if (!_a_0) {
    return false;
  } else {
    return _b_0;
  }
}

function $Cmp_is_eq(_c_0) {
  if (_c_0.$ === "EQ") {
    return true;
  } else {
    return false;
  }
}

const $$nat_lt = $nat_lt;
const $$app = $app;
const $$cell_app = $cell_app;
const $$nat_pos = $nat_pos;
const $$gate_cells = $gate_cells;
const $$paid_if = $paid_if;
const $$unpaid_if = $unpaid_if;
const $$n_status = $n_status;
const $$any_status_lt = $any_status_lt;
const $$n_role = $n_role;
const $$Nat_is_eq = $Nat_is_eq;
const $$Bool_and = $Bool_and;
const $$any_role_lt = $any_role_lt;
const $$any_role_fin = $any_role_fin;
const $$count_running = $count_running;
const $$n_id = $n_id;
const $$node_is_id = $node_is_id;
const $$find_node = $find_node;
const $$n_blocked = $n_blocked;
const $$Bool_not = $Bool_not;
const $$n_same = $n_same;
const $$role_code = $role_code;
const $$skip_status = $skip_status;
const $$skip_one = $skip_one;
const $$has_triage_skip = $has_triage_skip;
const $$law_idx_is = $law_idx_is;
const $$law_proof = $law_proof;
const $$law_proof_of = $law_proof_of;
const $$proof_is_valid = $proof_is_valid;
const $$all_law_valid = $all_law_valid;
const $$n_outcome = $n_outcome;
const $$out_is_cex = $out_is_cex;
const $$n_law = $n_law;
const $$proof_stale_for = $proof_stale_for;
const $$held_one = $held_one;
const $$any_held = $any_held;
const $$law_needs_prove = $law_needs_prove;
const $$law_cell = $law_cell;
const $$law_cells = $law_cells;
const $$judge_out = $judge_out;
const $$judge_one = $judge_one;
const $$judge_cells = $judge_cells;
const $$found_fail_unb = $found_fail_unb;
const $$found_same2 = $found_same2;
const $$n_target = $n_target;
const $$n_used = $n_used;
const $$triage_one = $triage_one;
const $$triage_cells = $triage_cells;
const $$nat_ge2 = $nat_ge2;
const $$out_is_sig2 = $out_is_sig2;
const $$fail_one = $fail_one;
const $$fail_cells = $fail_cells;
const $$n_wave = $n_wave;
const $$lower_ok = $lower_ok;
const $$lower_done = $lower_done;
const $$wave_ok = $wave_ok;
const $$start_one = $start_one;
const $$start_cells = $start_cells;
const $$gate_list = $gate_list;
const $$pick = $pick;
const $$rule_free = $rule_free;
const $$rule_paid = $rule_paid;
const $$is_auto = $is_auto;
const $$nat_ge = $nat_ge;
const $$is_me = $is_me;
const $$pv2_cells = $pv2_cells;
const $$fix_kind = $fix_kind;
const $$pv2_rule = $pv2_rule;
const $$pv3_act = $pv3_act;
const $$laws_nonempty = $laws_nonempty;
const $$exec_gate = $exec_gate;
const $$grill_phase = $grill_phase;
const $$verify_phase = $verify_phase;
const $$exec_phase = $exec_phase;export default {
  "nat_pos": run_lib((a0) => run_loop($nat_pos(nat_in(a0))), 1),
  "nat_lt": run_lib((a0,a1) => run_loop($nat_lt(nat_in(a0),nat_in(a1))), 2),
  "nat_ge": run_lib((a0,a1) => run_loop($nat_ge(nat_in(a0),nat_in(a1))), 2),
  "nat_ge2": run_lib((a0) => run_loop($nat_ge2(nat_in(a0))), 1),
  "nat_if": run_lib((a0,a1) => run_loop($nat_if(a0,nat_in(a1))), 2),
  "fix_kind": run_lib((a0) => run_loop($fix_kind(nat_in(a0))), 1),
  "pick": run_lib((a0,a1) => run_loop($pick(a0,a1)), 2),
  "app": run_lib((a0,a1) => run_loop($app(a0,a1)), 2),
  "cell_app": run_lib((a0,a1) => run_loop($cell_app(a0,a1)), 2),
  "gate_list": run_lib((a0,a1) => run_loop($gate_list(a0,a1)), 2),
  "cell_if": run_lib((a0,a1,a2) => run_loop($cell_if(a0,a1,a2)), 3),
  "unpaid_if": run_lib((a0,a1) => run_loop($unpaid_if(a0,a1)), 2),
  "paid_if": run_lib((a0,a1) => run_loop($paid_if(a0,a1)), 2),
  "cell_choose": run_lib((a0,a1,a2,a3,a4) => run_loop($cell_choose(a0,a1,a2,a3,a4)), 5),
  "gate_cells": run_lib((a0,a1) => run_loop($gate_cells(a0,nat_in(a1))), 2),
  "rule_paid": run_lib((a0,a1,a2) => run_loop($rule_paid(a0,a1,nat_in(a2))), 3),
  "rule_free": run_lib((a0,a1) => run_loop($rule_free(a0,a1)), 2),
  "status_code": run_lib((a0) => run_loop($status_code(a0)), 1),
  "role_code": run_lib((a0) => run_loop($role_code(a0)), 1),
  "n_id": run_lib((a0) => run_loop($n_id(a0)), 1),
  "n_role": run_lib((a0) => run_loop($n_role(a0)), 1),
  "n_law": run_lib((a0) => run_loop($n_law(a0)), 1),
  "n_target": run_lib((a0) => run_loop($n_target(a0)), 1),
  "n_wave": run_lib((a0) => run_loop($n_wave(a0)), 1),
  "n_status": run_lib((a0) => run_loop($n_status(a0)), 1),
  "n_outcome": run_lib((a0) => run_loop($n_outcome(a0)), 1),
  "n_same": run_lib((a0) => run_loop($n_same(a0)), 1),
  "n_blocked": run_lib((a0) => run_loop($n_blocked(a0)), 1),
  "n_used": run_lib((a0) => run_loop($n_used(a0)), 1),
  "out_is_cex": run_lib((a0) => run_loop($out_is_cex(a0)), 1),
  "out_is_sig2": run_lib((a0) => run_loop($out_is_sig2(a0)), 1),
  "any_status_lt": run_lib((a0,a1) => run_loop($any_status_lt(a0,nat_in(a1))), 2),
  "any_role_lt": run_lib((a0,a1,a2) => run_loop($any_role_lt(a0,nat_in(a1),nat_in(a2))), 3),
  "any_role_fin": run_lib((a0,a1) => run_loop($any_role_fin(a0,nat_in(a1))), 2),
  "count_running": run_lib((a0) => run_loop($count_running(a0)), 1),
  "node_is_id": run_lib((a0,a1) => run_loop($node_is_id(a0,nat_in(a1))), 2),
  "find_pick": run_lib((a0,a1,a2) => run_loop($find_pick(a0,a1,a2)), 3),
  "find_node": run_lib((a0,a1) => run_loop($find_node(a0,nat_in(a1))), 2),
  "found_fail_unb": run_lib((a0) => run_loop($found_fail_unb(a0)), 1),
  "found_same2": run_lib((a0) => run_loop($found_same2(a0)), 1),
  "found_fin": run_lib((a0) => run_loop($found_fin(a0)), 1),
  "found_fin_by_id": run_lib((a0,a1) => run_loop($found_fin_by_id(a0,nat_in(a1))), 2),
  "skip_status": run_lib((a0,a1) => run_loop($skip_status(a0,a1)), 2),
  "skip_one": run_lib((a0,a1) => run_loop($skip_one(a0,nat_in(a1))), 2),
  "has_triage_skip": run_lib((a0,a1) => run_loop($has_triage_skip(a0,nat_in(a1))), 2),
  "law_idx_is": run_lib((a0,a1) => run_loop($law_idx_is(a0,nat_in(a1))), 2),
  "law_proof_of": run_lib((a0) => run_loop($law_proof_of(a0)), 1),
  "law_pick": run_lib((a0,a1,a2) => run_loop($law_pick(a0,a1,a2)), 3),
  "law_proof": run_lib((a0,a1) => run_loop($law_proof(a0,nat_in(a1))), 2),
  "proof_stale_for": run_lib((a0,a1) => run_loop($proof_stale_for(a0,nat_in(a1))), 2),
  "proof_is_valid": run_lib((a0) => run_loop($proof_is_valid(a0)), 1),
  "all_law_valid": run_lib((a0) => run_loop($all_law_valid(a0)), 1),
  "laws_nonempty": run_lib((a0) => run_loop($laws_nonempty(a0)), 1),
  "held_one": run_lib((a0,a1) => run_loop($held_one(a0,a1)), 2),
  "any_held": run_lib((a0,a1) => run_loop($any_held(a0,a1)), 2),
  "law_needs_prove": run_lib((a0,a1) => run_loop($law_needs_prove(a0,a1)), 2),
  "law_cell": run_lib((a0,a1) => run_loop($law_cell(a0,a1)), 2),
  "law_cells": run_lib((a0,a1) => run_loop($law_cells(a0,a1)), 2),
  "judge_out": run_lib((a0,a1) => run_loop($judge_out(nat_in(a0),a1)), 2),
  "judge_one": run_lib((a0) => run_loop($judge_one(a0)), 1),
  "judge_cells": run_lib((a0) => run_loop($judge_cells(a0)), 1),
  "retry_cells": run_lib((a0,a1,a2) => run_loop($retry_cells(a0,a1,nat_in(a2))), 3),
  "giveup_cells": run_lib((a0,a1) => run_loop($giveup_cells(a0,nat_in(a1))), 2),
  "triage_by": run_lib((a0,a1,a2) => run_loop($triage_by(a0,nat_in(a1),a2)), 3),
  "triage_gate": run_lib((a0,a1,a2) => run_loop($triage_gate(a0,a1,a2)), 3),
  "triage_one": run_lib((a0,a1) => run_loop($triage_one(a0,a1)), 2),
  "triage_cells": run_lib((a0,a1) => run_loop($triage_cells(a0,a1)), 2),
  "start_again": run_lib((a0,a1) => run_loop($start_again(a0,nat_in(a1))), 2),
  "fail_branch": run_lib((a0,a1,a2,a3,a4) => run_loop($fail_branch(a0,a1,a2,a3,nat_in(a4))), 5),
  "fail_gate": run_lib((a0,a1,a2) => run_loop($fail_gate(a0,a1,a2)), 3),
  "fail_one": run_lib((a0,a1,a2) => run_loop($fail_one(a0,a1,a2)), 3),
  "fail_cells": run_lib((a0,a1,a2) => run_loop($fail_cells(a0,a1,a2)), 3),
  "lower_ok": run_lib((a0,a1) => run_loop($lower_ok(a0,nat_in(a1))), 2),
  "lower_done": run_lib((a0,a1) => run_loop($lower_done(a0,nat_in(a1))), 2),
  "wave_gate": run_lib((a0,a1,a2) => run_loop($wave_gate(a0,a1,a2)), 3),
  "wave_ok": run_lib((a0,a1) => run_loop($wave_ok(a0,a1)), 2),
  "start_gate": run_lib((a0,a1) => run_loop($start_gate(a0,a1)), 2),
  "start_one": run_lib((a0,a1) => run_loop($start_one(a0,a1)), 2),
  "start_cells": run_lib((a0,a1) => run_loop($start_cells(a0,a1)), 2),
  "solve": run_lib((a0,a1,a2,a3) => run_loop($solve(a0,nat_in(a1),a2,a3)), 4),
  "is_auto": run_lib((a0) => run_loop($is_auto(a0)), 1),
  "is_me": run_lib((a0) => run_loop($is_me(a0)), 1),
  "grill_phase": run_lib((a0,a1,a2,a3,a4,a5,a6) => run_loop($grill_phase(a0,nat_in(a1),a2,nat_in(a3),nat_in(a4),nat_in(a5),a6)), 7),
  "pv2_cells": run_lib((a0,a1,a2) => run_loop($pv2_cells(a0,a1,a2)), 3),
  "pv2_rule": run_lib((a0,a1,a2,a3) => run_loop($pv2_rule(a0,a1,a2,nat_in(a3))), 4),
  "pv3_pos": run_lib((a0,a1) => run_loop($pv3_pos(a0,nat_in(a1))), 2),
  "pv3_act": run_lib((a0,a1,a2) => run_loop($pv3_act(a0,a1,nat_in(a2))), 3),
  "verify_phase": run_lib((a0,a1,a2,a3,a4) => run_loop($verify_phase(a0,nat_in(a1),a2,a3,nat_in(a4))), 5),
  "exec_idle_rules": run_lib((a0,a1,a2,a3,a4,a5,a6,a7) => run_loop($exec_idle_rules(a0,nat_in(a1),a2,nat_in(a3),nat_in(a4),nat_in(a5),a6,a7)), 8),
  "exec_gate": run_lib((a0,a1,a2,a3,a4,a5,a6,a7,a8) => run_loop($exec_gate(a0,a1,nat_in(a2),a3,nat_in(a4),nat_in(a5),nat_in(a6),a7,a8)), 9),
  "exec_phase": run_lib((a0,a1,a2,a3,a4,a5,a6,a7,a8) => run_loop($exec_phase(a0,nat_in(a1),a2,a3,nat_in(a4),nat_in(a5),nat_in(a6),a7,a8)), 9),
  "grill_next": run_lib((a0) => run_loop($grill_next(a0)), 1),
  "verify_next": run_lib((a0) => run_loop($verify_next(a0)), 1),
  "exec_next": run_lib((a0) => run_loop($exec_next(a0)), 1),
};
