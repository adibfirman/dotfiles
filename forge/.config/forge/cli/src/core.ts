import type { Outcome } from "./facts";

// The typed border between TypeScript and the Bend core (core.mjs, emitted from core/core.bend).
// Only this file knows the Bend tags. Every value that goes in is checked, and every value that comes out is
// checked. A value that the border does not know throws an Error that names the field or the tag.

export type Role = "Grill" | "Find" | "LawGen" | "Proof" | "Brief" | "Impl" | "Check" | "Commit" | "Triage";
export type Status = "Pending" | "Running" | "Failed" | "Finished";
export type Proof = { kind: "NoProof" } | { kind: "Valid"; node: number } | { kind: "Stale"; node: number };
// id: from 1, unique in the snapshot. law: Proof nodes, the index of the law; else 0. target: Triage nodes, the id of the node; else 0.
// wave: Impl nodes, from 1; else 0. used: Triage nodes, true when its answer was acted on.
export interface SnapNode { id: number; role: Role; law: number; target: number; wave: number; status: Status; outcome: Outcome; fails: number; same: number; blocked: boolean; used: boolean }
export interface SnapLaw { idx: number; proof: Proof }
export interface GrillSnap { nodes: SnapNode[]; cap: number; paused: boolean; mode: "Me" | "Auto"; asked: number; answered: number; maxRounds: number; spec: boolean }
export interface VerifySnap { nodes: SnapNode[]; laws: SnapLaw[]; lawsOk: boolean; cap: number; paused: boolean; genRounds: number }
export interface ExecSnap { nodes: SnapNode[]; cap: number; paused: boolean; planned: boolean; tests: boolean; faults: number; fixRounds: number; maxFix: number; passed: boolean; report: boolean }
export type FixKind = "Free" | "NoNewRule" | "WeakenOnly";
export type Act =
  | { kind: "JudgeDone"; node: number } | { kind: "JudgeFail"; node: number; sig: number }
  | { kind: "Evolve"; node: number } | { kind: "Block"; node: number } | { kind: "Start"; node: number }
  | { kind: "AddTriage"; target: number }
  | { kind: "AddGrill"; last: boolean } | { kind: "AddFind" }
  | { kind: "AddLawGen"; fix: FixKind } | { kind: "AddProof"; law: number }
  | { kind: "AddBrief" } | { kind: "AddImpls" } | { kind: "AddFix" } | { kind: "RunTests" }
  | { kind: "AddCheck" } | { kind: "AddCommit" } | { kind: "WriteReport" }
  | { kind: "EndPhase" } | { kind: "Wait" } | { kind: "Stop" };

// The emitted module. Its type is not known to TypeScript, so it is loaded with require and typed here.
const core: {
  grill_next(s: unknown): unknown;
  verify_next(s: unknown): unknown;
  exec_next(s: unknown): unknown;
} = require("./core.mjs").default;

type Tags<T extends string> = Record<T, string>;
type Bend = { $: string; [field: string]: unknown };

const ROLE: Tags<Role> = { Grill: "RGrill", Find: "RFind", LawGen: "RLawGen", Proof: "RProof", Brief: "RBrief", Impl: "RImpl", Check: "RCheck", Commit: "RCommit", Triage: "RTriage" };
const STATUS: Tags<Status> = { Pending: "SPend", Running: "SRun", Failed: "SFail", Finished: "SFin" };
const OUTCOME: Tags<Outcome["kind"]> = {
  Waiting: "OWait", Pass: "OPass", More: "OMore", Cex: "OCex", Fault: "OFault", Retry: "ORetry", GiveUp: "OGiveUp", Broken: "OBroken",
};
const MODE: Tags<"Me" | "Auto"> = { Me: "MMe", Auto: "MAuto" };
const FIX: Tags<FixKind> = { Free: "FKFree", NoNewRule: "FKNoNewRule", WeakenOnly: "FKWeakenOnly" };

function describe(v: unknown): string {
  return typeof v === "string" ? JSON.stringify(v) : String(v);
}

function tag<T extends string>(table: Tags<T>, v: unknown, field: string): string {
  if (typeof v !== "string" || !Object.prototype.hasOwnProperty.call(table, v)) {
    throw new Error(`${field}: unknown value ${describe(v)}`);
  }
  return table[v as T];
}

function nat(v: unknown, field: string): number {
  if (typeof v !== "number" || !Number.isInteger(v) || v < 0) {
    throw new Error(`${field} must be an integer from 0 up, got ${describe(v)}`);
  }
  return v;
}

function bool(v: unknown, field: string): boolean {
  if (typeof v !== "boolean") throw new Error(`${field} must be a boolean, got ${describe(v)}`);
  return v;
}

function obj(v: unknown, field: string): Record<string, unknown> {
  if (typeof v !== "object" || v === null || Array.isArray(v)) throw new Error(`${field} must be an object`);
  return v as Record<string, unknown>;
}

function arr(v: unknown, field: string): unknown[] {
  if (!Array.isArray(v)) throw new Error(`${field} must be an array`);
  return v;
}

// ---- encode: TypeScript values to Bend values ----

/** A Bend list: `{$:"Con", head, tail}` ending in `{$:"Nil"}`. */
function list(items: Bend[]): Bend {
  return items.reduceRight<Bend>((tail, head) => ({ $: "Con", head, tail }), { $: "Nil" });
}

function encOutcome(v: unknown, field: string): Bend {
  const o = obj(v, field);
  const t = tag(OUTCOME, o.kind, `${field}.kind`);
  if (t === "OBroken") return { $: t, sig: nat(o.sig, `${field}.sig`) };
  return { $: t };
}

function encProof(v: unknown, field: string): Bend {
  const p = obj(v, field);
  switch (p.kind) {
    case "NoProof":
      return { $: "PNone" };
    case "Valid":
      return { $: "PValid", node: nat(p.node, `${field}.node`) };
    case "Stale":
      return { $: "PStale", node: nat(p.node, `${field}.node`) };
    default:
      throw new Error(`${field}.kind: unknown value ${describe(p.kind)}`);
  }
}

function encNode(v: unknown, field: string): Bend {
  const n = obj(v, field);
  return {
    $: "MkNode",
    id: nat(n.id, `${field}.id`),
    role: { $: tag(ROLE, n.role, `${field}.role`) },
    lidx: nat(n.law, `${field}.law`),
    target: nat(n.target, `${field}.target`),
    wave: nat(n.wave, `${field}.wave`),
    status: { $: tag(STATUS, n.status, `${field}.status`) },
    outcome: encOutcome(n.outcome, `${field}.outcome`),
    fails: nat(n.fails, `${field}.fails`),
    same: nat(n.same, `${field}.same`),
    blocked: bool(n.blocked, `${field}.blocked`),
    used: bool(n.used, `${field}.used`),
  };
}

function encLaw(v: unknown, field: string): Bend {
  const l = obj(v, field);
  return { $: "MkLaw", idx: nat(l.idx, `${field}.idx`), proof: encProof(l.proof, `${field}.proof`) };
}

function encNodes(v: unknown, field: string): Bend {
  return list(arr(v, field).map((n, i) => encNode(n, `${field}[${i}]`)));
}

function encGrill(v: unknown): Bend {
  const s = obj(v, "grill snap");
  return {
    $: "GSnap",
    nodes: encNodes(s.nodes, "grill snap.nodes"),
    cap: nat(s.cap, "grill snap.cap"),
    paused: bool(s.paused, "grill snap.paused"),
    mode: { $: tag(MODE, s.mode, "grill snap.mode") },
    asked: nat(s.asked, "grill snap.asked"),
    answered: nat(s.answered, "grill snap.answered"),
    max_rounds: nat(s.maxRounds, "grill snap.maxRounds"),
    spec: bool(s.spec, "grill snap.spec"),
  };
}

function encVerify(v: unknown): Bend {
  const s = obj(v, "verify snap");
  return {
    $: "VSnap",
    nodes: encNodes(s.nodes, "verify snap.nodes"),
    laws: list(arr(s.laws, "verify snap.laws").map((l, i) => encLaw(l, `verify snap.laws[${i}]`))),
    laws_ok: bool(s.lawsOk, "verify snap.lawsOk"),
    cap: nat(s.cap, "verify snap.cap"),
    paused: bool(s.paused, "verify snap.paused"),
    gen_rounds: nat(s.genRounds, "verify snap.genRounds"),
  };
}

function encExec(v: unknown): Bend {
  const s = obj(v, "exec snap");
  return {
    $: "ESnap",
    nodes: encNodes(s.nodes, "exec snap.nodes"),
    cap: nat(s.cap, "exec snap.cap"),
    paused: bool(s.paused, "exec snap.paused"),
    planned: bool(s.planned, "exec snap.planned"),
    tests: bool(s.tests, "exec snap.tests"),
    faults: nat(s.faults, "exec snap.faults"),
    fix_rounds: nat(s.fixRounds, "exec snap.fixRounds"),
    max_fix: nat(s.maxFix, "exec snap.maxFix"),
    passed: bool(s.passed, "exec snap.passed"),
    report: bool(s.report, "exec snap.report"),
  };
}

// ---- decode: Bend values to TypeScript values ----

function decList(v: unknown): unknown[] {
  const out: unknown[] = [];
  let c: unknown = v;
  for (;;) {
    const cell = obj(c, "action list");
    if (cell.$ === "Nil") return out;
    if (cell.$ !== "Con") throw new Error(`action list: unknown list tag ${describe(cell.$)}`);
    out.push(cell.head);
    c = cell.tail;
  }
}

function decNat(v: unknown, field: string): number {
  return nat(v, field);
}

function decFix(v: unknown, field: string): FixKind {
  const t = obj(v, field).$;
  switch (t) {
    case "FKFree":
      return "Free";
    case "FKNoNewRule":
      return "NoNewRule";
    case "FKWeakenOnly":
      return "WeakenOnly";
    default:
      throw new Error(`${field}: unknown fix kind ${describe(t)}`);
  }
}

function decAct(v: unknown): Act {
  const a = obj(v, "action");
  const t = a.$;
  switch (t) {
    case "AJudgeDone":
      return { kind: "JudgeDone", node: decNat(a.node, "AJudgeDone.node") };
    case "AJudgeFail":
      return { kind: "JudgeFail", node: decNat(a.node, "AJudgeFail.node"), sig: decNat(a.sig, "AJudgeFail.sig") };
    case "AEvolve":
      return { kind: "Evolve", node: decNat(a.node, "AEvolve.node") };
    case "ABlock":
      return { kind: "Block", node: decNat(a.node, "ABlock.node") };
    case "AStart":
      return { kind: "Start", node: decNat(a.node, "AStart.node") };
    case "AAddTriage":
      return { kind: "AddTriage", target: decNat(a.target, "AAddTriage.target") };
    case "AAddGrill":
      return { kind: "AddGrill", last: bool(a.last, "AAddGrill.last") };
    case "AAddFind":
      return { kind: "AddFind" };
    case "AAddLawGen":
      return { kind: "AddLawGen", fix: decFix(a.fix, "AAddLawGen.fix") };
    case "AAddProof":
      return { kind: "AddProof", law: decNat(a.lidx, "AAddProof.lidx") };
    case "AAddBrief":
      return { kind: "AddBrief" };
    case "AAddImpls":
      return { kind: "AddImpls" };
    case "AAddFix":
      return { kind: "AddFix" };
    case "ARunTests":
      return { kind: "RunTests" };
    case "AAddCheck":
      return { kind: "AddCheck" };
    case "AAddCommit":
      return { kind: "AddCommit" };
    case "AWriteReport":
      return { kind: "WriteReport" };
    case "AEndPhase":
      return { kind: "EndPhase" };
    case "AWait":
      return { kind: "Wait" };
    case "AStop":
      return { kind: "Stop" };
    default:
      throw new Error(`unknown action tag ${describe(t)}`);
  }
}

function decActs(v: unknown): Act[] {
  return decList(v).map(decAct);
}

/** Next actions of the grill phase. Throws on a value that the border does not know, in either direction. */
export function grillNext(s: GrillSnap): Act[] {
  return decActs(core.grill_next(encGrill(s)));
}

/** Next actions of the verify phase. Throws on a value that the border does not know, in either direction. */
export function verifyNext(s: VerifySnap): Act[] {
  return decActs(core.verify_next(encVerify(s)));
}

/** Next actions of the exec phase. Throws on a value that the border does not know, in either direction. */
export function execNext(s: ExecSnap): Act[] {
  return decActs(core.exec_next(encExec(s)));
}
