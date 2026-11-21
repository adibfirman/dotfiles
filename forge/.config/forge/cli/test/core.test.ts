import { expect, test } from "bun:test";
import { existsSync, mkdtempSync, readFileSync } from "node:fs";
import { tmpdir, userInfo } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { verifyNext, type Act, type Proof, type Role, type Snap, type SnapInv, type SnapNode, type Status } from "../src/core";
import type { Outcome } from "../src/facts";

// ---- builders: typed snapshots with the same defaults as the check script ----

const P: Role = "Prove";
const A: Role = "Approve";
const T: Role = "Triage";

const none: Proof = { kind: "NoProof" };
const valid = (node: number): Proof => ({ kind: "Valid", node });
const stale = (node: number): Proof => ({ kind: "Stale", node });
const inv = (idx: number, proof: Proof): SnapInv => ({ idx, proof });

function node(o: Partial<SnapNode> & { id: number; role: Role; status: Status }): SnapNode {
  return { inv: 0, target: 0, outcome: { kind: "Waiting" }, fails: 0, same: 0, blocked: false, used: false, ...o };
}

function snap(o: Partial<Snap> = {}): Snap {
  return { nodes: [], invs: [], cap: 4, paused: false, owner: "Agent", verdict: null, fixRounds: 0, written: false, ...o };
}

// ---- the 29 scenarios, the same as check.ts ----

const scenarios: [string, () => Snap, Act[]][] = [];
const add = (name: string, s: () => Snap, expected: Act[]) => scenarios.push([name, s, expected]);

// S1 boot
add("S1 boot", () => snap({ invs: [inv(0, none), inv(1, none)], owner: "Agent" }),
  [{ kind: "AddProve", inv: 0 }, { kind: "AddProve", inv: 1 }]);

// S2
add("S2a 2 pending, cap 4", () => snap({ nodes: [node({ id: 1, role: P, status: "Pending" }), node({ id: 2, role: P, status: "Pending" })], cap: 4 }),
  [{ kind: "Start", node: 1 }, { kind: "Start", node: 2 }]);
add("S2b 2 pending, cap 1", () => snap({ nodes: [node({ id: 1, role: P, status: "Pending" }), node({ id: 2, role: P, status: "Pending" })], cap: 1 }),
  [{ kind: "Start", node: 1 }]);
add("S2c 1 running waiting + 1 pending, cap 1", () => snap({ nodes: [node({ id: 1, role: P, status: "Running" }), node({ id: 2, role: P, status: "Pending" })], cap: 1 }),
  [{ kind: "Wait" }]);

// S3 / S4
add("S3 prove running Pass", () => snap({ nodes: [node({ id: 1, role: P, status: "Running", outcome: { kind: "Pass" } })] }),
  [{ kind: "JudgeDone", node: 1 }]);
add("S4 prove running Cex", () => snap({ nodes: [node({ id: 1, role: P, status: "Running", outcome: { kind: "Cex" } })] }),
  [{ kind: "JudgeFail", node: 1, sig: 1 }]);

// S5: A failed with Cex and Valid{A}; B finished with Pass and Valid{B}; nothing active
const s5 = (fixRounds: number) => () => snap({
  nodes: [
    node({ id: 1, role: P, inv: 0, status: "Failed", outcome: { kind: "Cex" }, same: 1 }),
    node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } }),
  ],
  invs: [inv(0, valid(1)), inv(1, valid(2))],
  fixRounds,
});
add("S5a AddFix fix_rounds 0", s5(0), [{ kind: "AddFix", fix: "Free", fromApprover: false }]);
add("S5b AddFix fix_rounds 1", s5(1), [{ kind: "AddFix", fix: "NoNewRule", fromApprover: false }]);
add("S5c AddFix fix_rounds 2", s5(2), [{ kind: "AddFix", fix: "WeakenOnly", fromApprover: false }]);
add("S5d AddFix fix_rounds 3", s5(3), [{ kind: "AddFix", fix: "WeakenOnly", fromApprover: false }]);

// S6
add("S6a Stale A same 1 -> Start A", () => snap({
  nodes: [
    node({ id: 1, role: P, inv: 0, status: "Failed", outcome: { kind: "Cex" }, same: 1 }),
    node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } }),
  ],
  invs: [inv(0, stale(1)), inv(1, valid(2))],
}), [{ kind: "Start", node: 1 }]);
add("S6b Stale A same 2 -> Evolve A, Start A", () => snap({
  nodes: [
    node({ id: 1, role: P, inv: 0, status: "Failed", outcome: { kind: "Cex" }, same: 2 }),
    node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } }),
  ],
  invs: [inv(0, stale(1)), inv(1, valid(2))],
}), [{ kind: "Evolve", node: 1 }, { kind: "Start", node: 1 }]);
add("S6c Stale B finished -> AddProve for B's inv", () => snap({
  nodes: [
    node({ id: 1, role: P, inv: 0, status: "Finished", outcome: { kind: "Pass" } }),
    node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } }),
  ],
  invs: [inv(0, valid(1)), inv(1, stale(2))],
}), [{ kind: "AddProve", inv: 1 }]);

// S7
const fin2 = (): SnapNode[] => [
  node({ id: 1, role: P, inv: 0, status: "Finished", outcome: { kind: "Pass" } }),
  node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } }),
];
const valid2 = (): SnapInv[] => [inv(0, valid(1)), inv(1, valid(2))];
const approveNode = (): SnapNode => node({ id: 3, role: A, status: "Finished", outcome: { kind: "Approved" } });
add("S7a not written -> Write", () => snap({ nodes: fin2(), invs: valid2(), written: false }), [{ kind: "Write" }]);
add("S7b written, owner Me", () => snap({ nodes: fin2(), invs: valid2(), written: true, owner: "Me" }),
  [{ kind: "EndPhase" }, { kind: "OpenGate" }, { kind: "Stop" }]);
add("S7c written, owner Agent, NoVerdict", () => snap({ nodes: fin2(), invs: valid2(), written: true, owner: "Agent" }),
  [{ kind: "AddApprove" }]);
add("S7d verdict Approved", () => snap({ nodes: [...fin2(), approveNode()], invs: valid2(), written: true, owner: "Agent", verdict: { kind: "Approved" } }),
  [{ kind: "EndPhase" }, { kind: "AgentApprove" }, { kind: "Stop" }]);
add("S7e verdict SendFix", () => snap({ nodes: [...fin2(), approveNode()], invs: valid2(), written: true, owner: "Agent", verdict: { kind: "SendFix" } }),
  [{ kind: "AddFix", fix: "Free", fromApprover: true }]);
add("S7f verdict Regrill", () => snap({ nodes: [...fin2(), approveNode()], invs: valid2(), written: true, owner: "Agent", verdict: { kind: "Regrill" } }),
  [{ kind: "Regrill" }]);

// S8
const failedBroken = (same: number, sig: number, blocked = false): SnapNode =>
  node({ id: 1, role: P, inv: 0, status: "Failed", outcome: { kind: "Broken", sig }, same, blocked });
const triageNode = (outcome: Outcome, used = false): SnapNode =>
  node({ id: 2, role: T, target: 1, status: "Finished", outcome, used });
add("S8a Broken 5 same 1 -> Start", () => snap({ nodes: [failedBroken(1, 5)], invs: [inv(0, none)] }), [{ kind: "Start", node: 1 }]);
add("S8b Broken 5 same 2 -> AddTriage", () => snap({ nodes: [failedBroken(2, 5)], invs: [inv(0, none)] }), [{ kind: "AddTriage", target: 1 }]);
add("S8c Broken 2 same 1 -> AddTriage", () => snap({ nodes: [failedBroken(1, 2)], invs: [inv(0, none)] }), [{ kind: "AddTriage", target: 1 }]);
add("S8d Triage Retry, target same 2 -> Evolve, Start", () => snap({ nodes: [failedBroken(2, 5), triageNode({ kind: "Retry" })], invs: [inv(0, none)] }),
  [{ kind: "Evolve", node: 1 }, { kind: "Start", node: 1 }]);
add("S8e Triage GiveUp -> Block", () => snap({ nodes: [failedBroken(2, 5), triageNode({ kind: "GiveUp" })], invs: [inv(0, none)] }),
  [{ kind: "Block", node: 1 }]);
add("S8f blocked failed node, nothing open -> Stop", () => snap({ nodes: [failedBroken(1, 5, true)], invs: [inv(0, valid(1))] }),
  [{ kind: "Stop" }]);

// S9
add("S9 paused with pending nodes", () => snap({ nodes: [node({ id: 1, role: P, status: "Pending" }), node({ id: 2, role: P, status: "Pending" })], paused: true }),
  [{ kind: "Wait" }]);

// S10: cap 0, A failed Cex with Valid{A}, B finished Pass: rule 7 needs a start but cap is 0, so Stop.
add("S10 cap 0, rule 7 fix needed -> Stop", () => snap({
  nodes: [node({ id: 1, role: P, inv: 0, status: "Failed", outcome: { kind: "Cex" } }), node({ id: 2, role: P, inv: 1, status: "Finished", outcome: { kind: "Pass" } })],
  invs: [inv(0, valid(1)), inv(1, valid(2))],
  cap: 0,
}), [{ kind: "Stop" }]);
// S11: one blocked Pending node, cap 4, invariant Valid: not active, not Finished, so Stop.
add("S11 one blocked pending node -> Stop", () => snap({
  nodes: [node({ id: 1, role: P, status: "Pending", blocked: true })], invs: [inv(0, valid(1))], cap: 4,
}), [{ kind: "Stop" }]);
// S12: cap 0, all Finished, written, owner Agent, NoVerdict: AddApprove needs a place, so Stop.
add("S12 cap 0, approve needed -> Stop", () => snap({ nodes: fin2(), invs: valid2(), written: true, owner: "Agent", cap: 0 }), [{ kind: "Stop" }]);

test("the border has 29 scenarios", () => {
  expect(scenarios.length).toBe(29);
});

for (const [name, s, expected] of scenarios) {
  test(name, () => {
    expect(verifyNext(s())).toEqual(expected);
  });
}

test("the border reads every action kind across the scenarios", () => {
  const kinds = new Set(scenarios.flatMap(([, s]) => verifyNext(s()).map((a) => a.kind)));
  const all: Act["kind"][] = [
    "AddApprove", "AddFix", "AddProve", "AddTriage", "AgentApprove", "Block", "Evolve", "EndPhase", "JudgeDone",
    "JudgeFail", "OpenGate", "Regrill", "Start", "Stop", "Wait", "Write",
  ];
  expect([...kinds].sort()).toEqual([...all].sort());
  expect(kinds.size).toBe(16);
});

// ---- wrong input: each one throws, and the message names the field ----

test("an unknown role throws", () => {
  expect(() => verifyNext(snap({ nodes: [node({ id: 1, role: "Nope" as any, status: "Pending" })] }))).toThrow("role");
});

test("an unknown outcome kind throws", () => {
  expect(() => verifyNext(snap({ nodes: [node({ id: 1, role: P, status: "Running", outcome: { kind: "Nope" } as any })] }))).toThrow("outcome");
});

test("a negative cap throws", () => {
  expect(() => verifyNext(snap({ cap: -1 }))).toThrow("cap");
});

test("a fails of 1.5 throws", () => {
  expect(() => verifyNext(snap({ nodes: [node({ id: 1, role: P, status: "Pending", fails: 1.5 })] }))).toThrow("fails");
});

test("an owner of Nobody throws", () => {
  expect(() => verifyNext(snap({ owner: "Nobody" as any }))).toThrow("owner");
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

test("core.mjs is current", () => {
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
}, 10 * 60_000); // the check takes about 10 seconds; bun's default test timeout is 5 seconds
