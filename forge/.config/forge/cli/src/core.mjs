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

function $nat_if(_b_0, _r_0) {
  if (_b_0) {
    return nat_chk(_r_0 + 1);
  } else {
    return _r_0;
  }
}

function $nat_ge2(_n_0) {
  if (_n_0 == 0) {
    return false;
  } else if (_n_0 == 1) {
    return false;
  } else {
    return true;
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

function $st_active(_s_0) {
  if (_s_0.$ === "SPend") {
    return true;
  } else if (_s_0.$ === "SRun") {
    return true;
  } else if (_s_0.$ === "SFail") {
    return false;
  } else {
    return false;
  }
}

function $st_run(_s_0) {
  if (_s_0.$ === "SRun") {
    return true;
  } else if (_s_0.$ === "SPend") {
    return false;
  } else if (_s_0.$ === "SFail") {
    return false;
  } else {
    return false;
  }
}

function $st_pend(_s_0) {
  if (_s_0.$ === "SPend") {
    return true;
  } else if (_s_0.$ === "SRun") {
    return false;
  } else if (_s_0.$ === "SFail") {
    return false;
  } else {
    return false;
  }
}

function $st_fail(_s_0) {
  if (_s_0.$ === "SFail") {
    return true;
  } else if (_s_0.$ === "SPend") {
    return false;
  } else if (_s_0.$ === "SRun") {
    return false;
  } else {
    return false;
  }
}

function $st_fin(_s_0) {
  if (_s_0.$ === "SFin") {
    return true;
  } else if (_s_0.$ === "SPend") {
    return false;
  } else if (_s_0.$ === "SRun") {
    return false;
  } else {
    return false;
  }
}

function $is_triage(_r_0) {
  if (_r_0.$ === "RTriage") {
    return true;
  } else if (_r_0.$ === "RProve") {
    return false;
  } else if (_r_0.$ === "RFix") {
    return false;
  } else {
    return false;
  }
}

function $is_fix(_r_0) {
  if (_r_0.$ === "RFix") {
    return true;
  } else if (_r_0.$ === "RProve") {
    return false;
  } else if (_r_0.$ === "RApprove") {
    return false;
  } else {
    return false;
  }
}

function $is_prove(_r_0) {
  if (_r_0.$ === "RProve") {
    return true;
  } else if (_r_0.$ === "RFix") {
    return false;
  } else if (_r_0.$ === "RApprove") {
    return false;
  } else {
    return false;
  }
}

function $outcome_waiting(_o_0) {
  if (_o_0.$ === "OWait") {
    return true;
  } else {
    return false;
  }
}

function $outcome_needs_grill(_o_0) {
  if (_o_0.$ === "ONeedsGrill") {
    return true;
  } else {
    return false;
  }
}

function $is_cex(_r_0, _o_0) {
  if (_r_0.$ === "RProve") {
    if (_o_0.$ === "OCex") {
      return true;
    } else {
      return false;
    }
  } else {
    return false;
  }
}

function $is_done_pair(_r_0, _o_0) {
  if (_r_0.$ === "RProve") {
    if (_o_0.$ === "OPass") {
      return true;
    } else {
      return false;
    }
  } else if (_r_0.$ === "RFix") {
    if (_o_0.$ === "OFixOk") {
      return true;
    } else if (_o_0.$ === "ONeedsGrill") {
      return true;
    } else {
      return false;
    }
  } else if (_r_0.$ === "RApprove") {
    if (_o_0.$ === "OApproved") {
      return true;
    } else if (_o_0.$ === "OSendFix") {
      return true;
    } else if (_o_0.$ === "ORegrill") {
      return true;
    } else {
      return false;
    }
  } else {
    if (_o_0.$ === "ORetry") {
      return true;
    } else if (_o_0.$ === "OGiveUp") {
      return true;
    } else {
      return false;
    }
  }
}

function $is_start_act(_a_0) {
  if (_a_0.$ === "AStart") {
    return true;
  } else if (_a_0.$ === "AAddProve") {
    return true;
  } else if (_a_0.$ === "AAddFix") {
    return true;
  } else if (_a_0.$ === "AAddApprove") {
    return true;
  } else if (_a_0.$ === "AAddTriage") {
    return true;
  } else if (_a_0.$ === "AJudgeDone") {
    return false;
  } else if (_a_0.$ === "AJudgeFail") {
    return false;
  } else if (_a_0.$ === "AEvolve") {
    return false;
  } else if (_a_0.$ === "ABlock") {
    return false;
  } else if (_a_0.$ === "AWrite") {
    return false;
  } else if (_a_0.$ === "AEndPhase") {
    return false;
  } else if (_a_0.$ === "AAgentApprove") {
    return false;
  } else if (_a_0.$ === "AOpenGate") {
    return false;
  } else if (_a_0.$ === "ARegrill") {
    return false;
  } else if (_a_0.$ === "AWait") {
    return false;
  } else {
    return false;
  }
}

function $node_active(_n_0) {
  const _status_0 = _n_0["status"];
  const _blocked_0 = _n_0["blocked"];
  const _x_0 = $$st_run(_status_0);
  const _x_1 = $$Bool_and($$st_pend(_status_0), $$Bool_not(_blocked_0));
  return (_x_0 || _x_1);
}

function $node_fail(_n_0) {
  const _status_0 = _n_0["status"];
  return $st_fail(_status_0);
}

function $node_fin(_n_0) {
  const _status_0 = _n_0["status"];
  return $st_fin(_status_0);
}

function $node_run(_n_0) {
  const _status_0 = _n_0["status"];
  return $st_run(_status_0);
}

function $any_active(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$node_active(_n_0);
    const _x_1 = $$any_active(_t_0);
    return (_x_0 || _x_1);
  }
}

function $any_failed(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$node_fail(_n_0);
    const _x_1 = $$any_failed(_t_0);
    return (_x_0 || _x_1);
  }
}

function $all_finished(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return true;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $Bool_and($$node_fin(_n_0), $$all_finished(_t_0));
  }
}

function $count_running(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return 0;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $nat_if($$node_run(_n_0), $$count_running(_t_0));
  }
}

function $node_is_fix_needs_grill(_n_0) {
  const _role_0 = _n_0["role"];
  const _status_0 = _n_0["status"];
  const _outcome_0 = _n_0["outcome"];
  return $Bool_and($$is_fix(_role_0), $$Bool_and($$st_fin(_status_0), $$outcome_needs_grill(_outcome_0)));
}

function $any_fix_needs_grill(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$node_is_fix_needs_grill(_n_0);
    const _x_1 = $$any_fix_needs_grill(_t_0);
    return (_x_0 || _x_1);
  }
}

function $node_id_is(_n_0, _id_0) {
  const _nid_0 = _n_0["id"];
  return $Nat_is_eq(_nid_0, _id_0);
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
    return $find_pick($$node_id_is(_n_0, _id_0), _n_0, $$find_node(_t_0, _id_0));
  }
}

function $node_fail_unblocked(_n_0) {
  const _status_0 = _n_0["status"];
  const _blocked_0 = _n_0["blocked"];
  return $Bool_and($$st_fail(_status_0), $$Bool_not(_blocked_0));
}

function $node_same2(_n_0) {
  const _same_0 = _n_0["same"];
  return $nat_ge2(_same_0);
}

function $found_usable(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $node_fail_unblocked(_n_0);
  } else {
    return false;
  }
}

function $found_same2(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $node_same2(_n_0);
  } else {
    return false;
  }
}

function $found_fin(_f_0) {
  if (_f_0.$ === "Hit") {
    const _n_0 = _f_0["node"];
    return $node_fin(_n_0);
  } else {
    return false;
  }
}

function $node_finished_by_id(_nodes_0, _id_0) {
  return $found_fin($$find_node(_nodes_0, _id_0));
}

function $triage_skips_one(_n_0, _id_0) {
  const _role_0 = _n_0["role"];
  const _target_0 = _n_0["target"];
  const _status_0 = _n_0["status"];
  const _blocked_0 = _n_0["blocked"];
  const _used_0 = _n_0["used"];
  const _x_0 = $$st_run(_status_0);
  const _x_1 = $$Bool_and($$st_pend(_status_0), $$Bool_not(_blocked_0));
  const _x_2 = (_x_0 || _x_1);
  const _x_3 = $$Bool_and($$st_fin(_status_0), $$Bool_not(_used_0));
  return $Bool_and($$is_triage(_role_0), $$Bool_and($$Nat_is_eq(_target_0, _id_0), (_x_2 || _x_3)));
}

function $has_triage_skip(_nodes_0, _id_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$triage_skips_one(_n_0, _id_0);
    const _x_1 = $$has_triage_skip(_t_0, _id_0);
    return (_x_0 || _x_1);
  }
}

function $inv_proof(_iv_0) {
  const _proof_0 = _iv_0["proof"];
  return _proof_0;
}

function $inv_idx_is(_iv_0, _idx_0) {
  const _ii_0 = _iv_0["idx"];
  return $Nat_is_eq(_ii_0, _idx_0);
}

function $proof_pick(_hit_0, _iv_0, _rest_0) {
  if (_hit_0) {
    return $inv_proof(_iv_0);
  } else {
    return _rest_0;
  }
}

function $proof_of(_invs_0, _idx_0) {
  if (_invs_0.$ === "Nil") {
    return {$: "PNone"};
  } else {
    const _iv_0 = _invs_0["head"];
    const _t_0 = _invs_0["tail"];
    return $proof_pick($$inv_idx_is(_iv_0, _idx_0), _iv_0, $$proof_of(_t_0, _idx_0));
  }
}

function $proof_valid_for(_p_0, _id_0) {
  if (_p_0.$ === "PValid") {
    const _x_0 = _p_0["node"];
    return $Nat_is_eq(_x_0, _id_0);
  } else if (_p_0.$ === "PStale") {
    return false;
  } else {
    return false;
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

function $proof_needs_prove(_p_0, _nodes_0) {
  if (_p_0.$ === "PNone") {
    return true;
  } else if (_p_0.$ === "PValid") {
    return false;
  } else {
    const _x_1 = _p_0["node"];
    return $node_finished_by_id(_nodes_0, _x_1);
  }
}

function $all_inv_valid(_invs_0) {
  if (_invs_0.$ === "Nil") {
    return true;
  } else {
    const _iv_0 = _invs_0["head"];
    const _t_0 = _invs_0["tail"];
    return $Bool_and($$proof_is_valid($$inv_proof(_iv_0)), $$all_inv_valid(_t_0));
  }
}

function $rule7_node(_n_0, _invs_0) {
  const _id_0 = _n_0["id"];
  const _role_0 = _n_0["role"];
  const _inv_0 = _n_0["inv"];
  const _status_0 = _n_0["status"];
  const _outcome_0 = _n_0["outcome"];
  const _blocked_0 = _n_0["blocked"];
  return $Bool_and($$is_prove(_role_0), $$Bool_and($$st_fail(_status_0), $$Bool_and($$Bool_not(_blocked_0), $$Bool_and($$is_cex(_role_0, _outcome_0), $$proof_valid_for($$proof_of(_invs_0, _inv_0), _id_0)))));
}

function $any_rule7(_nodes_0, _invs_0) {
  if (_nodes_0.$ === "Nil") {
    return false;
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    const _x_0 = $$rule7_node(_n_0, _invs_0);
    const _x_1 = $$any_rule7(_t_0, _invs_0);
    return (_x_0 || _x_1);
  }
}

function $act_app(_xs_0, _ys_0) {
  if (_xs_0.$ === "Nil") {
    return _ys_0;
  } else {
    const _h_0 = _xs_0["head"];
    const _t_0 = _xs_0["tail"];
    return {$: "Con", "head": _h_0, "tail": $$act_app(_t_0, _ys_0)};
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

function $nat_pos(_n_0) {
  if (_n_0 == 0) {
    return false;
  } else {
    return true;
  }
}

function $gate_list(_b_0, _xs_0) {
  if (_b_0) {
    return _xs_0;
  } else {
    return {$: "Nil"};
  }
}

function $choose_list(_b_0, _yes_0, _no_0) {
  if (_b_0) {
    return _yes_0;
  } else {
    return _no_0;
  }
}

function $cap_choose(_st_0, _pos_0, _a_0, _r_same_0, _r_dec_0) {
  if (!_st_0) {
    return {$: "Con", "head": _a_0, "tail": _r_same_0};
  } else {
    if (!_pos_0) {
      return _r_same_0;
    } else {
      return {$: "Con", "head": _a_0, "tail": _r_dec_0};
    }
  }
}

function $cap_go(_acts_0, _budget_0) {
  if (_acts_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _a_0 = _acts_0["head"];
    const _t_0 = _acts_0["tail"];
    return $cap_choose($$is_start_act(_a_0), $$nat_pos(_budget_0), _a_0, $$cap_go(_t_0, _budget_0), $$cap_go(_t_0, (_budget_0 < 1 ? 0 : _budget_0 - 1)));
  }
}

function $judge_plain(_id_0, _done_0, _cex_0) {
  if (_done_0) {
    return {$: "AJudgeDone", "node": _id_0};
  } else {
    if (_cex_0) {
      return {$: "AJudgeFail", "node": _id_0, "sig": 1};
    } else {
      return {$: "AJudgeFail", "node": _id_0, "sig": 3};
    }
  }
}

function $judge_act(_id_0, _role_0, _outcome_0) {
  if (_outcome_0.$ === "OBroken") {
    const _sig_0 = _outcome_0["sig"];
    return {$: "AJudgeFail", "node": _id_0, "sig": _sig_0};
  } else {
    return $judge_plain(_id_0, $$is_done_pair(_role_0, _outcome_0), $$is_cex(_role_0, _outcome_0));
  }
}

function $judge_if(_run_0, _wait_0, _id_0, _role_0, _outcome_0, _rest_0) {
  if (!_run_0) {
    return _rest_0;
  } else {
    if (_wait_0) {
      return _rest_0;
    } else {
      return {$: "Con", "head": $$judge_act(_id_0, _role_0, _outcome_0), "tail": _rest_0};
    }
  }
}

function $judge_node(_n_0, _rest_0) {
  const _id_0 = _n_0["id"];
  const _role_0 = _n_0["role"];
  const _status_0 = _n_0["status"];
  const _outcome_0 = _n_0["outcome"];
  return $judge_if($$st_run(_status_0), $$outcome_waiting(_outcome_0), _id_0, _role_0, _outcome_0, _rest_0);
}

function $judge_list(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $judge_node(_n_0, $$judge_list(_t_0));
  }
}

function $rule3(_nodes_0) {
  return $gate_list($$Bool_and($$Bool_not($$any_active(_nodes_0)), $$any_fix_needs_grill(_nodes_0)), {$: "Con", "head": {$: "ARegrill"}, "tail": {$: "Nil"}});
}

function $retry_acts(_ok_0, _same2_0, _target_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    if (_same2_0) {
      return {$: "Con", "head": {$: "AEvolve", "node": _target_0}, "tail": {$: "Con", "head": {$: "AStart", "node": _target_0}, "tail": {$: "Nil"}}};
    } else {
      return {$: "Con", "head": {$: "AStart", "node": _target_0}, "tail": {$: "Nil"}};
    }
  }
}

function $giveup_acts(_ok_0, _target_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return {$: "Con", "head": {$: "ABlock", "node": _target_0}, "tail": {$: "Nil"}};
  }
}

function $triage_by(_outcome_0, _target_0, _found_0) {
  if (_outcome_0.$ === "ORetry") {
    return $retry_acts($$found_usable(_found_0), $$found_same2(_found_0), _target_0);
  } else if (_outcome_0.$ === "OGiveUp") {
    return $giveup_acts($$found_usable(_found_0), _target_0);
  } else {
    return {$: "Nil"};
  }
}

function $triage_ready(_ready_0, _outcome_0, _target_0, _all_0) {
  if (!_ready_0) {
    return {$: "Nil"};
  } else {
    return $triage_by(_outcome_0, _target_0, $$find_node(_all_0, _target_0));
  }
}

function $triage_one(_n_0, _all_0) {
  const _role_0 = _n_0["role"];
  const _target_0 = _n_0["target"];
  const _status_0 = _n_0["status"];
  const _outcome_0 = _n_0["outcome"];
  const _used_0 = _n_0["used"];
  return $triage_ready($$Bool_and($$is_triage(_role_0), $$Bool_and($$st_fin(_status_0), $$Bool_not(_used_0))), _outcome_0, _target_0, _all_0);
}

function $triage_all(_all_0, _nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $act_app($$triage_one(_n_0, _all_0), $$triage_all(_all_0, _t_0));
  }
}

function $sig_of(_outcome_0) {
  if (_outcome_0.$ === "OBroken") {
    const _sig_0 = _outcome_0["sig"];
    return _sig_0;
  } else if (_outcome_0.$ === "OCex") {
    return 1;
  } else {
    return 3;
  }
}

function $start_evolve(_ge2_0, _id_0) {
  if (_ge2_0) {
    return {$: "Con", "head": {$: "AEvolve", "node": _id_0}, "tail": {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}}};
  } else {
    return {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}};
  }
}

function $fallback_pick(_b_0, _id_0) {
  if (_b_0) {
    return {$: "Con", "head": {$: "AAddTriage", "target": _id_0}, "tail": {$: "Nil"}};
  } else {
    return {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": {$: "Nil"}};
  }
}

function $fallback_acts(_id_0, _sig_0, _same_0) {
  const _x_0 = $$Nat_is_eq(_sig_0, 2);
  const _x_1 = $$nat_ge2(_same_0);
  return $fallback_pick((_x_0 || _x_1), _id_0);
}

function $cex_pick(_stale_0, _valid_0, _id_0, _same_0) {
  if (_stale_0) {
    return $start_evolve($$nat_ge2(_same_0), _id_0);
  } else {
    if (_valid_0) {
      return {$: "Nil"};
    } else {
      return $fallback_acts(_id_0, 1, _same_0);
    }
  }
}

function $fail_cex(_id_0, _p_0, _same_0) {
  return $cex_pick($$proof_stale_for(_p_0, _id_0), $$proof_valid_for(_p_0, _id_0), _id_0, _same_0);
}

function $fail_kind(_id_0, _role_0, _inv_0, _outcome_0, _same_0, _invs_0) {
  return $choose_list($$is_cex(_role_0, _outcome_0), $$fail_cex(_id_0, $$proof_of(_invs_0, _inv_0), _same_0), $$fallback_acts(_id_0, $$sig_of(_outcome_0), _same_0));
}

function $fail_gate(_ok_0, _id_0, _role_0, _inv_0, _outcome_0, _same_0, _invs_0) {
  if (!_ok_0) {
    return {$: "Nil"};
  } else {
    return $fail_kind(_id_0, _role_0, _inv_0, _outcome_0, _same_0, _invs_0);
  }
}

function $fail_one(_n_0, _all_0, _invs_0) {
  const _id_0 = _n_0["id"];
  const _role_0 = _n_0["role"];
  const _inv_0 = _n_0["inv"];
  const _status_0 = _n_0["status"];
  const _outcome_0 = _n_0["outcome"];
  const _same_0 = _n_0["same"];
  const _blocked_0 = _n_0["blocked"];
  return $fail_gate($$Bool_and($$st_fail(_status_0), $$Bool_and($$Bool_not(_blocked_0), $$Bool_not($$has_triage_skip(_all_0, _id_0)))), _id_0, _role_0, _inv_0, _outcome_0, _same_0, _invs_0);
}

function $fail_all(_all_0, _invs_0, _nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $act_app($$fail_one(_n_0, _all_0, _invs_0), $$fail_all(_all_0, _invs_0, _t_0));
  }
}

function $start_if(_b_0, _id_0, _rest_0) {
  if (_b_0) {
    return {$: "Con", "head": {$: "AStart", "node": _id_0}, "tail": _rest_0};
  } else {
    return _rest_0;
  }
}

function $pend_one(_n_0, _rest_0) {
  const _id_0 = _n_0["id"];
  const _status_0 = _n_0["status"];
  const _blocked_0 = _n_0["blocked"];
  return $start_if($$Bool_and($$st_pend(_status_0), $$Bool_not(_blocked_0)), _id_0, _rest_0);
}

function $start_pending(_nodes_0) {
  if (_nodes_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _n_0 = _nodes_0["head"];
    const _t_0 = _nodes_0["tail"];
    return $pend_one(_n_0, $$start_pending(_t_0));
  }
}

function $add_prove_if(_b_0, _idx_0, _rest_0) {
  if (_b_0) {
    return {$: "Con", "head": {$: "AAddProve", "inv": _idx_0}, "tail": _rest_0};
  } else {
    return _rest_0;
  }
}

function $inv_one(_iv_0, _nodes_0, _rest_0) {
  const _idx_0 = _iv_0["idx"];
  const _proof_0 = _iv_0["proof"];
  return $add_prove_if($$proof_needs_prove(_proof_0, _nodes_0), _idx_0, _rest_0);
}

function $prove_needed(_nodes_0, _invs_0) {
  if (_invs_0.$ === "Nil") {
    return {$: "Nil"};
  } else {
    const _iv_0 = _invs_0["head"];
    const _t_0 = _invs_0["tail"];
    return $inv_one(_iv_0, _nodes_0, $$prove_needed(_nodes_0, _t_0));
  }
}

function $add_or_stop(_room_0, _a_0) {
  if (_room_0) {
    return {$: "Con", "head": _a_0, "tail": {$: "Nil"}};
  } else {
    return {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}};
  }
}

function $rule7(_nodes_0, _invs_0, _fix_rounds_0, _cap_0) {
  return $gate_list($$Bool_and($$Bool_not($$any_active(_nodes_0)), $$any_rule7(_nodes_0, _invs_0)), $$add_or_stop($$nat_pos(_cap_0), {$: "AAddFix", "kind": $$fix_kind(_fix_rounds_0), "from_approver": false}));
}

function $rule8(_nodes_0) {
  return $gate_list($$any_active(_nodes_0), {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}});
}

function $rule9(_nodes_0) {
  return $gate_list($$Bool_not($$all_finished(_nodes_0)), {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}});
}

function $verdict_acts(_o_0, _room_0) {
  if (_o_0.$ === "OApproved") {
    return {$: "Con", "head": {$: "AEndPhase"}, "tail": {$: "Con", "head": {$: "AAgentApprove"}, "tail": {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}}}};
  } else if (_o_0.$ === "OSendFix") {
    return $add_or_stop(_room_0, {$: "AAddFix", "kind": {$: "FKFree"}, "from_approver": true});
  } else if (_o_0.$ === "ORegrill") {
    return {$: "Con", "head": {$: "ARegrill"}, "tail": {$: "Nil"}};
  } else {
    return {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}};
  }
}

function $agent_acts(_v_0, _room_0) {
  if (_v_0.$ === "VNone") {
    return $add_or_stop(_room_0, {$: "AAddApprove"});
  } else {
    const _o_0 = _v_0["outcome"];
    return $verdict_acts(_o_0, _room_0);
  }
}

function $owner_acts(_owner_0, _verdict_0, _room_0) {
  if (_owner_0.$ === "WhoMe") {
    return {$: "Con", "head": {$: "AEndPhase"}, "tail": {$: "Con", "head": {$: "AOpenGate"}, "tail": {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}}}};
  } else {
    return $agent_acts(_verdict_0, _room_0);
  }
}

function $written_pick(_written_0, _owner_0, _verdict_0, _room_0) {
  if (!_written_0) {
    return {$: "Con", "head": {$: "AWrite"}, "tail": {$: "Nil"}};
  } else {
    return $owner_acts(_owner_0, _verdict_0, _room_0);
  }
}

function $gate10(_g_0, _written_0, _owner_0, _verdict_0, _room_0) {
  if (!_g_0) {
    return {$: "Con", "head": {$: "AStop"}, "tail": {$: "Nil"}};
  } else {
    return $written_pick(_written_0, _owner_0, _verdict_0, _room_0);
  }
}

function $rule10(_nodes_0, _invs_0, _written_0, _owner_0, _verdict_0, _cap_0) {
  return $gate10($$Bool_and($$all_finished(_nodes_0), $$all_inv_valid(_invs_0)), _written_0, _owner_0, _verdict_0, $$nat_pos(_cap_0));
}

function $rest_rules(_nodes_0, _invs_0, _cap_0, _owner_0, _verdict_0, _fix_rounds_0, _written_0) {
  const _x_0 = $$count_running(_nodes_0);
  const _x_1 = $$count_running(_nodes_0);
  const _x_2 = $$count_running(_nodes_0);
  return $pick($$judge_list(_nodes_0), $$pick($$rule3(_nodes_0), $$pick($$cap_go($$triage_all(_nodes_0, _nodes_0), (_cap_0 < _x_0 ? 0 : _cap_0 - _x_0)), $$pick($$cap_go($$fail_all(_nodes_0, _invs_0, _nodes_0), (_cap_0 < _x_1 ? 0 : _cap_0 - _x_1)), $$pick($$cap_go($$act_app($$start_pending(_nodes_0), $$prove_needed(_nodes_0, _invs_0)), (_cap_0 < _x_2 ? 0 : _cap_0 - _x_2)), $$pick($$rule7(_nodes_0, _invs_0, _fix_rounds_0, _cap_0), $$pick($$rule8(_nodes_0), $$pick($$rule9(_nodes_0), $$rule10(_nodes_0, _invs_0, _written_0, _owner_0, _verdict_0, _cap_0)))))))));
}

function $verify_next(_s_0) {
  const _nodes_0 = _s_0["nodes"];
  const _invs_0 = _s_0["invs"];
  const _cap_0 = _s_0["cap"];
  const _t_0 = _s_0["paused"];
  if (_t_0) {
    return {$: "Con", "head": {$: "AWait"}, "tail": {$: "Nil"}};
  } else {
    const _owner_1 = _s_0["owner"];
    const _verdict_1 = _s_0["verdict"];
    const _fix_rounds_1 = _s_0["fix_rounds"];
    const _written_1 = _s_0["written"];
    return $rest_rules(_nodes_0, _invs_0, _cap_0, _owner_1, _verdict_1, _fix_rounds_1, _written_1);
  }
}

function $Bool_and(_a_0, _b_0) {
  if (!_a_0) {
    return false;
  } else {
    return _b_0;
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

function $Cmp_is_eq(_c_0) {
  if (_c_0.$ === "EQ") {
    return true;
  } else {
    return false;
  }
}

const $$st_run = $st_run;
const $$st_pend = $st_pend;
const $$Bool_not = $Bool_not;
const $$Bool_and = $Bool_and;
const $$node_active = $node_active;
const $$any_active = $any_active;
const $$node_fail = $node_fail;
const $$any_failed = $any_failed;
const $$node_fin = $node_fin;
const $$all_finished = $all_finished;
const $$node_run = $node_run;
const $$count_running = $count_running;
const $$is_fix = $is_fix;
const $$st_fin = $st_fin;
const $$outcome_needs_grill = $outcome_needs_grill;
const $$node_is_fix_needs_grill = $node_is_fix_needs_grill;
const $$any_fix_needs_grill = $any_fix_needs_grill;
const $$node_id_is = $node_id_is;
const $$find_node = $find_node;
const $$st_fail = $st_fail;
const $$is_triage = $is_triage;
const $$Nat_is_eq = $Nat_is_eq;
const $$triage_skips_one = $triage_skips_one;
const $$has_triage_skip = $has_triage_skip;
const $$inv_idx_is = $inv_idx_is;
const $$proof_of = $proof_of;
const $$inv_proof = $inv_proof;
const $$proof_is_valid = $proof_is_valid;
const $$all_inv_valid = $all_inv_valid;
const $$is_prove = $is_prove;
const $$is_cex = $is_cex;
const $$proof_valid_for = $proof_valid_for;
const $$rule7_node = $rule7_node;
const $$any_rule7 = $any_rule7;
const $$act_app = $act_app;
const $$is_start_act = $is_start_act;
const $$nat_pos = $nat_pos;
const $$cap_go = $cap_go;
const $$is_done_pair = $is_done_pair;
const $$judge_act = $judge_act;
const $$outcome_waiting = $outcome_waiting;
const $$judge_list = $judge_list;
const $$found_usable = $found_usable;
const $$found_same2 = $found_same2;
const $$triage_one = $triage_one;
const $$triage_all = $triage_all;
const $$nat_ge2 = $nat_ge2;
const $$proof_stale_for = $proof_stale_for;
const $$fail_cex = $fail_cex;
const $$sig_of = $sig_of;
const $$fallback_acts = $fallback_acts;
const $$fail_one = $fail_one;
const $$fail_all = $fail_all;
const $$start_pending = $start_pending;
const $$proof_needs_prove = $proof_needs_prove;
const $$prove_needed = $prove_needed;
const $$fix_kind = $fix_kind;
const $$add_or_stop = $add_or_stop;
const $$rule3 = $rule3;
const $$rule7 = $rule7;
const $$rule8 = $rule8;
const $$rule9 = $rule9;
const $$rule10 = $rule10;
const $$pick = $pick;export default {
  "nat_if": run_lib((a0,a1) => run_loop($nat_if(a0,nat_in(a1))), 2),
  "nat_ge2": run_lib((a0) => run_loop($nat_ge2(nat_in(a0))), 1),
  "fix_kind": run_lib((a0) => run_loop($fix_kind(nat_in(a0))), 1),
  "st_active": run_lib((a0) => run_loop($st_active(a0)), 1),
  "st_run": run_lib((a0) => run_loop($st_run(a0)), 1),
  "st_pend": run_lib((a0) => run_loop($st_pend(a0)), 1),
  "st_fail": run_lib((a0) => run_loop($st_fail(a0)), 1),
  "st_fin": run_lib((a0) => run_loop($st_fin(a0)), 1),
  "is_triage": run_lib((a0) => run_loop($is_triage(a0)), 1),
  "is_fix": run_lib((a0) => run_loop($is_fix(a0)), 1),
  "is_prove": run_lib((a0) => run_loop($is_prove(a0)), 1),
  "outcome_waiting": run_lib((a0) => run_loop($outcome_waiting(a0)), 1),
  "outcome_needs_grill": run_lib((a0) => run_loop($outcome_needs_grill(a0)), 1),
  "is_cex": run_lib((a0,a1) => run_loop($is_cex(a0,a1)), 2),
  "is_done_pair": run_lib((a0,a1) => run_loop($is_done_pair(a0,a1)), 2),
  "is_start_act": run_lib((a0) => run_loop($is_start_act(a0)), 1),
  "node_active": run_lib((a0) => run_loop($node_active(a0)), 1),
  "node_fail": run_lib((a0) => run_loop($node_fail(a0)), 1),
  "node_fin": run_lib((a0) => run_loop($node_fin(a0)), 1),
  "node_run": run_lib((a0) => run_loop($node_run(a0)), 1),
  "any_active": run_lib((a0) => run_loop($any_active(a0)), 1),
  "any_failed": run_lib((a0) => run_loop($any_failed(a0)), 1),
  "all_finished": run_lib((a0) => run_loop($all_finished(a0)), 1),
  "count_running": run_lib((a0) => run_loop($count_running(a0)), 1),
  "node_is_fix_needs_grill": run_lib((a0) => run_loop($node_is_fix_needs_grill(a0)), 1),
  "any_fix_needs_grill": run_lib((a0) => run_loop($any_fix_needs_grill(a0)), 1),
  "node_id_is": run_lib((a0,a1) => run_loop($node_id_is(a0,nat_in(a1))), 2),
  "find_pick": run_lib((a0,a1,a2) => run_loop($find_pick(a0,a1,a2)), 3),
  "find_node": run_lib((a0,a1) => run_loop($find_node(a0,nat_in(a1))), 2),
  "node_fail_unblocked": run_lib((a0) => run_loop($node_fail_unblocked(a0)), 1),
  "node_same2": run_lib((a0) => run_loop($node_same2(a0)), 1),
  "found_usable": run_lib((a0) => run_loop($found_usable(a0)), 1),
  "found_same2": run_lib((a0) => run_loop($found_same2(a0)), 1),
  "found_fin": run_lib((a0) => run_loop($found_fin(a0)), 1),
  "node_finished_by_id": run_lib((a0,a1) => run_loop($node_finished_by_id(a0,nat_in(a1))), 2),
  "triage_skips_one": run_lib((a0,a1) => run_loop($triage_skips_one(a0,nat_in(a1))), 2),
  "has_triage_skip": run_lib((a0,a1) => run_loop($has_triage_skip(a0,nat_in(a1))), 2),
  "inv_proof": run_lib((a0) => run_loop($inv_proof(a0)), 1),
  "inv_idx_is": run_lib((a0,a1) => run_loop($inv_idx_is(a0,nat_in(a1))), 2),
  "proof_pick": run_lib((a0,a1,a2) => run_loop($proof_pick(a0,a1,a2)), 3),
  "proof_of": run_lib((a0,a1) => run_loop($proof_of(a0,nat_in(a1))), 2),
  "proof_valid_for": run_lib((a0,a1) => run_loop($proof_valid_for(a0,nat_in(a1))), 2),
  "proof_stale_for": run_lib((a0,a1) => run_loop($proof_stale_for(a0,nat_in(a1))), 2),
  "proof_is_valid": run_lib((a0) => run_loop($proof_is_valid(a0)), 1),
  "proof_needs_prove": run_lib((a0,a1) => run_loop($proof_needs_prove(a0,a1)), 2),
  "all_inv_valid": run_lib((a0) => run_loop($all_inv_valid(a0)), 1),
  "rule7_node": run_lib((a0,a1) => run_loop($rule7_node(a0,a1)), 2),
  "any_rule7": run_lib((a0,a1) => run_loop($any_rule7(a0,a1)), 2),
  "act_app": run_lib((a0,a1) => run_loop($act_app(a0,a1)), 2),
  "pick": run_lib((a0,a1) => run_loop($pick(a0,a1)), 2),
  "nat_pos": run_lib((a0) => run_loop($nat_pos(nat_in(a0))), 1),
  "gate_list": run_lib((a0,a1) => run_loop($gate_list(a0,a1)), 2),
  "choose_list": run_lib((a0,a1,a2) => run_loop($choose_list(a0,a1,a2)), 3),
  "cap_choose": run_lib((a0,a1,a2,a3,a4) => run_loop($cap_choose(a0,a1,a2,a3,a4)), 5),
  "cap_go": run_lib((a0,a1) => run_loop($cap_go(a0,nat_in(a1))), 2),
  "judge_plain": run_lib((a0,a1,a2) => run_loop($judge_plain(nat_in(a0),a1,a2)), 3),
  "judge_act": run_lib((a0,a1,a2) => run_loop($judge_act(nat_in(a0),a1,a2)), 3),
  "judge_if": run_lib((a0,a1,a2,a3,a4,a5) => run_loop($judge_if(a0,a1,nat_in(a2),a3,a4,a5)), 6),
  "judge_node": run_lib((a0,a1) => run_loop($judge_node(a0,a1)), 2),
  "judge_list": run_lib((a0) => run_loop($judge_list(a0)), 1),
  "rule3": run_lib((a0) => run_loop($rule3(a0)), 1),
  "retry_acts": run_lib((a0,a1,a2) => run_loop($retry_acts(a0,a1,nat_in(a2))), 3),
  "giveup_acts": run_lib((a0,a1) => run_loop($giveup_acts(a0,nat_in(a1))), 2),
  "triage_by": run_lib((a0,a1,a2) => run_loop($triage_by(a0,nat_in(a1),a2)), 3),
  "triage_ready": run_lib((a0,a1,a2,a3) => run_loop($triage_ready(a0,a1,nat_in(a2),a3)), 4),
  "triage_one": run_lib((a0,a1) => run_loop($triage_one(a0,a1)), 2),
  "triage_all": run_lib((a0,a1) => run_loop($triage_all(a0,a1)), 2),
  "sig_of": run_lib((a0) => run_loop($sig_of(a0)), 1),
  "start_evolve": run_lib((a0,a1) => run_loop($start_evolve(a0,nat_in(a1))), 2),
  "fallback_pick": run_lib((a0,a1) => run_loop($fallback_pick(a0,nat_in(a1))), 2),
  "fallback_acts": run_lib((a0,a1,a2) => run_loop($fallback_acts(nat_in(a0),nat_in(a1),nat_in(a2))), 3),
  "cex_pick": run_lib((a0,a1,a2,a3) => run_loop($cex_pick(a0,a1,nat_in(a2),nat_in(a3))), 4),
  "fail_cex": run_lib((a0,a1,a2) => run_loop($fail_cex(nat_in(a0),a1,nat_in(a2))), 3),
  "fail_kind": run_lib((a0,a1,a2,a3,a4,a5) => run_loop($fail_kind(nat_in(a0),a1,nat_in(a2),a3,nat_in(a4),a5)), 6),
  "fail_gate": run_lib((a0,a1,a2,a3,a4,a5,a6) => run_loop($fail_gate(a0,nat_in(a1),a2,nat_in(a3),a4,nat_in(a5),a6)), 7),
  "fail_one": run_lib((a0,a1,a2) => run_loop($fail_one(a0,a1,a2)), 3),
  "fail_all": run_lib((a0,a1,a2) => run_loop($fail_all(a0,a1,a2)), 3),
  "start_if": run_lib((a0,a1,a2) => run_loop($start_if(a0,nat_in(a1),a2)), 3),
  "pend_one": run_lib((a0,a1) => run_loop($pend_one(a0,a1)), 2),
  "start_pending": run_lib((a0) => run_loop($start_pending(a0)), 1),
  "add_prove_if": run_lib((a0,a1,a2) => run_loop($add_prove_if(a0,nat_in(a1),a2)), 3),
  "inv_one": run_lib((a0,a1,a2) => run_loop($inv_one(a0,a1,a2)), 3),
  "prove_needed": run_lib((a0,a1) => run_loop($prove_needed(a0,a1)), 2),
  "add_or_stop": run_lib((a0,a1) => run_loop($add_or_stop(a0,a1)), 2),
  "rule7": run_lib((a0,a1,a2,a3) => run_loop($rule7(a0,a1,nat_in(a2),nat_in(a3))), 4),
  "rule8": run_lib((a0) => run_loop($rule8(a0)), 1),
  "rule9": run_lib((a0) => run_loop($rule9(a0)), 1),
  "verdict_acts": run_lib((a0,a1) => run_loop($verdict_acts(a0,a1)), 2),
  "agent_acts": run_lib((a0,a1) => run_loop($agent_acts(a0,a1)), 2),
  "owner_acts": run_lib((a0,a1,a2) => run_loop($owner_acts(a0,a1,a2)), 3),
  "written_pick": run_lib((a0,a1,a2,a3) => run_loop($written_pick(a0,a1,a2,a3)), 4),
  "gate10": run_lib((a0,a1,a2,a3,a4) => run_loop($gate10(a0,a1,a2,a3,a4)), 5),
  "rule10": run_lib((a0,a1,a2,a3,a4,a5) => run_loop($rule10(a0,a1,a2,a3,a4,nat_in(a5))), 6),
  "rest_rules": run_lib((a0,a1,a2,a3,a4,a5,a6) => run_loop($rest_rules(a0,a1,nat_in(a2),a3,a4,nat_in(a5),a6)), 7),
  "verify_next": run_lib((a0) => run_loop($verify_next(a0)), 1),
};
