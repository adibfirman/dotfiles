import type { Outcome } from "./facts";

// The typed border between TypeScript and the Bend core (core.mjs, emitted from core/core.bend).
// Only this file knows the Bend tags. Every value that goes in is checked, and every value that comes out is
// checked. A value that the border does not know throws an Error that names the field or the tag.

export type Role = "Prove" | "Fix" | "Approve" | "Triage";
export type Status = "Pending" | "Running" | "Failed" | "Finished";
export type Proof = { kind: "NoProof" } | { kind: "Valid"; node: number } | { kind: "Stale"; node: number };
export interface SnapNode { id: number; role: Role; inv: number; target: number; status: Status; outcome: Outcome; fails: number; same: number; blocked: boolean; used: boolean }
export interface SnapInv { idx: number; proof: Proof }
export interface Snap { nodes: SnapNode[]; invs: SnapInv[]; cap: number; paused: boolean; owner: "Me" | "Agent"; verdict: Outcome | null; fixRounds: number; written: boolean }
export type FixKind = "Free" | "NoNewRule" | "WeakenOnly";
export type Act =
  | { kind: "JudgeDone"; node: number } | { kind: "JudgeFail"; node: number; sig: number }
  | { kind: "Evolve"; node: number } | { kind: "Block"; node: number } | { kind: "Start"; node: number }
  | { kind: "AddProve"; inv: number } | { kind: "AddFix"; fix: FixKind; fromApprover: boolean }
  | { kind: "AddApprove" } | { kind: "AddTriage"; target: number }
  | { kind: "Write" } | { kind: "EndPhase" } | { kind: "AgentApprove" } | { kind: "OpenGate" }
  | { kind: "Regrill" } | { kind: "Wait" } | { kind: "Stop" };

// The emitted module. Its type is not known to TypeScript, so it is loaded with require and typed here.
const core: { verify_next(s: unknown): unknown } = require("./core.mjs").default;

type Tags<T extends string> = Record<T, string>;
type Bend = { $: string; [field: string]: unknown };

const ROLE: Tags<Role> = { Prove: "RProve", Fix: "RFix", Approve: "RApprove", Triage: "RTriage" };
const STATUS: Tags<Status> = { Pending: "SPend", Running: "SRun", Failed: "SFail", Finished: "SFin" };
const OUTCOME: Tags<Outcome["kind"]> = {
  Waiting: "OWait", Pass: "OPass", Cex: "OCex", FixOk: "OFixOk", NeedsGrill: "ONeedsGrill",
  Approved: "OApproved", SendFix: "OSendFix", Regrill: "ORegrill", Retry: "ORetry", GiveUp: "OGiveUp", Broken: "OBroken",
};
const OWNER: Tags<"Me" | "Agent"> = { Me: "WhoMe", Agent: "WhoAgent" };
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
    inv: nat(n.inv, `${field}.inv`),
    target: nat(n.target, `${field}.target`),
    status: { $: tag(STATUS, n.status, `${field}.status`) },
    outcome: encOutcome(n.outcome, `${field}.outcome`),
    fails: nat(n.fails, `${field}.fails`),
    same: nat(n.same, `${field}.same`),
    blocked: bool(n.blocked, `${field}.blocked`),
    used: bool(n.used, `${field}.used`),
  };
}

function encInv(v: unknown, field: string): Bend {
  const i = obj(v, field);
  return { $: "MkInv", idx: nat(i.idx, `${field}.idx`), proof: encProof(i.proof, `${field}.proof`) };
}

function encSnap(v: unknown): Bend {
  const s = obj(v, "snap");
  const nodes = arr(s.nodes, "snap.nodes").map((n, i) => encNode(n, `snap.nodes[${i}]`));
  const invs = arr(s.invs, "snap.invs").map((i, k) => encInv(i, `snap.invs[${k}]`));
  const verdict: Bend = s.verdict === null ? { $: "VNone" } : { $: "VHas", outcome: encOutcome(s.verdict, "snap.verdict") };
  return {
    $: "MkSnap",
    nodes: list(nodes),
    invs: list(invs),
    cap: nat(s.cap, "snap.cap"),
    paused: bool(s.paused, "snap.paused"),
    owner: { $: tag(OWNER, s.owner, "snap.owner") },
    verdict,
    fix_rounds: nat(s.fixRounds, "snap.fixRounds"),
    written: bool(s.written, "snap.written"),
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
      return { kind: "JudgeDone", node: nat(a.node, "AJudgeDone.node") };
    case "AJudgeFail":
      return { kind: "JudgeFail", node: nat(a.node, "AJudgeFail.node"), sig: nat(a.sig, "AJudgeFail.sig") };
    case "AEvolve":
      return { kind: "Evolve", node: nat(a.node, "AEvolve.node") };
    case "ABlock":
      return { kind: "Block", node: nat(a.node, "ABlock.node") };
    case "AStart":
      return { kind: "Start", node: nat(a.node, "AStart.node") };
    case "AAddProve":
      return { kind: "AddProve", inv: nat(a.inv, "AAddProve.inv") };
    case "AAddFix":
      return { kind: "AddFix", fix: decFix(a.kind, "AAddFix.kind"), fromApprover: bool(a.from_approver, "AAddFix.from_approver") };
    case "AAddApprove":
      return { kind: "AddApprove" };
    case "AAddTriage":
      return { kind: "AddTriage", target: nat(a.target, "AAddTriage.target") };
    case "AWrite":
      return { kind: "Write" };
    case "AEndPhase":
      return { kind: "EndPhase" };
    case "AAgentApprove":
      return { kind: "AgentApprove" };
    case "AOpenGate":
      return { kind: "OpenGate" };
    case "ARegrill":
      return { kind: "Regrill" };
    case "AWait":
      return { kind: "Wait" };
    case "AStop":
      return { kind: "Stop" };
    default:
      throw new Error(`unknown action tag ${describe(t)}`);
  }
}

/** Ask the Bend core what to do next. Throws on a value that the border does not know, in either direction. */
export function verifyNext(s: Snap): Act[] {
  return decList(core.verify_next(encSnap(s))).map(decAct);
}
