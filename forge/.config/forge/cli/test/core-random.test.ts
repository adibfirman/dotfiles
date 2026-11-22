import { expect, test } from "bun:test";
import { execNext, grillNext, verifyNext, type Act, type ExecSnap, type GrillSnap, type Proof, type Role, type SnapLaw, type SnapNode, type Status, type VerifySnap } from "../src/core";
import type { Outcome } from "../src/facts";

// The random check of laws L1 and L3 to L11 (and L2 on paused snapshots), in TypeScript, on the answers of the Bend core.
// The generator keeps to the assumptions of LAWS.bend: A1 (a proof id names a Proof node of that law),
// A2 (a blocked node is Failed), and A3 (gen_rounds > 0 needs a LawGen node).

const ROLES: Role[] = ["Grill", "Find", "LawGen", "Proof", "Brief", "Impl", "Check", "Commit", "Triage"];
const STATUSES: Status[] = ["Pending", "Running", "Failed", "Finished"];
const RUNS = 100_000;
const SEED = 20261122;

// A small seeded generator (mulberry32), so the run is the same every time.
function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function gen(seed: number) {
  const r = rng(seed);
  const int = (n: number) => Math.floor(r() * n);
  const chance = (p: number) => r() < p;
  const pick = <T,>(xs: T[]): T => xs[int(xs.length)];

  const outcome = (): Outcome => {
    switch (int(9)) {
      case 0: return { kind: "Waiting" };
      case 1: return { kind: "Pass" };
      case 2: return { kind: "More" };
      case 3: return { kind: "Cex" };
      case 4: return { kind: "Fault" };
      case 5: return { kind: "Retry" };
      case 6: return { kind: "GiveUp" };
      default: return { kind: "Broken", sig: int(7) };
    }
  };

  const nodes = (): SnapNode[] => {
    const k = int(13);
    const out: SnapNode[] = [];
    for (let i = 1; i <= k; i++) {
      const role = pick(ROLES);
      const status = pick(STATUSES);
      out.push({
        id: i,
        role,
        law: role === "Proof" ? int(2) : 0,
        target: role === "Triage" ? int(k + 1) : 0,
        wave: role === "Impl" ? 1 + int(3) : 0,
        status,
        outcome: outcome(),
        fails: int(3),
        same: int(4),
        blocked: status === "Failed" && chance(0.4), // A2
        used: chance(0.3),
      });
    }
    return out;
  };

  const laws = (ns: SnapNode[]): SnapLaw[] => {
    const count = int(3);
    const out: SnapLaw[] = [];
    for (let idx = 0; idx < count; idx++) {
      const candidates = ns.filter((n) => n.role === "Proof" && n.law === idx);
      const options: Proof[] = [{ kind: "NoProof" }, { kind: "Valid", node: 0 }];
      for (const c of candidates) options.push({ kind: "Valid", node: c.id }, { kind: "Stale", node: c.id }); // A1
      out.push({ idx, proof: pick(options) });
    }
    return out;
  };

  const grill = (): GrillSnap => ({
    nodes: nodes(), cap: int(5), paused: chance(0.05), mode: pick(["Me", "Auto"] as const),
    asked: int(4), answered: int(4), maxRounds: 1 + int(4), spec: chance(0.3),
  });

  const verify = (): VerifySnap => {
    const ns = nodes();
    const genRounds = int(3);
    if (genRounds > 0 && !ns.some((n) => n.role === "LawGen")) {
      ns.push({ id: ns.length + 1, role: "LawGen", law: 0, target: 0, wave: 0, status: pick(STATUSES), outcome: outcome(), fails: 0, same: 0, blocked: false, used: false });
    }
    return { nodes: ns, laws: laws(ns), lawsOk: chance(0.5), cap: int(5), paused: chance(0.05), genRounds };
  };

  const exec = (): ExecSnap => ({
    nodes: nodes(), cap: int(5), paused: chance(0.05), planned: chance(0.7), tests: chance(0.6),
    faults: int(4), fixRounds: int(4), maxFix: int(4), passed: chance(0.3), report: chance(0.3),
  });

  return { grill, verify, exec };
}

// ---- the laws, on one answer ----

const START_KINDS = new Set(["Start", "AddTriage", "AddGrill", "AddFind", "AddLawGen", "AddProof", "AddBrief", "AddFix", "AddCheck", "AddCommit"]);
const isFinished = (ns: SnapNode[]) => ns.every((n) => n.status === "Finished");
const valid = (p: Proof) => p.kind === "Valid";

function check(phase: "grill" | "verify" | "exec", snap: GrillSnap | VerifySnap | ExecSnap, acts: Act[]): string[] {
  const broken: string[] = [];
  const nodes = snap.nodes;
  const running = nodes.filter((n) => n.status === "Running").length;
  const budget = Math.max(0, snap.cap - running);
  const starts = acts.filter((a) => START_KINDS.has(a.kind)).length;
  const find = (id: number) => nodes.find((n) => n.id === id);

  if (snap.paused && JSON.stringify(acts) !== JSON.stringify([{ kind: "Wait" }])) broken.push("L2");
  if (starts > budget) broken.push("L1");
  for (const a of acts) {
    if (a.kind === "JudgeDone" || a.kind === "JudgeFail" || a.kind === "Evolve" || a.kind === "Block" || a.kind === "Start") {
      const n = find(a.node);
      if (n && n.blocked) broken.push("L3");
    }
    if (a.kind === "AddTriage") {
      const n = find(a.target);
      if (n && n.blocked) broken.push("L3");
    }
    if (a.kind === "Evolve") {
      const n = find(a.node);
      if (!n || n.same < 2) broken.push("L4");
    }
  }
  if (phase === "grill") {
    const g = snap as GrillSnap;
    if (acts.some((a) => a.kind === "EndPhase") && !(g.spec && isFinished(nodes))) broken.push("L10");
  }
  if (phase === "verify") {
    const v = snap as VerifySnap;
    const lawGenFinished = nodes.filter((n) => n.role === "LawGen").every((n) => n.status === "Finished");
    for (const a of acts) {
      if (a.kind === "AddProof") {
        const l = v.laws.find((x) => x.idx === a.law);
        if (!(v.lawsOk && lawGenFinished) || (l && valid(l.proof))) broken.push("L5");
      }
      if (a.kind === "AddLawGen") {
        const want = v.genRounds === 0 ? "Free" : v.genRounds === 1 ? "NoNewRule" : "WeakenOnly";
        if (a.fix !== want) broken.push("L7");
        // A fix kind other than Free needs a held proof node: Failed, Cex, not blocked, and not Stale on it.
        const held = nodes.some((n) => {
          if (n.role !== "Proof" || n.status !== "Failed" || n.outcome.kind !== "Cex" || n.blocked) return false;
          const p = v.laws.find((x) => x.idx === n.law)?.proof;
          return !(p && p.kind === "Stale" && p.node === n.id);
        });
        if (a.fix !== "Free" && !held) broken.push("L7");
      }
    }
    if (acts.some((a) => a.kind === "EndPhase") && !(isFinished(nodes) && v.laws.every((l) => valid(l.proof)))) broken.push("L6");
  }
  if (phase === "exec") {
    const e = snap as ExecSnap;
    if (acts.some((a) => a.kind === "AddCommit") && !(e.passed && isFinished(nodes))) broken.push("L8");
    if (acts.some((a) => a.kind === "EndPhase") && !(nodes.some((n) => n.role === "Commit" && n.status === "Finished") && e.report)) broken.push("L9");
    if (acts.some((a) => a.kind === "AddFix") && !(e.fixRounds < e.maxFix)) broken.push("L11");
  }
  return broken;
}

test("the core answers 100,000 random snapshots within the laws", () => {
  const g = gen(SEED);
  const kinds = new Set<string>();
  for (let i = 0; i < RUNS; i++) {
    const phase = (["grill", "verify", "exec"] as const)[i % 3];
    const snap = phase === "grill" ? g.grill() : phase === "verify" ? g.verify() : g.exec();
    const acts = phase === "grill" ? grillNext(snap as GrillSnap) : phase === "verify" ? verifyNext(snap as VerifySnap) : execNext(snap as ExecSnap);
    for (const a of acts) kinds.add(a.kind);
    const broken = check(phase, snap, acts);
    if (broken.length > 0) {
      throw new Error(`laws ${[...new Set(broken)].join(", ")} fail on run ${i}: ${JSON.stringify({ phase, snap, acts })}`);
    }
  }
  // Every action kind of the core came up at least once, so the run is not a narrow one.
  const every = [
    "AddBrief", "AddCheck", "AddCommit", "AddFind", "AddFix", "AddGrill", "AddImpls", "AddLawGen", "AddProof", "AddTriage",
    "Block", "EndPhase", "JudgeDone", "JudgeFail", "RunTests", "Start", "Stop", "Evolve", "Wait", "WriteReport",
  ];
  expect([...kinds].sort()).toEqual([...every].sort());
}, 20 * 60_000); // 100,000 runs take a few minutes; bun's default test timeout is 5 seconds
