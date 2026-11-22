import { expect, test } from "bun:test";
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir, userInfo } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { execNext, grillNext, verifyNext, type ExecSnap, type GrillSnap, type Role, type SnapLaw, type SnapNode, type Status, type VerifySnap } from "../src/core";
import type { Outcome } from "../src/facts";

// ---- builders: typed snapshots with the defaults of an idle run ----

const node = (o: Partial<SnapNode> & { id: number; role: Role; status: Status }): SnapNode => ({
  law: 0, target: 0, wave: 0, outcome: { kind: "Waiting" }, fails: 0, same: 0, blocked: false, used: false, ...o,
});
const grill = (o: Partial<GrillSnap> = {}): GrillSnap => ({
  nodes: [], cap: 4, paused: false, mode: "Me", asked: 0, answered: 0, maxRounds: 3, spec: false, ...o,
});
const verify = (o: Partial<VerifySnap> = {}): VerifySnap => ({
  nodes: [], laws: [], lawsOk: false, cap: 4, paused: false, genRounds: 0, ...o,
});
const exec = (o: Partial<ExecSnap> = {}): ExecSnap => ({
  nodes: [], cap: 4, paused: false, planned: true, tests: true, faults: 0, fixRounds: 0, maxFix: 2, passed: false, report: false, ...o,
});
const lawOf = (idx: number, proof: SnapLaw["proof"]): SnapLaw => ({ idx, proof });
const fin: Outcome = { kind: "Pass" };
const broken = (sig: number): Outcome => ({ kind: "Broken", sig });

// ---- section 5, the generic rules and the phase rules of the grill phase ----

test("G1: a paused snapshot gives [Wait] in all three phases", () => {
  expect(grillNext(grill({ paused: true, nodes: [node({ id: 1, role: "Grill", status: "Pending" })] }))).toEqual([{ kind: "Wait" }]);
  expect(verifyNext(verify({ paused: true, nodes: [node({ id: 1, role: "Proof", status: "Pending" })] }))).toEqual([{ kind: "Wait" }]);
  expect(execNext(exec({ paused: true, nodes: [node({ id: 1, role: "Impl", status: "Pending", wave: 1 })] }))).toEqual([{ kind: "Wait" }]);
});

test("G2: a Running node with Pass gives JudgeDone", () => {
  expect(grillNext(grill({ nodes: [node({ id: 1, role: "Grill", status: "Running", outcome: fin })] })))
    .toEqual([{ kind: "JudgeDone", node: 1 }]);
});

test("G2: a Running node with Cex gives JudgeFail with signature 1", () => {
  expect(grillNext(grill({ nodes: [node({ id: 1, role: "Grill", status: "Running", outcome: { kind: "Cex" } })] })))
    .toEqual([{ kind: "JudgeFail", node: 1, sig: 1 }]);
});

test("G2: a Running node with Broken gives JudgeFail with its own signature", () => {
  expect(grillNext(grill({ nodes: [node({ id: 1, role: "Grill", status: "Running", outcome: broken(5) })] })))
    .toEqual([{ kind: "JudgeFail", node: 1, sig: 5 }]);
});

test("G3: a Retry answer for a target with same 2 gives Evolve, then Start", () => {
  const nodes = [
    node({ id: 1, role: "Impl", status: "Failed", outcome: broken(5), same: 2, wave: 1 }),
    node({ id: 2, role: "Triage", status: "Finished", outcome: { kind: "Retry" }, target: 1 }),
  ];
  expect(execNext(exec({ nodes }))).toEqual([{ kind: "Evolve", node: 1 }, { kind: "Start", node: 1 }]);
});

test("G3: a Retry answer for a target with same 1 gives Start only", () => {
  const nodes = [
    node({ id: 1, role: "Impl", status: "Failed", outcome: broken(5), same: 1, wave: 1 }),
    node({ id: 2, role: "Triage", status: "Finished", outcome: { kind: "Retry" }, target: 1 }),
  ];
  expect(execNext(exec({ nodes }))).toEqual([{ kind: "Start", node: 1 }]);
});

test("G3: a GiveUp answer gives Block", () => {
  const nodes = [
    node({ id: 1, role: "Impl", status: "Failed", outcome: broken(5), same: 2, wave: 1 }),
    node({ id: 2, role: "Triage", status: "Finished", outcome: { kind: "GiveUp" }, target: 1 }),
  ];
  expect(execNext(exec({ nodes }))).toEqual([{ kind: "Block", node: 1 }]);
});

test("G3: a Retry answer for a blocked target gives nothing, so the run stops", () => {
  const nodes = [
    node({ id: 1, role: "Grill", status: "Failed", outcome: broken(5), same: 2, blocked: true }),
    node({ id: 2, role: "Triage", status: "Finished", outcome: { kind: "Retry" }, target: 1 }),
  ];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "Stop" }]);
});

test("G4: a Failed node with Broken 2 asks for triage", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Failed", outcome: broken(2) })];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "AddTriage", target: 1 }]);
});

test("G4: a Failed node with same 2 asks for triage", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Failed", outcome: broken(5), same: 2 })];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "AddTriage", target: 1 }]);
});

test("G4: a Failed node with same 1 starts again", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Failed", outcome: broken(5), same: 1 })];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "Start", node: 1 }]);
});

test("G4: a Failed node with a Pending triage node on it gets no action of its own", () => {
  const nodes = [
    node({ id: 1, role: "Grill", status: "Failed", outcome: broken(5), same: 1 }),
    node({ id: 2, role: "Triage", status: "Pending", target: 1 }),
  ];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "Start", node: 2 }]);
});

test("G4: a held counterexample proof is not started (PV3 then asks for a fix round)", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 1 }),
  ];
  expect(verifyNext(verify({ nodes, laws: [lawOf(0, { kind: "Valid", node: 2 })] }))).toEqual([{ kind: "AddLawGen", fix: "Free" }]);
});

test("G4: a stale counterexample proof starts again, never triage", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 1 }),
  ];
  expect(verifyNext(verify({ nodes, laws: [lawOf(0, { kind: "Stale", node: 2 })] }))).toEqual([{ kind: "Start", node: 2 }]);
});

test("G4: a stale counterexample proof with same 2 evolves, then starts", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 2 }),
  ];
  expect(verifyNext(verify({ nodes, laws: [lawOf(0, { kind: "Stale", node: 2 })] })))
    .toEqual([{ kind: "Evolve", node: 2 }, { kind: "Start", node: 2 }]);
});

test("G5: Pending nodes start up to cap minus running", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Pending" }), node({ id: 2, role: "Grill", status: "Pending" })];
  expect(grillNext(grill({ nodes, cap: 4 }))).toEqual([{ kind: "Start", node: 1 }, { kind: "Start", node: 2 }]);
  expect(grillNext(grill({ nodes, cap: 1 }))).toEqual([{ kind: "Start", node: 1 }]);
});

test("G5: a running node takes a unit of the cap, so no Pending node starts", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Running" }), node({ id: 2, role: "Grill", status: "Pending" })];
  expect(grillNext(grill({ nodes, cap: 1 }))).toEqual([{ kind: "Wait" }]);
});

test("G5: an Impl node of wave 2 waits for the Impl nodes of wave 1", () => {
  const nodes = [
    node({ id: 1, role: "Impl", status: "Pending", wave: 2 }),
    node({ id: 2, role: "Impl", status: "Pending", wave: 1 }),
  ];
  expect(execNext(exec({ nodes }))).toEqual([{ kind: "Start", node: 2 }]);
});

test("GW: a Running node with nothing else to do gives Wait", () => {
  expect(grillNext(grill({ nodes: [node({ id: 1, role: "Grill", status: "Running" })] }))).toEqual([{ kind: "Wait" }]);
});

test("GS: nothing to do, and no node is active, gives Stop", () => {
  const nodes = [node({ id: 1, role: "Grill", status: "Failed", outcome: broken(5), same: 0, blocked: true })];
  expect(grillNext(grill({ nodes }))).toEqual([{ kind: "Stop" }]);
});

test("PG1: the spec is written and every node is Finished gives EndPhase", () => {
  expect(grillNext(grill({ spec: true, nodes: [node({ id: 1, role: "Find", status: "Finished", outcome: fin })] })))
    .toEqual([{ kind: "EndPhase" }]);
});

test("PG2: an open answer round with every Find node Finished asks for a find round", () => {
  expect(grillNext(grill({ mode: "Auto", asked: 2, answered: 1, nodes: [node({ id: 1, role: "Find", status: "Finished", outcome: fin })] })))
    .toEqual([{ kind: "AddFind" }]);
});

test("PG3: auto mode, every answer in, not the last round: add a question round", () => {
  expect(grillNext(grill({ mode: "Auto", asked: 1, answered: 1, maxRounds: 3, nodes: [node({ id: 1, role: "Grill", status: "Finished", outcome: fin })] })))
    .toEqual([{ kind: "AddGrill", last: false }]);
});

test("PG3: auto mode at the round limit: add the last question round", () => {
  expect(grillNext(grill({ mode: "Auto", asked: 3, answered: 3, maxRounds: 3 }))).toEqual([{ kind: "AddGrill", last: true }]);
});

test("PG4: mode me with no Grill node: add the one Grill node", () => {
  expect(grillNext(grill({ mode: "Me" }))).toEqual([{ kind: "AddGrill", last: false }]);
});

// ---- the verify phase ----

test("PV1: no LawGen node: add the first law round", () => {
  expect(verifyNext(verify({ laws: [lawOf(0, { kind: "NoProof" })] }))).toEqual([{ kind: "AddLawGen", fix: "Free" }]);
});

test("PV2: laws OK and every LawGen node Finished: add a Prove node for a law with no proof", () => {
  const nodes = [node({ id: 1, role: "LawGen", status: "Finished", outcome: fin })];
  expect(verifyNext(verify({ nodes, lawsOk: true, laws: [lawOf(0, { kind: "NoProof" })] }))).toEqual([{ kind: "AddProof", law: 0 }]);
});

test("PV2: a law whose Stale proof node is Finished gets a new Prove node", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Finished", outcome: fin, law: 0 }),
  ];
  expect(verifyNext(verify({ nodes, lawsOk: true, laws: [lawOf(0, { kind: "Stale", node: 2 })] }))).toEqual([{ kind: "AddProof", law: 0 }]);
});

test("PV2: a law with a Running Prove node is Valid, so no second Prove node is added", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Running", law: 0 }),
  ];
  expect(verifyNext(verify({ nodes, lawsOk: true, laws: [lawOf(0, { kind: "Valid", node: 2 })] }))).toEqual([{ kind: "Wait" }]);
});

test("PV3: a held proof with cap 0 gives Stop", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 1 }),
  ];
  expect(verifyNext(verify({ nodes, cap: 0, laws: [lawOf(0, { kind: "Valid", node: 2 })] }))).toEqual([{ kind: "Stop" }]);
});

test("PV3: a held proof gives the fix kind of its round: Free, NoNewRule, then WeakenOnly", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 1 }),
  ];
  const laws = [lawOf(0, { kind: "Valid", node: 2 })];
  expect(verifyNext(verify({ nodes, laws, genRounds: 0 }))).toEqual([{ kind: "AddLawGen", fix: "Free" }]);
  expect(verifyNext(verify({ nodes, laws, genRounds: 1 }))).toEqual([{ kind: "AddLawGen", fix: "NoNewRule" }]);
  expect(verifyNext(verify({ nodes, laws, genRounds: 2 }))).toEqual([{ kind: "AddLawGen", fix: "WeakenOnly" }]);
});

test("PV3: a blocked counterexample proof is not held, so no fix round is added and the run stops", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Failed", outcome: { kind: "Cex" }, law: 0, same: 1, blocked: true }),
  ];
  const laws = [lawOf(0, { kind: "Valid", node: 2 })];
  expect(verifyNext(verify({ nodes, laws, genRounds: 1 }))).toEqual([{ kind: "Stop" }]);
});

test("PV4: every node Finished, laws OK, and every law Valid gives EndPhase", () => {
  const nodes = [
    node({ id: 1, role: "LawGen", status: "Finished", outcome: fin }),
    node({ id: 2, role: "Proof", status: "Finished", outcome: fin, law: 0 }),
  ];
  expect(verifyNext(verify({ nodes, lawsOk: true, laws: [lawOf(0, { kind: "Valid", node: 2 })] }))).toEqual([{ kind: "EndPhase" }]);
});

// ---- the exec phase ----

test("PE1: no Brief node: add the brief", () => {
  expect(execNext(exec({ planned: false }))).toEqual([{ kind: "AddBrief" }]);
});

test("PE2: a Finished Brief node that is not planned: add the impl nodes", () => {
  const nodes = [node({ id: 1, role: "Brief", status: "Finished", outcome: fin })];
  expect(execNext(exec({ nodes, planned: false }))).toEqual([{ kind: "AddImpls" }]);
});

const planned = (extra: SnapNode[], o: Partial<ExecSnap> = {}): ExecSnap =>
  exec({ nodes: [node({ id: 1, role: "Brief", status: "Finished", outcome: fin }), node({ id: 2, role: "Impl", status: "Finished", outcome: fin, wave: 1 }), ...extra], ...o });

test("PE3: no failed check yet and tests not run: run the tests", () => {
  expect(execNext(planned([], { tests: false, faults: 0, fixRounds: 0 }))).toEqual([{ kind: "RunTests" }]);
});

test("PE3: tests run and no check yet: add a check", () => {
  expect(execNext(planned([], { tests: true, faults: 0, fixRounds: 0 }))).toEqual([{ kind: "AddCheck" }]);
});

test("PE4: a fault with fix rounds left: add a fix node", () => {
  expect(execNext(planned([], { faults: 1, fixRounds: 0, maxFix: 2 }))).toEqual([{ kind: "AddFix" }]);
});

test("PE4: a fault with no fix rounds left: Stop", () => {
  expect(execNext(planned([], { faults: 3, fixRounds: 2, maxFix: 2 }))).toEqual([{ kind: "Stop" }]);
});

test("PE5: passed and no Commit node: add the commit", () => {
  expect(execNext(planned([], { passed: true }))).toEqual([{ kind: "AddCommit" }]);
});

test("PE5: passed, commit Finished, no report: write the report", () => {
  const commit = node({ id: 3, role: "Commit", status: "Finished", outcome: fin });
  expect(execNext(planned([commit], { passed: true, report: false }))).toEqual([{ kind: "WriteReport" }]);
});

test("PE5: passed, commit Finished, report written: end the phase", () => {
  const commit = node({ id: 3, role: "Commit", status: "Finished", outcome: fin });
  expect(execNext(planned([commit], { passed: true, report: true }))).toEqual([{ kind: "EndPhase" }]);
});

// ---- the border: a value that the border does not know throws an Error that names it ----

test("border: an unknown role names the field", () => {
  const bad = { ...node({ id: 1, role: "Grill", status: "Pending" }), role: "Nope" as unknown as Role };
  expect(() => grillNext(grill({ nodes: [bad] }))).toThrow(/nodes\[0\]\.role: unknown value "Nope"/);
});

test("border: a negative cap names the field", () => {
  expect(() => grillNext(grill({ cap: -1 }))).toThrow(/grill snap\.cap must be an integer/);
});

test("border: an unknown outcome kind names the field", () => {
  const bad = node({ id: 1, role: "Grill", status: "Running" });
  bad.outcome = { kind: "Maybe" } as unknown as Outcome;
  expect(() => grillNext(grill({ nodes: [bad] }))).toThrow(/outcome\.kind: unknown value "Maybe"/);
});

test("border: a non-boolean flag names the field", () => {
  expect(() => execNext(exec({ passed: "yes" as unknown as boolean }))).toThrow(/exec snap\.passed must be a boolean/);
});

// ---- the Bend side: the emitted file is current, and the proofs check ----

const coreDir = join(import.meta.dir, "..", "..", "core");
const coreBend = join(coreDir, "core.bend");
const coreMjs = join(import.meta.dir, "..", "src", "core.mjs");

// Found once, at load time, from the real home. bend.test.ts sets FORGE_BEND to a fake script and never restores it,
// so reading FORGE_BEND later (in bendBin(), inside a test) would pick up that fake.
const realBend = [process.env.FORGE_BEND, join(userInfo().homedir, ".bend", "bin", "bend")]
  .filter((c): c is string => Boolean(c))
  .find((c) => existsSync(c)) ?? null;

test("core.mjs is a fresh emit of core.bend", () => {
  if (!realBend) return; // no bend binary: nothing to check
  const out = mkdtempSync(join(tmpdir(), "forge-core-"));
  const target = join(out, "core.mjs");
  const r = spawnSync(realBend, [coreBend, "-o", target], {
    cwd: out, encoding: "utf8", env: { ...process.env, BEND_NO_TELEMETRY: "1" }, timeout: 10 * 60_000,
  });
  expect(r.status).toBe(0);
  expect(readFileSync(target, "utf8")).toBe(readFileSync(coreMjs, "utf8"));
}, 10 * 60_000); // the emit takes time when files run side by side; bun's default test timeout is 5 seconds

test("the proofs check", () => {
  if (!realBend) return; // no bend binary: nothing to check
  const r = spawnSync(realBend, ["PROOF.bend", "--verdict"], {
    cwd: coreDir, encoding: "utf8", env: { ...process.env, BEND_NO_TELEMETRY: "1" }, timeout: 10 * 60_000,
  });
  const out = `${r.stdout ?? ""}${r.stderr ?? ""}`;
  expect(out).toContain("ALL PROOFS CHECK");
}, 10 * 60_000); // the check takes about 90 seconds; bun's default test timeout is 5 seconds
